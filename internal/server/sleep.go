package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/charmbracelet/x/ansi"
)

// sleepEvery is how often the server looks for sessions to put to sleep,
// ownWorkAfter how long after its Claude a process has to have started to
// count as the session's own work, and glance how long a window has to show
// a sleeping tab to wake it, so going past one doesn't.
const (
	sleepEvery   = 5 * time.Minute
	ownWorkAfter = time.Minute
	glance       = 300 * time.Millisecond
)

// asleepArgv is the program a sleeping session's tab runs: it only waits,
// whatever is typed.
var asleepArgv = []string{"/bin/sh", "-c", `trap '' INT QUIT TSTP; stty -echo; printf 'Asleep since it sat idle. It starts again when you open it.\r\n'; exec tail -f /dev/null`}

// awakeArgv is the program a session waking up runs. A var so tests can run
// one that isn't Claude.
var awakeArgv = func(r store.TabRecord) []string {
	return append([]string{"claude", "--resume", r.ClaudeSession}, r.ClaudeArgs...)
}

var errAsleep = errors.New("that session is asleep and is being woken: try again in half a minute")

// runSleep puts idle sessions to sleep, every sleepEvery, until the server
// closes.
func (s *Server) runSleep() {
	defer s.wg.Done()
	tick := time.NewTicker(sleepEvery)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-tick.C:
			s.sleepIdle(s.now())
		}
	}
}

// sleepIdle ends the Claude of every session idle for sleepAfterHours at
// now, leaving its tab as it is, and returns their tabs. wakeAsleep starts
// one again.
func (s *Server) sleepIdle(now time.Time) []string {
	after := time.Duration(s.tabs.cfg().SleepAfterHours) * time.Hour
	if after <= 0 {
		return nil
	}
	idle := slices.DeleteFunc(s.tabs.List(), func(t *Tab) bool { return !s.maySleep(t, now, after) })
	if len(idle) == 0 {
		return nil
	}
	procs, err := processes()
	if err != nil {
		log.Printf("server: can't list the processes, so no session is put to sleep: %v", err)
		return nil
	}
	var slept []string
	for _, t := range idle {
		id, c := t.Record.ID, t.Record.Claude
		if startedBySession(procs, c.PID) || s.setsTimers(c.Transcript) {
			continue
		}
		// Those before it can have taken minutes, so look again.
		t = s.tabs.Get(id)
		if t == nil || !s.maySleep(t, now, after) || !s.claimSleep(id) {
			continue
		}
		c = t.Record.Claude
		err := s.tabs.Renew(id, func(r store.TabRecord) store.TabRecord {
			if r.Draft || r.Claude == nil || !reflect.DeepEqual(*r.Claude, *c) {
				return store.TabRecord{} // it was used meanwhile
			}
			return asleepRecord(r)
		})
		s.setWakeFact(id, func(f *wakeFacts) { f.Sleeping = false })
		if errors.Is(err, errStopping) {
			return slept
		}
		if err != nil {
			log.Printf("server: couldn't put tab %s to sleep: %v", id, err)
		} else {
			slept = append(slept, id)
		}
		// What came while its Claude was ending found it not yet asleep.
		s.wakeIfShown(id)
		if s.deliveries.hasVisible(id) {
			s.wakeAsleep(id)
		}
		s.wakeWaiting(id)
	}
	return slept
}

// claimSleep keeps anything from being typed into tab id while its Claude
// is ended, and reports false when something already is on its way.
func (s *Server) claimSleep(id string) bool {
	claimed := false
	s.setWakeFact(id, func(f *wakeFacts) {
		claimed = !f.Starting && !f.Sleeping && !f.Rousing && !f.Settling
		f.Sleeping = f.Sleeping || claimed
	})
	return claimed
}

// maySleep reports whether t has sat idle for at least after at now, with
// nothing that keeps it awake but what it may be running (see sleepIdle).
func (s *Server) maySleep(t *Tab, now time.Time, after time.Duration) bool {
	id := t.Record.ID
	if !sleepable(t, now, after) || s.mainOf(t.Record.ProjectID) == id || s.calledFor()[id] || s.shownInWindow(id) || s.asksHowToResume(id) || menuKeys.MatchString(s.lowest(id)) {
		return false
	}
	return !slices.ContainsFunc(s.tabs.List(), func(o *Tab) bool { return o.Record.FloatOf == id || o.Record.PanelOf == id })
}

// sleepable reports whether t, as far as its record says, is a session that
// has sat idle for at least after, with nothing waiting on Ash.
func sleepable(t *Tab, now time.Time, after time.Duration) bool {
	r, c := t.Record, t.Record.Claude
	switch {
	case r.Kind != "claude" || c == nil || r.Asleep || r.Waking || r.Closing:
		return false
	case !r.InBar() || r.Role == roles.Harness || r.Key == "main":
		return false
	case c.Switched || !firstConversation(r):
		return false
	case c.State != claude.Done && c.State != "" || c.Look != "" || c.LookFlagged || r.Draft:
		return false
	case c.ID == "" || c.PID == 0 || c.PID != t.Term.ProgramPID():
		return false // none, or one started by hand in a shell
	case now.Sub(c.Since) < after || now.Sub(t.LastOutput) < after:
		return false
	}
	info, err := os.Stat(c.Transcript)
	return err == nil && info.Mode().IsRegular()
}

// firstConversation reports whether r's Claude is in the conversation it was
// started with. After a /clear it isn't, and what it ran in the background
// or set to wake it before that may go on, with nothing in its transcript to
// say so. Its state, none, is then no sign that it is idle either: one with
// no state in its first conversation was resumed and not used since.
func firstConversation(r store.TabRecord) bool {
	for i, a := range r.Argv[:max(len(r.Argv)-1, 0)] {
		if (a == "--resume" || a == "--session-id") && r.Argv[i+1] == r.Claude.ID {
			return true
		}
	}
	return false
}

// asleepRecord is r with the waiting program in place of its Claude. Its
// Claude keeps its state (done, or none), in no process.
func asleepRecord(r store.TabRecord) store.TabRecord {
	c := *r.Claude
	c.PID = 0
	r.Claude, r.ClaudeSession = &c, c.ID
	r.Argv, r.Cwd, r.Modes, r.Asleep, r.Replacing = asleepArgv, usableDir(r.Cwd), store.Modes{}, true, false
	return r
}

// awakeRecord is r, asleep, resuming its conversation. One that was done
// still is, so a post can be typed into it once its Claude is up.
func awakeRecord(r store.TabRecord) store.TabRecord {
	r.Argv, r.Cwd, r.Modes, r.Asleep, r.Waking = awakeArgv(r), usableDir(r.Cwd), store.Modes{}, false, true
	return r
}

// up reports whether tab id can be typed into: it isn't asleep, going to
// sleep, or waking with its Claude not at its prompt yet.
func (s *Server) up(id string) bool {
	if s.wakeFactsOf(id).Sleeping {
		return false
	}
	t := s.tabs.Get(id)
	return t == nil || !t.Record.Asleep && !t.Record.Waking
}

// wakeAsleep starts the Claude of tab id again if it is asleep, away from
// the caller's goroutine. Nothing is typed into it until awoken says so.
func (s *Server) wakeAsleep(id string) {
	if t := s.tabs.Get(id); t == nil || !t.Record.Asleep {
		return
	}
	claimed := false
	s.setWakeFact(id, func(f *wakeFacts) { claimed, f.Rousing = !f.Rousing, true })
	if !claimed {
		return
	}
	go func() {
		defer s.setWakeFact(id, func(f *wakeFacts) { f.Rousing = false })
		var err error
		for range 90 { // a reload of the tab may be under way
			if t := s.tabs.Get(id); t == nil || !t.Record.Asleep {
				return
			}
			if err = s.tabs.Renew(id, awakeRecord); err == nil {
				go s.flagResumeQuestion(id)
				return
			}
			select {
			case <-s.done:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
		log.Printf("server: couldn't wake tab %s: %v", id, err)
	}()
}

// wakeIfShown wakes tab id if it is asleep and a window still shows it in a
// moment.
func (s *Server) wakeIfShown(id string) {
	if t := s.tabs.Get(id); t == nil || !t.Record.Asleep {
		return
	}
	time.AfterFunc(glance, func() {
		if s.shownInWindow(id) {
			s.wakeAsleep(id)
		}
	})
}

// lowest is the last lines on tab id's screen that aren't blank, where
// Claude puts its questions and menus.
func (s *Server) lowest(id string) string {
	t := s.tabs.Get(id)
	if t == nil {
		return ""
	}
	lines, _, _ := t.Term.Screen()
	for i := range lines {
		lines[i] = ansi.Strip(lines[i])
	}
	lines = slices.DeleteFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "" })
	return strings.Join(lines[max(len(lines)-15, 0):], "\n")
}

// asksHowToResume reports whether tab id shows Claude's own question about
// resuming an old, long conversation. Text typed then would answer it.
func (s *Server) asksHowToResume(id string) bool {
	text := s.lowest(id)
	return strings.Contains(text, "Resume from summary") && strings.Contains(text, "Resume full session") ||
		strings.Contains(text, "Resume this conversation?")
}

// menuKeys is how Claude's menus and questions say which keys they take. No
// hook tells of one Ash opened himself (/model, say).
var menuKeys = regexp.MustCompile(`(?i)\b(esc|escape) to (cancel|exit|close|go back|dismiss)|\benter to (confirm|select|submit|continue)`)

// flagResumeQuestion watches tab id, just woken, for that question and flags
// the tab if it comes up, as only Ash can answer it.
func (s *Server) flagResumeQuestion(id string) {
	for range 120 {
		select {
		case <-s.done:
			return
		case <-time.After(500 * time.Millisecond):
		}
		if s.asksHowToResume(id) {
			if _, err := s.look(id, "Claude is asking how to resume this session"); err != nil {
				log.Printf("server: can't flag tab %s: %v", id, err)
			}
			return
		}
		if s.up(id) {
			return
		}
	}
}

// awoken is told of every hook a tab's Claude sends. The first from one that
// was woken says it is up. Once its screen has settled, it is given the post
// that woke it.
func (s *Server) awoken(tab string) {
	if t := s.tabs.Get(tab); t == nil || !t.Record.Waking {
		return
	}
	claimed := false
	s.setWakeFact(tab, func(f *wakeFacts) { claimed, f.Settling = !f.Settling, true })
	if !claimed {
		return
	}
	go func() {
		defer s.setWakeFact(tab, func(f *wakeFacts) { f.Settling = false })
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) || s.asksHowToResume(tab); {
			select {
			case <-s.done:
				return
			case <-time.After(200 * time.Millisecond):
			}
			if t := s.tabs.Get(tab); t == nil || time.Since(t.LastOutput) >= time.Second && !s.asksHowToResume(tab) {
				break
			}
		}
		s.tabs.update(tab, func(r *store.TabRecord) bool {
			was := r.Waking
			r.Waking = false
			return was
		})
		if !s.shownInWindow(tab) {
			s.wakeWaiting(tab)
		}
	}()
}

// process is one running program: how long it has run and its command.
type process struct {
	pid, ppid int
	elapsed   time.Duration
	command   string
}

func processes() ([]process, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,etime=,comm=").Output()
	if err != nil {
		return nil, err
	}
	var list []process
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		if elapsed, ok := parseElapsed(f[2]); ok {
			list = append(list, process{pid, ppid, elapsed, f[3]})
		}
	}
	return list, nil
}

// parseElapsed reads ps's etime: [[days-]hours:]minutes:seconds.
func parseElapsed(s string) (time.Duration, bool) {
	days, rest, ok := strings.Cut(s, "-")
	if !ok {
		days, rest = "0", s
	}
	total, err := strconv.Atoi(days)
	if err != nil {
		return 0, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	if len(parts) == 2 {
		parts = append([]string{"0"}, parts...)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		total = total*[]int{24, 60, 60}[i] + n
	}
	return time.Duration(total) * time.Second, true
}

// startedBySession reports whether Claude pid has a process under it that
// the session started itself (a dev server, say): one begun more than
// ownWorkAfter after it. What came up with it is its MCP servers, and
// InOut's own watcher can start at any time. A Claude not in list is taken
// to have one.
func startedBySession(list []process, pid int) bool {
	under := map[int][]process{}
	var began time.Duration
	found := false
	for _, p := range list {
		under[p.ppid] = append(under[p.ppid], p)
		if p.pid == pid {
			began, found = p.elapsed, true
		}
	}
	if !found {
		return true
	}
	for next := under[pid]; len(next) > 0; {
		p := next[0]
		next = append(next[1:], under[p.pid]...)
		command, _, _ := strings.Cut(p.command, " ")
		if filepath.Base(command) != "inout" && began-p.elapsed > ownWorkAfter {
			return true
		}
	}
	return false
}

// timerCheck is what setsTimers found in a transcript of this size.
type timerCheck struct {
	size   int64
	timers bool
}

// setsTimers reports whether the session in transcript ever set a timer or a
// watch, which end with its process. A transcript is read again only once
// it has changed. One that can't be read is taken to have.
func (s *Server) setsTimers(transcript string) bool {
	info, err := os.Stat(transcript)
	if err != nil {
		return true
	}
	s.wakeMu.Lock()
	known, ok := s.timerChecks[transcript]
	s.wakeMu.Unlock()
	if ok && known.size == info.Size() {
		return known.timers
	}
	f, err := os.Open(transcript)
	if err != nil {
		return true
	}
	defer f.Close()
	timers, err := usedTimers(f)
	if err != nil {
		return true
	}
	s.wakeMu.Lock()
	if s.timerChecks == nil {
		s.timerChecks = map[string]timerCheck{}
	}
	s.timerChecks[transcript] = timerCheck{info.Size(), timers}
	s.wakeMu.Unlock()
	return timers
}

// usedTimers reports whether a transcript has a call of a tool that sets a
// timer or a watch.
func usedTimers(r io.Reader) (bool, error) {
	in := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"tool_use"`)) {
			var entry struct {
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			var parts []struct{ Type, Name string }
			if json.Unmarshal(line, &entry) == nil && json.Unmarshal(entry.Message.Content, &parts) == nil {
				for _, p := range parts {
					if p.Type == "tool_use" && setsTimer(p.Name) {
						return true, nil
					}
				}
			}
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

func setsTimer(tool string) bool {
	return slices.Contains([]string{"ScheduleWakeup", "CronCreate", "Monitor"}, tool) || strings.HasSuffix(tool, "__watch")
}
