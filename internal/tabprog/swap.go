package tabprog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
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
// where the user was.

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

// Swap moves a program to a new build.
type Swap struct {
	// Starting, when set, reports whether the view hasn't yet gone back to
	// where the older build was. What's typed until then waits, as it's meant
	// for what was there.
	Starting func() bool
	// Lingers is whether the view ends by itself some time after a HangUp.
	// Any other is ended at one.
	Lingers bool

	place func() (any, bool)

	wait    time.Duration // until the next look
	used    time.Time     // when something was last typed or clicked
	held    []tea.Msg     // typed and clicked while Starting
	refused string        // the server's build when it last couldn't move
	carried []byte        // the place, once the view has ended to be swapped

	mine        Build
	serverBuild func() (Build, error)
	file        func() string          // the installed file, as it is now (fileID)
	fileBuild   func() (string, error) // the build it says it is
	exec        func(bin string, argv, env []string) error
	program     func(tea.Model) *tea.Program
	now         func() time.Time
	after       func(time.Duration, tea.Msg) tea.Cmd
}

// Build is a build of InOut that is running: its version, and the file it was
// started from as it was then. Two development builds of one commit have the
// same version (v1.2-3-gabc-dirty), and only the file tells them apart.
type Build struct {
	Version string `json:"version"`
	File    string `json:"file"`
}

func (b Build) String() string { return b.Version + " " + b.File }

// Running is the build of this process.
func Running() Build { return Build{version.Version, startedFrom} }

// Installed is build version, with the file at bin as it is now.
func Installed(version, bin string) Build { return Build{version, fileID(bin)} }

// startedFrom is read as the process starts, as the file can be replaced
// at any time after.
var startedFrom = installedFile()

// installedFile is which file is now where this program was started from, "" when there's
// none. An install puts another there.
func installedFile() string {
	bin, err := os.Executable()
	if err != nil {
		return ""
	}
	return fileID(bin)
}

func fileID(bin string) string {
	st, err := os.Stat(bin)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano())
}

// NewSwap is a Swap for tab's program. place gives where the user is in it, for
// Carried in the new build to read, and ok false while anything is half
// written or on its way to the server.
func NewSwap(tab string, place func() (at any, ok bool)) *Swap {
	return &Swap{place: place, wait: swapEvery, mine: Running(), now: time.Now, exec: syscall.Exec, program: New,
		serverBuild: func() (Build, error) {
			ctx, cancel := context.WithTimeout(context.Background(), swapCallWait)
			defer cancel()
			var build Build
			err := client.Call(ctx, "build", tab, nil, &build)
			return build, err
		},
		file:      installedFile,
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
		moved Build // what the server runs, when it isn't this
		err   error // why it can't be moved to
	}
	// swapNowMsg ends the view, unless something was begun since (swapFilter).
	swapNowMsg struct{}
)

// Run runs view m until it ends, or a new build takes over. start, unless nil,
// is told of the program each time it's made, and what it gives is called
// when that has ended. ended, unless nil, is called after the view has, and
// before the new build is started.
func (s *Swap) Run(m tea.Model, start func(*tea.Program) (stop func()), ended func() error) error {
	hung := make(chan os.Signal, 1)
	signal.Notify(hung, syscall.SIGHUP)
	defer signal.Stop(hung)
	view := s.watch(m)
	for {
		p := s.program(view)
		stop := func() {}
		if start != nil {
			stop = start(p)
		}
		over, closing := make(chan struct{}), false
		listened := make(chan struct{})
		go func() {
			defer close(listened)
			select {
			case <-hung: // the tab is closing, which Bubble Tea doesn't listen for
				closing = true
				p.Send(HangUp{})
			case <-over:
			}
		}()
		_, err := p.Run()
		close(over)
		<-listened
		stop()
		if ended != nil {
			if eerr := ended(); err == nil {
				err = eerr
			}
		}
		if err != nil || closing || s.carried == nil {
			return err
		}
		select {
		case <-hung:
			return nil // the tab closed just now
		default:
		}
		s.start() // it comes back only if it couldn't: the view goes on
	}
}

// HangUp is the tab closing.
type HangUp struct{}

// watch is view m, ending when there's a new build to swap it for.
func (s *Swap) watch(m tea.Model) tea.Model { return &swapView{Model: m, s: s} }

// swapFilter has the look at whether the view may end, and its end, be one
// step: Bubble Tea ends at a QuitMsg from here with nothing taken in
// between, where after a tea.Quit from Update what was typed meanwhile
// comes first.
func swapFilter(m tea.Model, msg tea.Msg) tea.Msg {
	v, ok := m.(*swapView)
	if _, now := msg.(swapNowMsg); !ok || !now {
		return msg
	}
	at, ok := v.s.free()
	if !ok {
		return msg
	}
	b, err := json.Marshal(at)
	if err != nil {
		return msg
	}
	v.s.carried = b
	return tea.QuitMsg{}
}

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
			s.failed(msg.moved)
			return v, s.later()
		case msg.moved == Build{}:
			s.wait = swapEvery
			return v, s.later()
		}
		return v, func() tea.Msg { return swapNowMsg{} }
	case swapNowMsg: // something was begun
		return v, s.later()
	case HangUp:
		if !s.Lingers {
			return v, tea.Quit
		}
	case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseWheelMsg, tea.MouseMotionMsg:
		s.used = s.now()
		if s.starting() {
			s.held = append(s.held, msg)
			return v, nil
		}
	}
	_, cmd := v.Model.Update(msg)
	if len(s.held) == 0 || s.starting() {
		return v, cmd
	}
	cmds := []tea.Cmd{cmd}
	for _, was := range s.held {
		_, cmd := v.Model.Update(was)
		cmds = append(cmds, cmd)
	}
	s.held = nil
	return v, tea.Batch(cmds...)
}

func (s *Swap) starting() bool { return s.Starting != nil && s.Starting() }

// free is the place, when the view may end now.
func (s *Swap) free() (any, bool) {
	if s.now().Sub(s.used) < swapQuiet {
		return nil, false
	}
	return s.place()
}

func (s *Swap) later() tea.Cmd { return s.after(s.wait, swapLookMsg{}) }

// failed has it wait longer before it tries the build to again. Another build
// is tried at the usual pace.
func (s *Swap) failed(to Build) {
	if b := to.String(); b != s.refused {
		s.wait, s.refused = swapEvery, b
	}
	s.wait = min(2*s.wait, swapAgainMost)
}

// look asks the server for its build. An older one doesn't know the call, and
// one that is restarting doesn't answer: neither is anything to move to. The
// installed file has to be the one the server was started from, as it's
// replaced a moment before the server is.
func (s *Swap) look() tea.Msg {
	server, err := s.serverBuild()
	if err != nil || server.Version == "" || server == s.mine {
		return swapFoundMsg{}
	}
	found := swapFoundMsg{moved: server}
	if s.file() != server.File {
		found.err = errors.New("the installed file isn't the one the server was started from")
		return found
	}
	build, err := s.fileBuild()
	if err == nil && build != server.Version {
		err = errors.New("the installed file is build " + build + " and the server is " + server.Version)
	}
	found.err = err
	return found
}

// start starts the new build in place of this program. It returns only when
// that fails: the view is then run again, as it was.
func (s *Swap) start() error {
	at := s.carried
	s.carried = nil
	s.wait = min(2*s.wait, swapAgainMost)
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
