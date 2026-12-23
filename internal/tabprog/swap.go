package tabprog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/version"
)

// This file has a program in a tab move to a new build of InOut by itself.
// After an install the server and the holders run the new one, but the
// program goes on as it was, for as long as the tab is open. It is the one
// that knows whether something in it is half written, so it sees to it: the
// new build is started in its place (the same process and terminal) and told
// where Ash was.

const (
	// swapEvery is how often it looks for a new build, and swapAgainMost the
	// longest it waits after one it couldn't move to.
	swapEvery     = 10 * time.Second
	swapAgainMost = 10 * time.Minute
	// swapQuiet is how long nothing must have been typed or clicked.
	swapQuiet = 3 * time.Second
	// swapCallWait is the longest it waits for the server, or for the
	// installed file, to say which build it is.
	swapCallWait = 5 * time.Second
)

// carriedEnv is the variable the new build finds the place in.
const carriedEnv = "INOUT_CARRIED"

// Swap moves a program to a new build. The program runs the view Watch gives,
// and when that ends and Due says so, calls Go.
type Swap struct {
	place func() (any, bool)

	wait    time.Duration // until the next look
	used    time.Time     // when something was last typed or clicked
	carried []byte        // the place, once the view has ended to be swapped

	mine                   string
	serverBuild, fileBuild func() (string, error)
	exec                   func(bin string, argv, env []string) error
	now                    func() time.Time
	after                  func(time.Duration, tea.Msg) tea.Cmd
}

// NewSwap is a Swap for tab's program. place gives where Ash is in it, for
// Carried in the new build to read, and ok false while anything is half
// written or on its way to the server.
func NewSwap(tab string, place func() (at any, ok bool)) *Swap {
	return &Swap{place: place, wait: swapEvery, mine: version.Version, now: time.Now, exec: syscall.Exec,
		serverBuild: func() (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), swapCallWait)
			defer cancel()
			var build string
			err := client.Call(ctx, "build", tab, nil, &build)
			return build, err
		},
		fileBuild: installedBuild,
		after: func(d time.Duration, msg tea.Msg) tea.Cmd {
			return tea.Tick(d, func(time.Time) tea.Msg { return msg })
		}}
}

// installedBuild is the build of the file this program was started from, as it
// is now. It has to run to say, so one that doesn't is never moved to.
func installedBuild() (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), swapCallWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output()
	return strings.TrimSpace(string(out)), err
}

// Messages between the looks: it's time for one, and what it found.
type (
	swapLookMsg  struct{}
	swapFoundMsg struct {
		moved bool // the server runs another build than this
		err   error
	}
)

// Watch is view m, ending when there's a new build to swap it for.
func (s *Swap) Watch(m tea.Model) tea.Model { return &swapView{Model: m, s: s} }

type swapView struct {
	tea.Model
	s *Swap
}

func (v *swapView) Init() tea.Cmd { return tea.Batch(v.Model.Init(), v.s.later()) }

func (v *swapView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := v.s
	switch msg := msg.(type) {
	case swapLookMsg:
		if _, ok := s.free(); !ok {
			return v, s.later()
		}
		return v, s.look
	case swapFoundMsg:
		switch {
		case msg.err != nil:
			s.failed()
			return v, s.later()
		case !msg.moved:
			s.wait = swapEvery
			return v, s.later()
		}
		at, ok := s.free()
		if !ok {
			return v, s.later()
		}
		b, err := json.Marshal(at)
		if err != nil {
			s.failed()
			return v, s.later()
		}
		s.carried = b
		return v, tea.Quit
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg, tea.MouseMotionMsg:
		s.used = s.now()
	}
	_, cmd := v.Model.Update(msg)
	return v, cmd
}

// free is the place, when the view may end now.
func (s *Swap) free() (any, bool) {
	if s.now().Sub(s.used) < swapQuiet {
		return nil, false
	}
	return s.place()
}

func (s *Swap) later() tea.Cmd { return s.after(s.wait, swapLookMsg{}) }

func (s *Swap) failed() { s.wait = min(2*s.wait, swapAgainMost) }

// look asks the server for its build. An older one doesn't know the call, and
// one that is restarting doesn't answer: neither is anything to move to. The
// installed file has to be the same build, as it's replaced a moment before
// the server is.
func (s *Swap) look() tea.Msg {
	server, err := s.serverBuild()
	if err != nil || server == "" || server == s.mine {
		return swapFoundMsg{}
	}
	file, err := s.fileBuild()
	if err == nil && file != server {
		err = errors.New("the installed file is build " + file + " and the server is " + server)
	}
	return swapFoundMsg{moved: err == nil, err: err}
}

// Due reports whether the view ended to be swapped.
func (s *Swap) Due() bool { return s.carried != nil }

// Go starts the new build in place of this program. It returns only when that
// fails: the view is then run again, as it was.
func (s *Swap) Go() error {
	at := s.carried
	s.carried = nil
	s.failed()
	// The terminal is as it was before the view: what's typed before the new
	// one is up would be shown, and ctrl+c would end the tab.
	if fd := os.Stdin.Fd(); term.IsTerminal(fd) {
		term.MakeRaw(fd)
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	env := []string{carriedEnv + "=" + string(at)}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, carriedEnv+"=") {
			env = append(env, kv)
		}
	}
	return s.exec(bin, os.Args, env)
}

// Carried reads the place an older build left for this one into at, and takes
// it out of the environment. It reports whether there was one.
func Carried(at any) bool {
	v, ok := os.LookupEnv(carriedEnv)
	os.Unsetenv(carriedEnv)
	return ok && json.Unmarshal([]byte(v), at) == nil
}
