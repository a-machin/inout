package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// opened is a program starting, with a clock that only step moves. srv is the
// server it will have.
type opened struct {
	*Opening
	t   *testing.T
	srv *fakeServer
	at  time.Time
}

func newOpened(t *testing.T) *opened {
	t.Helper()
	o := &opened{t: t, srv: newFake(), at: time.Now()}
	o.Opening = NewOpening(Options{Settings: testSettings(t), Home: "/home/me", Now: func() time.Time { return o.at }}, nil)
	o.window.now = o.Opening.now
	o.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	return o
}

func (o *opened) step(d time.Duration) { o.at = o.at.Add(d); o.Update(openingTickMsg{}) }
func (o *opened) plain() string        { return ansi.Strip(o.View().Content) }

func (o *opened) types(names ...string) {
	for _, n := range names {
		o.Update(key(n))
	}
}

// lists gives the window its first tabs, once it has a server.
func (o *opened) lists(tabs []protocol.TabInfo) {
	o.Update(openingDoneMsg{srv: o.srv})
	o.srv.take()
	o.Update(serverMsg{gen: o.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects}})
}

// waitingOn is quietTabs with tab id asking the user something, so that the window
// opens on it.
func waitingOn(id string) []protocol.TabInfo {
	tabs := quietTabs()
	tabs[tabIndex(tabs, id)].State = "needs_you"
	return tabs
}

// noHarness is quietTabs without the main harness, so that the window opens on
// the first tab at the top level.
func noHarness() []protocol.TabInfo {
	return slices.DeleteFunc(quietTabs(), func(t protocol.TabInfo) bool { return t.ID == "h" })
}

func TestAQuickStartShowsNoLoadingScreen(t *testing.T) {
	o := newOpened(t)
	o.step(openingAfter - time.Millisecond)
	if got := strings.TrimSpace(o.plain()); got != "" {
		t.Fatalf("it shows %q", got)
	}
	o.lists(quietTabs())
	if got := o.plain(); strings.Contains(got, "ctrl+c leaves") || !strings.Contains(got, "PROJECTS") && !strings.Contains(got, "Alpha") {
		t.Fatalf("the window isn't there:\n%s", got)
	}
}

func TestASlowStartSaysWhatItIsWaitingFor(t *testing.T) {
	o := newOpened(t)
	o.step(openingAfter)
	has := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(o.plain(), w) {
				t.Errorf("it doesn't say %q:\n%s", w, o.plain())
			}
		}
	}
	has("InOut", "Starting InOut", "ctrl+c leaves")
	o.Update(openingSaysMsg{"Waiting for the old InOut to stop", "Your sessions keep running"})
	o.step(6 * time.Second)
	has("Waiting for the old InOut to stop · 6 s", "Your sessions keep running")
	o.Update(openingSaysMsg{"Starting the new InOut", ""})
	has("Starting the new InOut")
	if strings.Contains(o.plain(), "6 s") {
		t.Error("the next step carries on the last one's seconds")
	}
	o.Update(openingDoneMsg{srv: o.srv})
	has("Getting your tabs")
	o.lists(quietTabs())
	if strings.Contains(o.plain(), "ctrl+c leaves") {
		t.Errorf("still there once the tabs are:\n%s", o.plain())
	}
}

// Every size of window, one too small for it included.
func TestTheLoadingScreenFitsTheWindow(t *testing.T) {
	for _, size := range [][2]int{{0, 0}, {1, 1}, {10, 3}, {40, 7}, {200, 50}} {
		o := newOpened(t)
		o.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		o.types("a", "enter")
		o.step(time.Minute)
		lines := strings.Split(o.plain(), "\n")
		if len(lines) > max(size[1], 1) {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%v: %q is too wide", size, l)
			}
		}
	}
}

// What's typed before the tab shows goes in it, but for enter.
func TestTypingWhileInOutStartsIsKept(t *testing.T) {
	o := newOpened(t)
	o.types("h", "x", "backspace", "i")
	o.Update(tea.PasteMsg{Content: " there"})
	o.step(time.Second)
	if want := "8 characters kept for the tab that opens"; !strings.Contains(o.plain(), want) {
		t.Errorf("it doesn't say %q:\n%s", want, o.plain())
	}
	o.types("enter")
	o.lists(noHarness())
	on := o.m.focused
	if got := typedTo(o.srv.take(), on); on == "" || got != "<hi there>" {
		t.Fatalf("%q got %q, want <hi there>", on, got)
	}
	if !strings.Contains(o.m.notice, "enter and other keys weren't passed on") {
		t.Errorf("the notice is %q", o.m.notice)
	}
	o.types("k")
	if got := typedTo(o.srv.take(), on); got != "k" {
		t.Errorf("then it got %q, want k", got)
	}
}

// A tab that isn't back yet gets it once it is.
func TestTypingWhileInOutStartsWaitsForTheTab(t *testing.T) {
	o := newOpened(t)
	o.types("h", "i")
	tabs := noHarness()
	for i := range tabs {
		tabs[i].Returning = true
	}
	o.lists(tabs)
	on := o.m.focused
	if got := typedTo(o.srv.take(), on); got != "" {
		t.Fatalf("sent %q before it was back", got)
	}
	if !strings.Contains(o.plain(), tabComingBack) {
		t.Errorf("nothing says it's coming back:\n%s", o.plain())
	}
	tabs = slices.Clone(tabs)
	tabs[tabIndex(tabs, on)].Returning = false
	o.Update(serverMsg{gen: o.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: listProjects}})
	if got := typedTo(o.srv.take(), on); got != "<hi>" {
		t.Errorf("it got %q, want <hi>", got)
	}
}

// What can't go in the tab is dropped, and the window says so.
func TestTypingWhileInOutStartsIsNeverLostSilently(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(o *opened)
		tabs []protocol.TabInfo
		says string
	}{
		"asking":        {func(o *opened) { o.types("y", "enter") }, waitingOn("a1"), "is asking you something"},
		"nothing open":  {func(o *opened) { o.types("y") }, nil, "no session is open"},
		"too much":      {func(o *opened) { o.Update(tea.PasteMsg{Content: strings.Repeat("x", heldMax+1)}) }, noHarness(), "too much to keep"},
		"only enter":    {func(o *opened) { o.types("enter") }, noHarness(), "Nothing you pressed"},
		"several lines": {func(o *opened) { o.Update(tea.PasteMsg{Content: "ls\nrm x\n"}) }, noHarness(), "Nothing you pressed"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOpened(t)
			c.do(o)
			o.lists(c.tabs)
			for _, m := range o.srv.take() {
				if m.Type == protocol.TypeKey || m.Type == protocol.TypePaste {
					t.Errorf("sent %+v", m)
				}
			}
			if !strings.Contains(o.m.notice, c.says) {
				t.Errorf("the notice is %q, want it to say %q", o.m.notice, c.says)
			}
		})
	}
}

// With the main harness open over the tab it's for the harness.
func TestTypingWhileInOutStartsGoesToTheHarness(t *testing.T) {
	o := newOpened(t)
	o.types("h", "i")
	o.Update(openingDoneMsg{srv: o.srv})
	o.Update(serverMsg{gen: o.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: quietTabs(), Projects: listProjects}})
	ask := o.srv.last(t, protocol.TypeHarness)
	o.Update(serverMsg{gen: o.m.gen, msg: protocol.Message{Type: protocol.TypeHarness, ID: ask.ID, Tab: "h"}})
	if got := typedTo(o.srv.take(), "h"); got != "<hi>" {
		t.Errorf("the harness got %q, want <hi>", got)
	}
}

func TestLeavingWhileInOutStarts(t *testing.T) {
	o := newOpened(t)
	if _, cmd := o.Update(key("ctrl+c")); !quits(cmd) {
		t.Fatal("ctrl+c doesn't leave")
	}
	if o.ctx.Err() == nil {
		t.Error("it's still trying to connect")
	}
	o.Update(openingDoneMsg{err: context.Canceled})
	if o.Err() != nil {
		t.Errorf("it gives %v", o.Err())
	}
	o = newOpened(t)
	why := errors.New("no server")
	if _, cmd := o.Update(openingDoneMsg{err: why}); !quits(cmd) || o.Err() != why {
		t.Errorf("with no server it gives %v", o.Err())
	}
}

// The bottom bar counts the tabs coming back once that has taken a while.
func TestTheBottomBarCountsTabsComingBack(t *testing.T) {
	h := listWindow(t, "a1")
	step := h.clock()
	n := len(h.m.allTabs)
	relisted(h, comingBack(fromList("b1")), comingBack(fromList("l1")))
	if got := h.m.backBar(); got != "" {
		t.Errorf("at once it says %q", got)
	}
	step(backSlow)
	want := strings.Join([]string{strconv.Itoa(n - 2), "of", strconv.Itoa(n), "tabs back"}, " ")
	if !strings.Contains(h.plain(), want) {
		t.Errorf("it doesn't say %q:\n%s", want, h.plain())
	}
	relisted(h)
	if got := h.m.backBar(); got != "" {
		t.Errorf("with all of them back it says %q", got)
	}
}

// Text the harness is to have, with the harness not back: closing its float
// says that it has gone.
func TestClosingTheHarnessBeforeItIsBackSaysWhatWasDropped(t *testing.T) {
	o := newOpened(t)
	o.types("h", "i")
	tabs := quietTabs()
	tabs[tabIndex(tabs, "h")].Returning = true
	o.lists(tabs)
	if !o.m.openHeld {
		t.Fatalf("nothing is held for the harness; the notice is %q", o.m.notice)
	}
	o.types("ctrl+space")
	if !strings.Contains(o.m.notice, "wasn't back yet") {
		t.Errorf("the notice is %q", o.m.notice)
	}
}

// The pointer moving over the loading screen reaches no window.
func TestThePointerOverTheLoadingScreen(t *testing.T) {
	o := newOpened(t)
	move := tea.MouseMotionMsg{X: 3, Y: 3}
	if got := Filter(o.Opening, move); got != move {
		t.Errorf("the filter gives %v", got)
	}
	o.Update(move)
	o.lists(quietTabs())
	Filter(o.Opening, move)
}

// lightServer is a server on a computer that's light.
type lightServer struct{ *fakeServer }

func (lightServer) Light() bool { return true }

// The window is made before the server says whether the computer is light, and
// has the theme for it all the same.
func TestTheWindowOpensInTheSideTheServerSays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeSettings(t, path, `{"theme":{"light":"solarized-light","dark":"nord"}}`)
	set, _ := settings.Load(path)
	o := NewOpening(Options{Settings: set, SettingsFile: path}, nil)
	if o.m.look.id != "nord" {
		t.Fatalf("made with %s", o.m.look.id)
	}
	o.Update(openingDoneMsg{srv: lightServer{newFake()}})
	if o.m.look.id != "solarized-light" {
		t.Errorf("opens in %s", o.m.look.id)
	}
}

// The log of slow moments has what the loading screen said it was waiting
// for, and nothing said once there's a server counts.
func TestASlowStartIsInTheLogWithItsSteps(t *testing.T) {
	dir := t.TempDir()
	l := perflog.New(perflog.Options{Dir: dir, Who: perflog.Window})
	t.Cleanup(perflog.Use(l))
	o := newOpened(t)
	o.Time(perflog.Open(time.Now().Add(-5 * time.Second)))
	write := func() { o.window.timing.wrote(1, o.window.timing.write()) }
	o.Init()
	o.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	o.Update(openingSaysMsg{what: "Waiting for the old server"})
	o.Update(openingSaysMsg{what: "Waiting for the old server", more: "It's saving"})
	o.step(time.Second)
	o.View()
	write()
	o.Update(openingDoneMsg{srv: o.srv})
	o.Update(openingSaysMsg{what: "Starting InOut"})
	o.Update(serverMsg{gen: o.m.gen, msg: protocol.Message{Type: protocol.TypeTabs, Tabs: quietTabs(), Projects: listProjects}})
	o.View()
	write()
	l.Flush()
	list, err := perflog.Load(dir, time.Time{}, time.Now().Add(time.Hour))
	list = slices.DeleteFunc(list, func(e perflog.Entry) bool { return e.What != "open" })
	if err != nil || len(list) != 1 {
		t.Fatalf("%v: %+v", err, list)
	}
	var steps []string
	for _, s := range list[0].Steps {
		steps = append(steps, s.Name)
	}
	if want := []string{perflog.StepProgram, "Starting InOut", "Waiting for the old server", "Getting your tabs"}; !slices.Equal(steps, want) || list[0].Unanswered {
		t.Errorf("%q, want %q", steps, want)
	}
}
