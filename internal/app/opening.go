package app

// This file is the window before there's a server to show the tabs of. It
// draws at once, and says what InOut is waiting for when that takes long
// enough to notice. The window itself takes over with its first list of tabs.
//
// The user can't see yet which tab they'll land on, so of what they type only the text is
// kept, and put in that tab in one go. Enter isn't passed on: it could answer
// a question they haven't seen, or run something.

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/perflog"
)

// typedOpening starts what the window says of what was typed before it showed.
const typedOpening = "What you typed while InOut started "

// openingAfter is how long starting takes before the loading screen shows: a
// quick start goes from nothing to the window.
const openingAfter = 300 * time.Millisecond

// openingLong is how long one step takes before it shows its seconds.
const openingLong = 2 * time.Second

// Say tells the loading screen what InOut is waiting for, and anything to add
// under it.
type Say func(what, more string)

// Opening is the program's model: the loading screen, then the window.
type Opening struct {
	m       *Model
	window  *Paced
	connect func(context.Context, Say) (Server, error)
	now     func() time.Time

	ctx  context.Context
	stop context.CancelFunc
	said chan openingSaysMsg

	joined bool      // there's a server
	began  time.Time // when the program started
	what   openingSaysMsg
	since  time.Time // when it began to wait for what
	w, h   int
	before []tea.Msg // what the terminal said before there was a server, for the window
	typed  openingTyped
	err    error
}

// openingTyped is what the user has typed before the window shows.
type openingTyped struct {
	text  string
	keys  bool // and keys that aren't text, enter among them
	lines bool // and a paste of more than one line, which a shell could run
	over  bool // too much to keep
}

type (
	openingSaysMsg struct{ what, more string }
	openingDoneMsg struct {
		srv Server
		err error
	}
	openingTickMsg struct{}
)

// NewOpening is a window made with o that reaches its server with connect,
// drawing meanwhile. It's told to stop trying when the user leaves.
func NewOpening(o Options, connect func(context.Context, Say) (Server, error)) *Opening {
	m := New(nil, o)
	p := &Opening{m: m, window: NewPaced(m), connect: connect, now: m.now, said: make(chan openingSaysMsg, 8)}
	p.ctx, p.stop = context.WithCancel(context.Background())
	p.what = openingSaysMsg{what: "Starting InOut"}
	p.began = p.now()
	p.since = p.began
	return p
}

// Err is why the window never opened, nil when it did or the user left first.
func (o *Opening) Err() error { return o.err }

// Left is the window's Left, once the program has ended.
func (o *Opening) Left() {
	o.stop()
	if o.joined {
		o.m.Left()
	}
}

// opening reports whether the loading screen is up, or would be were it slow.
func (o *Opening) opening() bool {
	return !o.joined || o.m.starting && o.m.link != linkUnreachable
}

// Time has t time InOut opening, for the log of slow moments.
func (o *Opening) Time(t *perflog.Opening) { o.window.timing.opening = t }

func (o *Opening) Init() tea.Cmd {
	o.window.timing.step(o.what.what)
	o.window.onHangup() // the terminal can be closed while InOut starts too
	reach := func() tea.Msg {
		defer close(o.said)
		srv, err := o.connect(o.ctx, func(what, more string) {
			select {
			case o.said <- openingSaysMsg{what, more}:
			default: // nobody is drawing
			}
		})
		return openingDoneMsg{srv, err}
	}
	return tea.Batch(reach, o.hear(), o.tick(openingAfter))
}

// hear waits for the next thing connect says.
func (o *Opening) hear() tea.Cmd {
	return func() tea.Msg {
		if says, ok := <-o.said; ok {
			return says
		}
		return nil
	}
}

func (o *Opening) tick(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return openingTickMsg{} })
}

func (o *Opening) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case openingSaysMsg:
		if !o.joined { // else it's late, and what it says is over
			o.says(msg)
		}
		return o, o.hear()
	case openingTickMsg:
		if !o.opening() {
			return o, nil
		}
		return o, o.tick(time.Second)
	case openingDoneMsg:
		if msg.err != nil {
			o.err = msg.err
			if errors.Is(o.ctx.Err(), context.Canceled) {
				o.err = nil // the user left
			}
			return o, tea.Quit
		}
		return o, o.join(msg.srv)
	}
	if !o.opening() {
		_, cmd := o.window.Update(msg)
		return o, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			o.stop()
			return o, tea.Quit
		}
		o.typed.key(msg)
		return o, nil
	case tea.PasteMsg:
		o.typed.paste(msg.Content)
		return o, nil
	case tea.KeyReleaseMsg, tea.MouseMsg:
		return o, nil
	case tea.WindowSizeMsg:
		o.w, o.h = msg.Width, msg.Height
	}
	if !o.joined {
		o.before = append(o.before, msg)
		return o, nil
	}
	_, cmd := o.window.Update(msg)
	if !o.opening() {
		cmd = tea.Batch(cmd, o.give())
	}
	return o, cmd
}

// says notes what InOut is waiting for now.
func (o *Opening) says(msg openingSaysMsg) {
	o.window.timing.step(msg.what)
	if msg.what != o.what.what {
		o.since = o.now()
	}
	o.what = msg
}

// join gives the window its server, and what the terminal has said so far.
func (o *Opening) join(srv Server) tea.Cmd {
	o.joined, o.m.srv = true, srv
	o.m.takeShowsOnly(srv)
	if s, ok := srv.(interface{ NeedsYou() string }); ok {
		o.m.openOn = s.NeedsYou()
	}
	if s, ok := srv.(interface{ Light() bool }); ok {
		if s.Light() != o.m.light && o.m.set.Theme.Pair() {
			o.m.look.id = "" // so that one that can't be read is made up for, as New does
		}
		o.m.sideIs(s.Light())
	}
	o.says(openingSaysMsg{what: "Getting your tabs"})
	cmds := []tea.Cmd{o.window.Init()}
	for _, msg := range o.before {
		_, cmd := o.window.Update(msg)
		cmds = append(cmds, cmd)
	}
	o.before = nil
	return tea.Batch(cmds...)
}

// give puts what the user typed in the tab the window has opened on, or says why
// it isn't there.
func (o *Opening) give() tea.Cmd {
	t, m := o.typed, o.m
	o.typed = openingTyped{}
	switch {
	case t.over:
		m.notice = typedOpening + "was too much to keep, so none of it was sent"
		return nil
	case t.text == "" && !t.keys && !t.lines:
		return nil
	case t.text == "":
		m.notice = "Nothing you pressed while InOut started was passed on"
		return nil
	case m.shell.float == nil && (m.focused == "" || m.keysNowhere()):
		m.notice = typedOpening + "was dropped, as no session is open"
		return nil
	case slices.Contains(m.waitingOrder(), cmp.Or(m.termID(), m.topHarnessID())):
		m.notice = typedOpening + "was dropped, as this session is asking you something"
		return nil
	}
	was := m.notice
	_, cmd := o.window.Update(tea.PasteMsg{Content: t.text})
	m.openHeld = len(m.floatHeld) > 0
	switch {
	case m.notice != was: // it couldn't go in, and that says why
	case t.lines:
		m.notice = typedOpening + "is kept, but not the paste of several lines"
	case t.keys:
		m.notice = typedOpening + "is kept, but enter and other keys weren't passed on"
	}
	return cmd
}

// key takes key press k.
func (t *openingTyped) key(k tea.KeyPressMsg) {
	switch {
	case k.String() == "backspace":
		_, n := utf8.DecodeLastRuneInString(t.text)
		t.text = t.text[:len(t.text)-n]
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper) == 0:
		t.add(k.Text)
	default:
		t.keys = true
	}
}

func (t *openingTyped) paste(text string) {
	if strings.ContainsAny(text, "\r\n") {
		t.lines = true
		return
	}
	t.add(text)
}

func (t *openingTyped) add(text string) {
	if t.over || len(t.text)+len(text) > heldMax {
		t.text, t.over = "", true // part of it is no use
		return
	}
	t.text += text
}

// line is what the loading screen says of what has been typed.
func (t *openingTyped) line() string {
	switch n := characters(utf8.RuneCountInString(t.text)); {
	case t.over:
		return "Too much typed to keep, so none of it will be sent"
	case t.lines:
		return "A paste of several lines isn't kept until your tab opens"
	case t.keys:
		return "Only text is kept until your tab opens, not enter or other keys"
	case n != "":
		return n + " kept for the tab that opens"
	}
	return ""
}

func (o *Opening) View() tea.View {
	if !o.opening() {
		o.window.timing.shows(showsWindow)
		return o.window.View()
	}
	content := ""
	if o.now().Sub(o.began) >= openingAfter {
		content = o.loading()
	}
	if content != "" {
		o.window.timing.shows(showsLoading)
	}
	v := tea.NewView(content)
	v.AltScreen, v.ReportFocus, v.MouseMode = true, true, tea.MouseModeAllMotion // as the window has them
	if t := o.m.theme; t.Paint {
		v.BackgroundColor, v.ForegroundColor = t.Background, t.Text
	}
	return v
}

// loading is the loading screen, in the middle of the window.
func (o *Opening) loading() string {
	if o.w <= 0 || o.h <= 0 {
		return ""
	}
	t := o.m.theme
	text, muted := lipgloss.NewStyle().Foreground(t.Text), lipgloss.NewStyle().Foreground(t.Muted)
	what := text.Render(o.what.what)
	if took := o.now().Sub(o.since); took >= openingLong {
		what += muted.Render(" · " + strconv.Itoa(int(took.Seconds())) + " s")
	}
	lines := []string{o.m.topLogo(), "", what, muted.Render(o.what.more), "", text.Render(o.typed.line()), muted.Render("ctrl+c leaves")}
	lines = lines[:min(len(lines), o.h)]
	for i, line := range lines {
		line = ansi.Truncate(line, o.w, "…")
		lines[i] = strings.Repeat(" ", (o.w-ansi.StringWidth(line))/2) + line
	}
	return strings.Repeat("\n", (o.h-len(lines))/2) + strings.Join(lines, "\n")
}

// Terminal is the terminal InOut is drawn in, for tea.WithOutput: see
// Paced.Terminal.
func (o *Opening) Terminal(file *os.File) *Terminal { return o.window.Terminal(file) }
