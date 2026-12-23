package tabprog

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// moving is a Swap in a test: what the server and the installed file say is
// their build, and the time.
type moving struct {
	*Swap
	server, file string
	place        any
	busy         bool
	now          time.Time
	waits        []time.Duration
	asked, ran   int // the server, and the installed file
	view         tea.Model
}

func newMoving(t *testing.T) *moving {
	s := &moving{server: "old", file: "old", now: time.Unix(1000, 0), place: map[string]int{"top": 3}}
	s.Swap = NewSwap("t1", func() (any, bool) { return s.place, !s.busy })
	s.Swap.mine = "old"
	s.Swap.now = func() time.Time { return s.now }
	s.Swap.serverBuild = func() (string, error) { s.asked++; return s.server, nil }
	s.Swap.fileBuild = func() (string, error) { s.ran++; return s.file, nil }
	s.Swap.after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		s.waits = append(s.waits, d)
		return func() tea.Msg { return msg }
	}
	s.view = s.Watch(&keyed{})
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
		_, cmd := s.view.Update(msg)
		if cmd == nil {
			return false
		}
		switch msg = cmd(); msg.(type) {
		case tea.QuitMsg:
			return true
		case swapLookMsg:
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
	if !s.Due() {
		t.Error("the view ended to be swapped, and Due says not")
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

// Something begun while the installed file was being asked stops the swap.
func TestSwapStoppedAtTheLastMoment(t *testing.T) {
	for name, begin := range map[string]func(*moving){
		"half written": func(s *moving) { s.busy = true },
		"a key":        func(s *moving) { s.view.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}) },
	} {
		s := newMoving(t)
		s.server = "new"
		s.Swap.fileBuild = func() (string, error) { begin(s); return "new", nil }
		if s.look() || s.Due() {
			t.Errorf("%s: swapped all the same", name)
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
	if err := s.Go(); err == nil {
		t.Fatal("Go says it went")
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
	if s.Due() || s.wait <= swapEvery {
		t.Errorf("after a failure it's due %v, and waits %v", s.Due(), s.wait)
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
