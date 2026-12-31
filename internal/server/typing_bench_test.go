package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/app"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/work"
)

// How fast the busy tabs print. streaming is an estimate of a Claude writing
// a long answer: 30 updates a second, a new line at every fourth. flatOut
// scrolls a line 200 times a second, more than the server passes on
// (screenEvery), so no program can send the window more screens.
const (
	streaming = `$|=1; my $i=0; while(1){ $i++; print "\e[38;5;", 100+$i%50, "m$ARGV[0]word$i \e[mand more "; print "\r\n" if $i%4==0; select(undef,undef,undef,1/30) }`
	flatOut   = `$|=1; my $i=0; while(1){ $i++; print "\e[38;5;", 100+$i%50, "m$ARGV[0]line $i\e[m with some \e[1mbold\e[m words in it and a few more\r\n"; select(undef,undef,undef,1/200) }`
)

// BenchmarkTyping is the time from a key reaching the window to the bytes
// that draw it leaving for the terminal, through the real window, server and
// tabs, while the other panes of a split print. ns/op is only the pace it types
// at: read p50-ms and p95-ms. panes=1 is no split. Run it with
//
//	go test ./internal/server -run '^$' -bench 'Typing$' -benchtime 40x -count 3
func BenchmarkTyping(b *testing.B) {
	for _, load := range []struct {
		name, script string
	}{{"streaming", streaming}, {"flatout", flatOut}} {
		for _, panes := range []int{1, 2, 3, 4} {
			if panes == 1 && load.script == flatOut {
				continue // the same as with streaming
			}
			b.Run(fmt.Sprintf("%s/panes=%d", load.name, panes), func(b *testing.B) {
				benchTyping(b, scene{beside: panes - 1, script: load.script})
			})
		}
	}
	// The other pane stays where the user was reading while its session prints on.
	b.Run("streaming/panes=2/scrolledback", func(b *testing.B) {
		benchTyping(b, scene{beside: 1, back: true, script: `$|=1; print "earlier line $_\r\n" for 1..200; ` + streaming})
	})
}

// BenchmarkTypingNoSplit is BenchmarkTyping with what a window with no split
// can have busy, each flat out: sessions that aren't on screen, the session
// typed into, the one under the float typed into, and both of those.
func BenchmarkTypingNoSplit(b *testing.B) {
	for _, s := range []struct {
		name string
		scene
	}{
		{"alone", scene{}},
		{"offscreen=4", scene{away: 4}},
		{"itself", scene{itself: true}},
		{"underfloat", scene{float: true}},
		{"floatandunder", scene{float: true, itself: true}},
	} {
		s.script = flatOut
		b.Run(s.name, func(b *testing.B) { benchTyping(b, s.scene) })
	}
}

// scene is what is busy, running script, while a key is timed.
type scene struct {
	script string
	beside int  // panes beside the one typed into
	back   bool // the one pane beside is scrolled back
	away   int  // tabs not on screen
	itself bool // the program typed into
	float  bool // keys go to a shell in a float, over a busy session
}

func benchTyping(b *testing.B, s scene) {
	if b.N > maxKeys {
		b.Fatalf("%d keys, and there are %d that differ: use -benchtime %dx", b.N, maxKeys, maxKeys)
	}
	w := typingWindow(b, s)
	if s.back {
		w.scrollBack(b)
	}
	time.Sleep(500 * time.Millisecond) // the busy tabs are under way
	took := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	drawings, drawn, start := w.model.count.Load(), w.model.spent.Load(), time.Now()
	for i := range b.N {
		// Off the beat of the drawing, at about ten keys a second.
		time.Sleep(time.Duration(83+i*7%31) * time.Millisecond)
		took = append(took, w.key(b, rune(firstKey+i)))
	}
	secs := time.Since(start).Seconds()
	b.StopTimer()
	drawings, drawn = w.model.count.Load()-drawings, w.model.spent.Load()-drawn
	if s.back {
		w.goesUp(b, linesBack)
		w.showsEarlier(b)
	} else {
		w.printing(b, s.beside) // the panes were busy to the end
	}
	slices.Sort(took)
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	b.ReportMetric(ms(took[len(took)/2]), "p50-ms")
	b.ReportMetric(ms(took[len(took)*95/100]), "p95-ms")
	b.ReportMetric(float64(drawings)/secs, "drawings/s")
	b.ReportMetric(float64(drawn)/1e6/float64(drawings), "ms/drawing")
	b.ReportMetric(float64(drawn)/1e7/secs, "%drawing")
}

// Each key is another letter, of an alphabet nothing else on screen uses, so
// it's known when it's drawn. Hangul would be two columns wide; these are
// Canadian syllabics, one column each and with no case.
// A terminal stops echoing at about 1024 bytes with no Enter, three a letter.
const firstKey, maxKeys = 0x1401, 300

// typingBench is a window on a real server, on a tab that shows what is
// typed.
type typingBench struct {
	program *tea.Program
	model   *countedModel
	out     *drawnOutput
	ended   chan struct{} // closed when the window ends
}

// key presses k and waits for it to be drawn.
func (w *typingBench) key(b *testing.B, k rune) time.Duration {
	b.Helper()
	seen := w.out.await(string(k))
	at := time.Now()
	w.program.Send(tea.KeyPressMsg{Code: k, Text: string(k)})
	select {
	case then := <-seen:
		return then.Sub(at)
	case <-time.After(10 * time.Second):
		b.Fatalf("the key %q was never drawn", k)
		return 0
	}
}

// drawnOutput is the terminal: it notes when what is awaited is written.
type drawnOutput struct {
	mu   sync.Mutex
	want []byte
	seen chan time.Time
}

func (o *drawnOutput) await(s string) <-chan time.Time {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.want, o.seen = []byte(s), make(chan time.Time, 1)
	return o.seen
}

func (o *drawnOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.want != nil && bytes.Contains(p, o.want) {
		o.seen <- time.Now()
		o.want = nil
	}
	return len(p), nil
}

// countedModel is the window, counting its drawings and the time they take.
type countedModel struct {
	*app.Model
	count, spent atomic.Int64
}

// inWindow runs with the window, between two of its messages.
type inWindow func(*app.Model)

func (m *countedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if do, ok := msg.(inWindow); ok {
		do(m.Model)
		return m, nil
	}
	_, cmd := m.Model.Update(msg)
	return m, cmd
}

func (m *countedModel) View() tea.View {
	at := time.Now()
	v := m.Model.View()
	m.spent.Add(int64(time.Since(at)))
	m.count.Add(1)
	return v
}

// benchConn is the window's connection, with the tab list filled up to the
// size of a long day's.
type benchConn struct {
	nc   net.Conn
	enc  *protocol.Encoder
	in   chan protocol.Message
	done chan struct{} // closed when the benchmark ends
}

func (c *benchConn) Messages() <-chan protocol.Message { return c.in }

func (c *benchConn) Send(m protocol.Message) error {
	return c.enc.Send(m)
}

func (c *benchConn) read(dec *protocol.Decoder) {
	defer close(c.in)
	for {
		m, err := dec.Next()
		if err != nil {
			return
		}
		if m.Type == protocol.TypeTabs {
			for i := range 80 {
				m.Tabs = append(m.Tabs, protocol.TabInfo{ID: "more" + strconv.Itoa(i), Name: fmt.Sprintf("Session %d with a name", i),
					Kind: "claude", Order: 100 + i, Emoji: "🦢", State: "done"})
			}
		}
		select {
		case c.in <- m:
		case <-c.done:
			return
		}
	}
}

func typingWindow(b *testing.B, s scene) *typingBench {
	b.Helper()
	must := func(err error) {
		b.Helper()
		if err != nil {
			b.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp(testBinDir, "io")
	must(err)
	b.Cleanup(func() { os.RemoveAll(dir) })
	for k, v := range map[string]string{"INOUT_STATE_DIR": dir, "INOUT_CONFIG_DIR": dir, "INOUT_SOCKET": "", "INOUT_TAB_ID": ""} {
		b.Setenv(k, v)
	}
	b.Cleanup(func() { killHolders(dir) })
	must(roles.InstallBuiltins(paths.Roles()))
	// What is typed into: the terminal shows the keys whether or not the
	// program reads them.
	quiet, loud := []string{"cat"}, []string{"perl", "-e", s.script}
	reads, line := quiet, "cat"
	if s.itself {
		reads, line = loud, "perl -e '"+s.script+"'"
	}
	shell := filepath.Join(dir, "shell") // what a float's shell runs
	must(os.WriteFile(shell, []byte("#!/bin/sh\nexec "+line+"\n"), 0o700))
	ts := NewTabs(settings.Settings{Shell: shell, Scrollback: 1000})
	ts.claudeHome = b.TempDir()
	b.Cleanup(ts.CloseAll)
	srv := newServer(ts, "")
	b.Cleanup(srv.close)
	srv.work, err = work.Open(paths.ProjectsFile())
	must(err)
	go srv.readEvents()

	if s.float {
		reads = loud // the session under it
	}
	typed, err := ts.New("command", dir, "typed", reads)
	must(err)
	conn := &benchConn{in: make(chan protocol.Message, 256), done: make(chan struct{})} // 256 as client.Conn has
	b.Cleanup(func() { close(conn.done) })
	var beside []string
	for i := range s.beside + s.away {
		tab, err := ts.New("command", dir, "busy"+strconv.Itoa(i), append(slices.Clone(loud), paneMark(i)))
		must(err)
		if i < s.beside {
			beside = append(beside, tab.Record.ID)
		}
	}

	ln, err := net.Listen("unix", filepath.Join(dir, "bench.sock"))
	must(err)
	defer ln.Close()
	conn.nc, err = net.Dial("unix", ln.Addr().String())
	must(err)
	b.Cleanup(func() { conn.nc.Close() })
	theirs, err := ln.Accept()
	must(err)
	if !srv.addClient(theirs) {
		b.Fatal("the server didn't take the window")
	}
	conn.enc = protocol.NewEncoder(conn.nc)
	dec := protocol.NewDecoder(conn.nc)
	must(conn.enc.Send(protocol.Message{Type: protocol.TypeHello, Version: protocol.Version}))
	if m, err := dec.Next(); err != nil || m.Type != protocol.TypeWelcome {
		b.Fatalf("welcomed with %+v, %v", m, err)
	}
	go conn.read(dec)

	set, err := settings.Load(filepath.Join(dir, "none.json"))
	must(err)
	set.Motion = "off"
	model := &countedModel{Model: app.New(conn, app.Options{Settings: set, Home: dir, NeedsYou: typed.Record.ID})}
	w := &typingBench{model: model, out: &drawnOutput{}, ended: make(chan struct{})}
	ctx, stop := context.WithCancel(context.Background())
	w.program = tea.NewProgram(app.NewPaced(model), tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Writer(w.out)),
		tea.WithWindowSize(220, 60), tea.WithColorProfile(colorprofile.TrueColor), tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithoutSignals())
	go func() {
		defer close(w.ended)
		if _, err := w.program.Run(); err != nil && ctx.Err() == nil {
			b.Errorf("the window ended: %v", err)
		}
	}()
	b.Cleanup(func() { stop(); <-w.ended })

	if s.float {
		under := srv.clientsNow()[0]
		wait := func(what string, ok func() bool) {
			b.Helper()
			for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					b.Fatalf("timed out waiting for %s", what)
				}
			}
		}
		wait("the session", func() bool { return under.focusedNow() == typed.Record.ID })
		w.program.Send(tea.KeyPressMsg{Code: '|', Mod: tea.ModCtrl})
		w.program.Send(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
		wait("the float's shell", func() bool {
			r, ok := ts.listedRecord(under.focusedNow())
			return ok && r.FloatShell
		})
	}

	// Ready once a key comes back.
	giveUp := time.Now().Add(10 * time.Second)
	ready := w.out.await("ᙿ")
	for {
		w.program.Send(tea.KeyPressMsg{Code: 'ᙿ', Text: "ᙿ"})
		select {
		case <-ready:
			w.split(b, typed.Record.ID, beside)
			return w
		case <-time.After(500 * time.Millisecond):
		}
		if time.Now().After(giveUp) {
			b.Fatal("the window never showed a key")
		}
	}
}

// paneMark starts each thing the i'th busy tab prints, and nothing else on
// screen has it.
func paneMark(i int) string { return "pane" + strconv.Itoa(i) + "x" }

// split puts tabs in panes beside typed: one on the right, one under that, and
// one under typed. It returns once the window draws them all printing.
func (w *typingBench) split(b *testing.B, typed string, tabs []string) {
	b.Helper()
	why := w.ask(b, func(m *app.Model) string {
		for i, tab := range tabs {
			at, side := typed, layout.SideRight
			switch i {
			case 1:
				at, side = tabs[0], layout.SideDown
			case 2:
				side = layout.SideDown
			}
			if why := m.SplitBeside(tab, at, side); why != "" {
				return why
			}
		}
		return ""
	})
	if why != "" {
		b.Fatalf("no split: %s", why)
	}
	w.printing(b, len(tabs))
}

// ask is what do says of the window, run between two of its messages.
func (w *typingBench) ask(b *testing.B, do func(*app.Model) string) string {
	b.Helper()
	said := make(chan string, 1)
	go w.program.Send(inWindow(func(m *app.Model) { said <- do(m) }))
	select {
	case s := <-said:
		return s
	case <-w.ended:
		b.Fatal("the window ended")
	case <-time.After(10 * time.Second):
		b.Fatal("the window did not answer")
	}
	return ""
}

// printing waits until each of the first n busy tabs is on screen and its
// count goes up there.
func (w *typingBench) printing(b *testing.B, n int) {
	b.Helper()
	for i := range n {
		w.goesUp(b, paneMark(i)+`(?:word|line )(\d+)`)
	}
}

// linesBack is what the title of a pane scrolled back says. It goes up as its
// session prints.
const linesBack = `(\d+) lines back`

// scrollBack turns the wheel over the pane on the right, past all of its live
// screen, until it shows earlier lines and its session prints on below.
func (w *typingBench) scrollBack(b *testing.B) {
	b.Helper()
	for range 20 { // three lines each, in a pane of 57
		w.program.Send(tea.MouseWheelMsg{X: 200, Y: 30, Button: tea.MouseWheelUp})
	}
	w.goesUp(b, linesBack)
	w.showsEarlier(b)
}

// showsEarlier waits until lines from before the session streamed are drawn,
// which the server has to send.
func (w *typingBench) showsEarlier(b *testing.B) {
	b.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if earlierLine.MatchString(ansi.Strip(w.ask(b, func(m *app.Model) string { return m.View().Content }))) {
			return
		}
		if time.Now().After(end) {
			b.Fatal("the pane scrolled back shows none of its earlier lines")
		}
	}
}

var earlierLine = regexp.MustCompile(`earlier line \d+`)

// goesUp waits until the number that pattern finds on screen goes up.
func (w *typingBench) goesUp(b *testing.B, pattern string) {
	b.Helper()
	count, first := regexp.MustCompile(pattern), 0
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		top := 0
		for _, found := range count.FindAllStringSubmatch(ansi.Strip(w.ask(b, func(m *app.Model) string { return m.View().Content })), -1) {
			at, _ := strconv.Atoi(found[1])
			top = max(top, at)
		}
		if first > 0 && top > first {
			return
		}
		if first == 0 {
			first = top
		}
		if time.Now().After(end) {
			b.Fatalf("nothing on screen counts up as %q", pattern)
		}
	}
}
