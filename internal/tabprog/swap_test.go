package tabprog

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/creack/pty"
)

// moving is a Swap in a test: what the server and the installed file say is
// their build, and the time.
type moving struct {
	*Swap
	server, file string // the version of each
	from, there  string // and which file: the server was started from, and is there now
	place        any
	busy         bool
	now          time.Time
	waits        []time.Duration
	asked, ran   int // the server, and the installed file
	view         tea.Model
}

func newMoving(t *testing.T) *moving {
	s := &moving{server: "old", file: "old", from: "1", there: "1", now: time.Unix(1000, 0), place: map[string]int{"top": 3}}
	s.Swap = NewSwap("t1", func() (any, bool) { return s.place, !s.busy })
	s.Swap.mine = Build{"old", "1"}
	s.Swap.now = func() time.Time { return s.now }
	s.Swap.serverBuild = func() (Build, error) { s.asked++; return Build{s.server, s.from}, nil }
	s.Swap.file = func() string { return s.there }
	s.Swap.fileBuild = func() (string, error) { s.ran++; return s.file, nil }
	s.Swap.after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		s.waits = append(s.waits, d)
		return func() tea.Msg { return msg }
	}
	s.view = s.watch(&keyed{})
	return s
}

// look is one look at whether there's a new build, and whether the view ends
// to be swapped for it.
func (s *moving) look() bool {
	s.now = s.now.Add(time.Minute)
	return s.lookNow()
}

func (s *moving) lookNow() bool {
	var msg tea.Msg = swapLookMsg{}
	for {
		if msg = swapFilter(s.view, msg); msg == (tea.QuitMsg{}) {
			return true
		}
		_, cmd := s.view.Update(msg)
		if cmd == nil {
			return false
		}
		if msg = cmd(); msg == (swapLookMsg{}) {
			return false // the next look
		}
	}
}

func TestSwapsOnceTheServerRunsTheInstalledBuild(t *testing.T) {
	s := newMoving(t)
	if s.look() || s.ran != 0 {
		t.Fatal("it swaps with no new build")
	}
	s.file = "new" // installed, and the server not restarted yet
	if s.look() || s.ran != 0 {
		t.Fatal("it swaps before the server has")
	}
	s.server = "new"
	if !s.look() {
		t.Fatal("it doesn't swap")
	}
}

// Two development builds of one commit have the same version, and are told
// apart by their file.
func TestSwapsToAnotherBuildOfTheSameVersion(t *testing.T) {
	s := newMoving(t)
	s.there = "2" // installed, and the server not restarted yet
	if s.look() || s.ran != 0 {
		t.Fatal("it swaps before the server has")
	}
	s.from = "2"
	if !s.look() {
		t.Fatal("it doesn't swap")
	}
	s = newMoving(t)
	s.from = "2" // the server's was put back since
	if s.look() || s.ran != 0 {
		t.Fatal("it swaps to a file the server wasn't started from")
	}
}

// A good build is tried soon, however long one before it was refused.
func TestAnotherBuildIsTriedSoon(t *testing.T) {
	s := newMoving(t)
	s.server = "bad"
	for range 8 {
		s.look()
	}
	s.server = "new"
	if s.look(); s.wait != 2*swapEvery {
		t.Errorf("after another build it waits %v, want %v", s.wait, 2*swapEvery)
	}
}

// swaps runs s's view in a terminal until it ends, and gives what it was
// told. each is called as each program is made.
func (s *moving) run(t *testing.T, view tea.Model, each func(int, *tea.Program)) error {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	// Only the holder's end is closed, as when a tab closes. The view's own is
	// its standard output, which nothing closes: newOn may still be asking it
	// for its size after the view has ended. It's closed once nothing has it.
	t.Cleanup(func() { ptmx.Close() })
	go io.Copy(io.Discard, ptmx) // what it draws has to be read
	s.Swap.program = func(m tea.Model) *tea.Program {
		return newOn(tty, m, tea.WithInput(nil), tea.WithOutput(tty), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	}
	n := 0
	done := make(chan error, 1)
	go func() {
		done <- s.Run(view, func(p *tea.Program) func() { n++; each(n, p); return func() {} }, nil)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("it doesn't end")
		return nil
	}
}

// When the new build can't be started, the view goes on where it was, and
// what is typed then reaches it.
func TestTheViewGoesOnWhenTheNewBuildDoesntStart(t *testing.T) {
	s := newMoving(t)
	s.server, s.file = "new", "new"
	s.now = s.now.Add(time.Minute)
	tried := 0
	s.Swap.exec = func(string, []string, []string) error { tried++; return errors.New("no") }
	s.Swap.after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		if tried > 0 {
			return nil // one look is enough
		}
		return func() tea.Msg { return msg }
	}
	view := &keyed{}
	err := s.run(t, view, func(n int, p *tea.Program) {
		if n == 2 {
			go func() {
				p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
				p.Send(HangUp{})
			}()
		}
	})
	if err != nil || tried != 1 || view.keys != "j" {
		t.Errorf("it ended with %v, tried the new build %d times, and was then typed %q", err, tried, view.keys)
	}
}

// A tab that closes as a new build is found isn't started again in it.
func TestNoNewBuildInATabThatCloses(t *testing.T) {
	s := newMoving(t)
	s.server, s.file = "new", "new"
	s.now = s.now.Add(time.Minute)
	started := false
	s.Swap.exec = func(string, []string, []string) error { started = true; return nil }
	var once sync.Once
	s.Swap.fileBuild = func() (string, error) {
		once.Do(func() { syscall.Kill(os.Getpid(), syscall.SIGHUP); time.Sleep(100 * time.Millisecond) })
		return "new", nil
	}
	if err := s.run(t, &keyed{}, func(int, *tea.Program) {}); err != nil || started {
		t.Errorf("it ended with %v, and the new build was started: %v", err, started)
	}
}

// What is typed before the new build has gone back to where the older one
// was waits until it has, and then comes in order.
func TestTypedBeforeThePlaceIsBack(t *testing.T) {
	s := newMoving(t)
	view, back := &keyed{}, false
	s.Starting = func() bool { return !back }
	s.view = s.watch(view)
	for _, k := range "de" {
		s.view.Update(tea.KeyPressMsg{Code: k, Text: string(k)})
	}
	if view.keys != "" {
		t.Fatalf("it was given %q before", view.keys)
	}
	back = true
	s.view.Update(swapLookMsg{}) // whatever comes next
	s.view.Update(tea.WindowSizeMsg{})
	s.view.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	if view.keys != "def" {
		t.Errorf("it was given %q, want def", view.keys)
	}
}

// A file that isn't the server's build, or doesn't run, isn't swapped to, and
// it's run less and less often to find that out.
func TestNotSwappedForAnotherFile(t *testing.T) {
	s := newMoving(t)
	s.server = "new"
	for range 8 {
		if s.look() {
			t.Fatal("swapped to a file that isn't the server's build")
		}
	}
	s.Swap.fileBuild = func() (string, error) { return "new", errors.New("killed") }
	if s.look() {
		t.Fatal("swapped to a file that doesn't run")
	}
	for i := 2; i < len(s.waits); i++ {
		if s.waits[i] < s.waits[i-1] || s.waits[i] > swapAgainMost {
			t.Fatalf("waited %v", s.waits)
		}
	}
	if last := s.waits[len(s.waits)-1]; last != swapAgainMost {
		t.Errorf("it still looks every %v", last)
	}
}

// Nothing is asked while something is half written, and it swaps once it's not.
func TestSwapWaitsForWhatIsHalfWritten(t *testing.T) {
	s := newMoving(t)
	s.server, s.file, s.busy = "new", "new", true
	if s.look() || s.asked != 0 || s.ran != 0 {
		t.Fatalf("with something half written it swapped, or asked %d and ran %d", s.asked, s.ran)
	}
	s.busy = false
	if !s.look() {
		t.Error("it doesn't swap once that has gone")
	}
}

// Something begun while the installed file was being asked, or once it has
// answered, stops the swap.
func TestSwapStoppedAtTheLastMoment(t *testing.T) {
	for name, begin := range map[string]func(*moving){
		"half written": func(s *moving) { s.busy = true },
		"a key":        func(s *moving) { s.view.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}) },
	} {
		s := newMoving(t)
		s.server = "new"
		s.Swap.fileBuild = func() (string, error) { begin(s); return "new", nil }
		if s.look() || s.carried != nil {
			t.Errorf("%s: swapped all the same", name)
		}
		s = newMoving(t)
		s.now = s.now.Add(time.Minute)
		_, cmd := s.view.Update(swapFoundMsg{moved: Build{"new", "1"}})
		begin(s)
		if msg := swapFilter(s.view, cmd()); msg != (swapNowMsg{}) || s.carried != nil {
			t.Errorf("%s, once it had answered: swapped all the same", name)
		}
	}
}

func TestSwapWaitsForQuiet(t *testing.T) {
	for _, msg := range []tea.Msg{tea.KeyPressMsg{Code: 'j', Text: "j"}, tea.PasteMsg{Content: "x"}, tea.MouseWheelMsg{}, tea.MouseMotionMsg{}, tea.MouseClickMsg{}, tea.MouseReleaseMsg{}} {
		s := newMoving(t)
		s.server, s.file = "new", "new"
		s.view.Update(msg)
		s.now = s.now.Add(swapQuiet / 2)
		if s.lookNow() {
			t.Errorf("%T: it swaps while the tab is in use", msg)
		}
		s.now = s.now.Add(swapQuiet)
		if !s.lookNow() {
			t.Errorf("%T: it doesn't swap after", msg)
		}
	}
}

// The new build is started with the same arguments, in the same place, and
// takes the place out of its environment. When it can't be started the view
// goes on, and waits before it tries again.
func TestTheNewBuildIsGivenThePlace(t *testing.T) {
	t.Setenv(carriedEnv, "an older one")
	s := newMoving(t)
	s.server, s.file = "new", "new"
	if !s.look() {
		t.Fatal("it doesn't swap")
	}
	var argv, env []string
	s.Swap.exec = func(_ string, a, e []string) error { argv, env = a, e; return errors.New("no") }
	if err := s.start(); err == nil {
		t.Fatal("start says it went")
	}
	if len(argv) != len(os.Args) || argv[0] != os.Args[0] {
		t.Errorf("started as %q, want %q", argv, os.Args)
	}
	given := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, carriedEnv+"="); ok {
			given++
			t.Setenv(carriedEnv, v)
		}
	}
	var place map[string]int
	if given != 1 || !Carried(&place) || place["top"] != 3 {
		t.Errorf("given %d places, and it reads as %v", given, place)
	}
	if _, left := os.LookupEnv(carriedEnv); left || Carried(&place) {
		t.Error("the place stays in the environment")
	}
	if s.carried != nil || s.wait <= swapEvery {
		t.Errorf("after a failure it still carries %q, and waits %v", s.carried, s.wait)
	}
}

func TestCarriedIsNothingItCantRead(t *testing.T) {
	var place map[string]int
	b, _ := json.Marshal([]int{1})
	for _, v := range []string{"", "{", string(b)} {
		t.Setenv(carriedEnv, v)
		if Carried(&place) {
			t.Errorf("%q reads as a place", v)
		}
	}
}
