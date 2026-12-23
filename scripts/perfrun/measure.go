package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
)

// What is typed is letters nothing else on screen uses: Canadian
// syllabics, a column each and with no case.
const firstKey, manyKeys = 0x1401, 400

// The keys pressed, as a terminal with the kitty protocol sends them.
const (
	keyNext     = "\x1b[110;6u" // ctrl+shift+n
	keyPrevious = "\x1b[112;6u" // ctrl+shift+p
	keyPalette  = "\x1b[112;7u" // ctrl+alt+p, which closes it too
	keyWheelUp  = "\x1b[<64;140;30M"
	keyWheelDn  = "\x1b[<65;140;30M"
)

// states are what InOut is measured in. Tab numbers are stand-ins': 1 is the
// one typed in.
const (
	stateQuiet    = "quiet"    // nothing is changing
	stateSpinner  = "working"  // five are working, so the spinner turns, and print nothing
	statePrinting = "printing" // five are working, print and call tools
)

const busyTabs = 5

func (w *world) enter(state string) error {
	for n := 1; n <= busyTabs; n++ {
		var words []string
		switch state {
		case stateQuiet:
			words = []string{"quiet", "done"}
		case stateSpinner:
			words = []string{"quiet", "working"}
		case statePrinting:
			// The one on screen writes as a Claude does; the others flat out.
			words = []string{"working", "flat", "tools"}
			if n == 1 {
				words[1] = "stream"
			}
		}
		if err := w.tell(n, words...); err != nil {
			return err
		}
	}
	time.Sleep(4 * time.Second) // the hooks have run and what they changed is drawn
	return nil
}

// run is what a run measures, and how much of it.
type run struct {
	keys, steps int
	secs        time.Duration
	results     []result
	tabs        int
	say         func(string, ...any)
	peakKB      int
	screen      func() string
}

func (r *run) add(state, what, unit string, took []float64) {
	r.results = append(r.results, newResult(r.tabs, state, what, unit, took))
}

func (r *run) one(state, what, unit string, v float64) { r.add(state, what, unit, []float64{v}) }

// timed is n goes at something, in milliseconds. A go that never showed is
// said, and counted as the ten seconds waited for it.
func (r *run) timed(state, what string, n int, gap time.Duration, step func(i int) (time.Duration, error)) error {
	var took []float64
	failed := 0
	for i := range n {
		time.Sleep(gap + time.Duration(i*7%31)*time.Millisecond) // off the beat of the drawing
		d, err := step(i)
		if err == errSlow {
			failed++
			d = 10 * time.Second
			r.say("%s, %s: go %d never showed. On screen:\n%s", state, what, i+1, r.screen())
		} else if err != nil {
			return fmt.Errorf("%s, %s: %w", state, what, err)
		}
		took = append(took, float64(d)/float64(time.Millisecond))
		if failed > 2 {
			return fmt.Errorf("%s, %s: %w, three times", state, what, errSlow)
		}
	}
	r.add(state, what, "ms", took)
	return nil
}

// hands times what is done with the keys and the pointer.
func (r *run) hands(w *world, state string) error {
	v := w.window
	key := 0
	if err := r.timed(state, "key to screen", r.keys, 85*time.Millisecond, func(int) (time.Duration, error) {
		for {
			k := string(rune(firstKey + key%manyKeys))
			key++
			if strings.Contains(v.screen(), k) {
				continue
			}
			return v.do(k, func() bool { return strings.Contains(v.text(), k) })
		}
	}); err != nil {
		return err
	}

	// Eight tabs forward, then back, so the first is on screen at the end.
	const far = 8
	if err := r.timed(state, "tab switch", (r.steps+far)/(2*far)*2*far, 150*time.Millisecond, func(i int) (time.Duration, error) {
		v.mu.Lock()
		from, _ := v.showing()
		v.mu.Unlock()
		keys := keyNext
		if i%(2*far) >= far {
			keys = keyPrevious
		}
		return v.do(keys, func() bool { tab, _ := v.showing(); return tab > 0 && tab != from })
	}); err != nil {
		return err
	}
	// The tab gone to last is drawn once before anything else is timed.
	time.Sleep(300 * time.Millisecond)

	if err := r.timed(state, "scroll step", r.steps, 60*time.Millisecond, func(i int) (time.Duration, error) {
		v.mu.Lock()
		_, from := v.showing()
		v.mu.Unlock()
		if i < (r.steps+1)/2 {
			return v.do(keyWheelUp, func() bool { _, line := v.showing(); return line > 0 && line < from })
		}
		return v.do(keyWheelDn, func() bool { _, line := v.showing(); return line > from })
	}); err != nil {
		return err
	}
	v.pty.WriteString(strings.Repeat(keyWheelDn, r.steps+5)) // back to the end
	time.Sleep(500 * time.Millisecond)

	// Between two rows that aren't the tab on screen.
	if err := r.timed(state, "pointer to another row", r.steps, 60*time.Millisecond, func(i int) (time.Duration, error) {
		v.mu.Lock()
		x, y := v.find(fmt.Sprintf("Perf %03d", busyTabs+2+i%2))
		if x < 0 {
			v.mu.Unlock()
			return 0, fmt.Errorf("the row isn't on screen:\n%s", v.screen())
		}
		was := v.background(x, y)
		v.mu.Unlock()
		return v.do(fmt.Sprintf("\x1b[<35;%d;%dM", x+1, y+1), func() bool { return v.background(x, y) != was })
	}); err != nil {
		return err
	}
	v.pty.WriteString("\x1b[<35;140;30M")
	time.Sleep(200 * time.Millisecond)

	const placeholder = "Search sessions, projects and commands"
	var letters []float64
	if err := r.timed(state, "palette open", (r.steps+1)/2, 100*time.Millisecond, func(int) (time.Duration, error) {
		took, err := v.do(keyPalette, func() bool { return strings.Contains(v.text(), placeholder) })
		if err != nil {
			return 0, err
		}
		time.Sleep(250 * time.Millisecond) // it has finished growing
		letter, err := v.do("p", func() bool { return strings.Contains(v.text(), "⌕ p") })
		if err != nil {
			return 0, fmt.Errorf("a letter in the palette: %w", err)
		}
		letters = append(letters, float64(letter)/float64(time.Millisecond))
		time.Sleep(100 * time.Millisecond)
		v.pty.WriteString(keyPalette)
		return took, v.until("the palette to close", 10*time.Second, func() bool {
			t := v.text()
			return !strings.Contains(t, "⌕ p") && !strings.Contains(t, placeholder)
		})
	}); err != nil {
		return err
	}
	r.add(state, "letter in the palette", "ms", letters)
	return nil
}

// cost is the processor and memory each part uses over r.secs, and what the
// window draws.
func (r *run) cost(w *world, state string) error {
	v := w.window
	before, err := processes(w.dir)
	if err != nil {
		return err
	}
	v.mu.Lock()
	drawn, bytes := v.drawings, v.bytes
	v.mu.Unlock()
	hookTime, hooks, at := w.hookTime.Load(), w.hooks.Load(), time.Now()
	time.Sleep(r.secs)
	after, err := processes(w.dir)
	if err != nil {
		return err
	}
	secs := time.Since(at).Seconds()
	v.mu.Lock()
	drawn, bytes = v.drawings-drawn, v.bytes-bytes
	v.mu.Unlock()

	cpu, kb, count, all := map[string]time.Duration{}, map[string]int{}, map[string]int{}, 0
	for pid, u := range after {
		if u.part == "hook" {
			continue // counted by who started it
		}
		cpu[u.part] += u.cpu - before[pid].cpu
		kb[u.part] += u.kb
		count[u.part]++
		all += u.kb
	}
	r.peakKB = max(r.peakKB, all)
	parts := []string{}
	for p := range cpu {
		parts = append(parts, p)
	}
	order := func(p string) int { return slices.Index([]string{"stand-ins", "holders", "server", "window"}, p) }
	slices.SortFunc(parts, func(a, b string) int { return cmp.Or(order(b)-order(a), strings.Compare(a, b)) })
	for _, p := range parts {
		name := p
		if count[p] > 1 {
			name = fmt.Sprintf("%d %s", count[p], p)
		}
		r.one(state, name+": processor", "% of a core", cpu[p].Seconds()/secs*100)
		r.one(state, name+": memory", "MB", float64(kb[p])/1024)
	}
	if n := w.hooks.Load() - hooks; n > 0 {
		r.one(state, "inout hook: processor", "% of a core", float64(w.hookTime.Load()-hookTime)/1e6/secs*100)
		r.one(state, "inout hook: runs", "a second", float64(n)/secs)
	}
	r.one(state, "drawings sent to the terminal", "a second", float64(drawn)/secs)
	r.one(state, "drawings sent to the terminal: size", "KB a second", float64(bytes)/1024/secs)
	return nil
}

// starts times a start: how is what is done with the server first.
func (r *run) starts(w *world, what string, goes int, how func() error) error {
	var firsts, keys []float64
	for range goes {
		w.closeWindow()
		if how != nil {
			if err := how(); err != nil {
				return fmt.Errorf("%s: %w", what, err)
			}
		}
		first, echoed, err := w.open(w.env)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		firsts = append(firsts, first.Seconds()*1000)
		keys = append(keys, echoed.Seconds()*1000)
		if err := w.clear(); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
	}
	r.add("start", what+": first thing on screen", "ms", firsts)
	r.add("start", what+": first key echoed", "ms", keys)
	return nil
}

// all measures one number of tabs in a throwaway of its own.
func (r *run) all(w *world, tabs int) error {
	r.tabs = tabs
	r.screen = func() string { return w.window.screen() }
	if _, _, err := w.open(w.env); err != nil {
		return err
	}
	at := time.Now()
	if err := w.fill(tabs); err != nil {
		return err
	}
	r.say("%d tabs open after %.0f s", tabs, time.Since(at).Seconds())
	w.closeWindow()
	time.Sleep(3 * time.Second)

	r.say("starts")
	if err := r.starts(w, "window, with the server running", 5, nil); err != nil {
		return err
	}
	if err := r.starts(w, "restart, with the tabs running", 3, w.restartServer); err != nil {
		return err
	}
	if err := r.goTo(w, 1); err != nil {
		return err
	}
	for _, state := range []string{stateQuiet, stateSpinner, statePrinting} {
		r.say("%s (%s)", state, machineNow())
		if err := w.enter(state); err != nil {
			return err
		}
		if err := r.cost(w, state); err != nil {
			return err
		}
		if state != stateSpinner {
			if err := r.hands(w, state); err != nil {
				return err
			}
		}
	}
	if err := r.messages(w); err != nil {
		return err
	}
	if err := w.enter(stateQuiet); err != nil {
		return err
	}
	r.say("starts after a reboot")
	return r.starts(w, "start after a reboot", 2, func() error {
		time.Sleep(2 * time.Second) // the server has saved its tabs
		testprocs.KillContaining(w.dir)
		return wait("everything to go", 30*time.Second, func() bool { return w.running() == 0 })
	})
}

// goTo puts stand-in n on screen, by clicking its row.
func (r *run) goTo(w *world, n int) error {
	v := w.window
	v.mu.Lock()
	x, y := v.find(fmt.Sprintf("Perf %03d", n))
	v.mu.Unlock()
	if x < 0 {
		return fmt.Errorf("tab %d's row isn't on screen:\n%s", n, v.screen())
	}
	fmt.Fprintf(v.pty, "\x1b[<0;%d;%dM\x1b[<0;%d;%dm", x+1, y+1, x+1, y+1)
	err := v.until(fmt.Sprintf("tab %d", n), 10*time.Second, func() bool { tab, _ := v.showing(); return tab == n })
	v.pty.WriteString("\x1b[<35;140;30M")
	return err
}

// messages counts what the server sends a window, through a relay the
// window takes for the server.
func (r *run) messages(w *world) error {
	w.closeWindow()
	conf := filepath.Join(w.dir, "r")
	files, err := os.ReadDir(filepath.Join(w.dir, "c"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Name() != "inout.sock" {
			os.Symlink(filepath.Join(w.dir, "c", f.Name()), filepath.Join(conf, f.Name()))
		}
	}
	rl, err := newRelay(filepath.Join(conf, "inout.sock"), filepath.Join(w.dir, "c/inout.sock"))
	if err != nil {
		return err
	}
	defer rl.ln.Close()
	env := slices.Clone(w.env)
	for i, e := range env {
		if strings.HasPrefix(e, "INOUT_CONFIG_DIR=") {
			env[i] = "INOUT_CONFIG_DIR=" + conf
		}
	}
	if _, _, err := w.open(env); err != nil {
		return err
	}
	if err := w.clear(); err != nil {
		return err
	}
	if err := r.goTo(w, 1); err != nil {
		return err
	}
	for _, state := range []string{stateQuiet, stateSpinner, statePrinting} {
		r.say("messages, %s", state)
		if err := w.enter(state); err != nil {
			return err
		}
		rl.take()
		at := time.Now()
		time.Sleep(r.secs / 2)
		got, secs := rl.take(), time.Since(at).Seconds()
		kinds := []string{}
		for k := range got {
			kinds = append(kinds, k)
		}
		slices.Sort(kinds)
		for _, k := range kinds {
			r.one(state, "messages: "+k, "a second", float64(got[k].count)/secs)
			r.one(state, "messages: "+k+", each", "KB", float64(got[k].bytes)/1024/float64(got[k].count))
		}
	}
	w.closeWindow()
	return nil
}
