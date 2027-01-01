package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// said gives the window the steps the plugin says.
func said(h *harness, d *protocol.Decides) {
	h.server(protocol.Message{Type: protocol.TypeDecides, Decides: d})
}

func eggSteps() *protocol.Decides {
	return &protocol.Decides{Projects: map[string]int{"p1": 2}, Tabs: map[string]int{"b": 4}, Default: 1, Kept: map[string]string{}}
}

// slidersOn opens the sliders for tab as its key in the Session block does.
func slidersOn(t *testing.T, w, rows int, tab string) *harness {
	t.Helper()
	h := cardHarness(t, w, rows, stuckTabs())
	said(h, eggSteps())
	h.m.goTo(tab)
	h.m.openDecides(tab)
	if h.m.OpenFloatNow() == nil || h.m.OpenFloatNow().Name() != "decides" {
		t.Fatal("the sliders didn't open")
	}
	h.srv.take()
	return h
}

// The sessions list says how much the project decides and how the user hears, in
// the words that fit, and each of its two buttons opens what it names.
func TestTheProjectsListSaysBoth(t *testing.T) {
	h := ledWindow(t, 160, eggSteps())
	words := func(w int) string { return h.m.decidesRows("p1", w)[0].Left }
	for w, want := range map[int]string{60: "Decides: the easy ones · Tells you: card", 34: "Decides: easy · Tells you: card"} {
		if got := words(w); got != want {
			t.Errorf("in %d: %q, want %q", w, got, want)
		}
	}
	h.m.set.TokenUse = "low"
	if got := words(80); !strings.Contains(got, settlesNothing) {
		t.Errorf("on low token use: %q", got)
	}
	h.m.decides = nil
	if got := words(60); got != "When stuck, tells you: card" {
		t.Errorf("with no plugin: %q", got)
	}
	if rows := h.m.decidesRows("gone", 60); rows != nil {
		t.Errorf("for no project: %v", rows)
	}
}

// Both buttons are in the sessions list, and a click on each opens what it names.
func TestTheRowOpensTheSliders(t *testing.T) {
	h := ledWindow(t, 160, eggSteps())
	h.m.project, h.m.shell.scope = "p1", ScopeProject
	h.update(nil)
	x, y := h.pointAt("Decides:")
	h.clicked(x, y)
	if f, ok := h.m.OpenFloatNow().(*decidesFloat); !ok || !f.ofProject || f.project != "p1" {
		t.Fatalf("a click opened %v:\n%s", f, h.plain())
	}
	h.press("esc")
	x, y = h.pointAt("Project settings")
	h.clicked(x, y)
	if p := h.m.settingsPage; !h.m.placeShowing() || p.here != "p1" {
		t.Errorf("a click on the other didn't open the project's settings:\n%s", h.plain())
	}
}

func TestTheSlidersSayWhatEachStopMeans(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		h := slidersOn(t, size[0], size[1], "b")
		for _, want := range []string{"Just Glaze list", "What it decides without you · its own", "Everything it can", "It still asks before", "a push", "When it's stuck on you", "Card that stays"} {
			if !strings.Contains(h.plain(), want) {
				t.Errorf("at %v there's no %q in\n%s", size, want, h.plain())
			}
		}
	}
}

func TestTheSlidersMoveAtOnce(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	h.press("right", "right") // quicker than the plugin answers
	sent := h.srv.take()
	if len(sent) != 2 || sent[0].Type != protocol.TypeDecides || sent[0].Tab != "a" || sent[0].Index != 3 || sent[1].Index != 4 {
		t.Fatalf("two presses sent %+v", sent)
	}
	h.press("right")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("past the end it sent %+v", sent)
	}
	h.press("down", "right")
	if m := h.srv.last(t, protocol.TypeWhenStuck); m.Tab != "a" || m.Text != settings.StuckBox {
		t.Errorf("the second slider sent %+v", m)
	}
	h.press("tab", "left")
	if m := h.srv.last(t, protocol.TypeProjectSet); m.Project != "p1" || m.Name != "whenStuck" || m.Text != settings.StuckNotification {
		t.Errorf("for the project it sent %+v", m)
	}
	h.press("up", "left")
	if m := h.srv.last(t, protocol.TypeDecides); m.Project != "p1" || m.Tab != "" || m.Index != 1 {
		t.Errorf("the project's first slider sent %+v", m)
	}
}

// A refused change isn't stepped on from.
func TestARefusedChangeIsForgotten(t *testing.T) {
	h := cardHarness(t, 80, 24, stuckTabs())
	step := h.clock()
	said(h, eggSteps())
	h.m.openDecides("a")
	h.press("right")
	step(5 * time.Second)
	h.srv.take()
	h.press("right")
	if m := h.srv.last(t, protocol.TypeDecides); m.Index != 3 {
		t.Errorf("it went to %d", m.Index)
	}
}

func TestASessionGoesBackToItsProjects(t *testing.T) {
	h := slidersOn(t, 80, 24, "b")
	h.press("u")
	if m := h.srv.last(t, protocol.TypeDecides); m.Tab != "b" || m.Index != 0 {
		t.Errorf("u sent %+v", m)
	}
	if !strings.Contains(h.plain(), "u use the project's for what it decides") || !strings.Contains(h.plain(), "tab the whole project") {
		t.Errorf("at 80 columns it doesn't say how:\n%s", h.plain())
	}
	h = slidersOn(t, 80, 24, "a")
	h.press("u")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("with none of its own u sent %+v", sent)
	}
}

// Where a session's step was kept, it says from what.
func TestAKeptStepSaysWhy(t *testing.T) {
	h := slidersOn(t, 100, 30, "b")
	for kept, want := range map[string]string{"moved": "kept from before it was moved", "started": "held by the tab that started it", "unknown": "InOut can't tell who put it here"} {
		d := eggSteps()
		d.Kept["b"] = kept
		said(h, d)
		if !strings.Contains(h.plain(), want) || !strings.Contains(h.plain(), "u use the project's") {
			t.Errorf("%s: there's no %q, or no way back, in\n%s", kept, want, h.plain())
		}
	}
}

// Answers that come between presses don't lose one, and an arrow doesn't step from
// a value that u has asked to leave.
func TestPressesWhileAnswersCome(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	at := func(n int) {
		d := eggSteps()
		d.Tabs["a"] = n
		said(h, d)
	}
	at(1)
	h.press("right", "right")
	at(2)
	h.srv.take()
	h.press("right")
	if m := h.srv.last(t, protocol.TypeDecides); m.Index != 4 {
		t.Errorf("the third press went to %d, want 4", m.Index)
	}
	at(3)
	at(4)
	h.press("u")
	h.srv.take()
	h.press("left")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("before u was answered an arrow sent %+v", sent)
	}
	said(h, eggSteps()) // the project's, 2
	h.press("right")
	if m := h.srv.last(t, protocol.TypeDecides); m.Index != 3 {
		t.Errorf("from the project's it went to %d, want 3", m.Index)
	}
}

// Sliders left open follow their session, and say when it has closed.
func TestTheSlidersFollowTheirSession(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	tabs := stuckTabs()
	tabs[0].ProjectID = "p2"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	h.srv.take()
	h.press("down", "tab", "right")
	if m := h.srv.last(t, protocol.TypeProjectSet); m.Project != "p2" {
		t.Errorf("moved, and it changed %q", m.Project)
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs[1:], Projects: stuckProjects()})
	h.srv.take()
	h.press("right", "u", "tab")
	if sent := h.srv.take(); len(sent) != 0 || !strings.Contains(h.plain(), "This session has closed") {
		t.Errorf("closed, and it sent %+v:\n%s", sent, h.plain())
	}
	h.press("esc")
	if f := h.m.OpenFloatNow(); f != nil {
		t.Errorf("esc left %s open", f.Name())
	}
}

// Without the plugin the first slider says so and does nothing, and the second
// works.
func TestTheSlidersWithoutThePlugin(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	said(h, nil)
	if !strings.Contains(h.plain(), "needs the Decisions plugin") {
		t.Errorf("it doesn't say so:\n%s", h.plain())
	}
	h.press("right")
	if sent := h.srv.take(); len(sent) != 0 {
		t.Errorf("the first sent %+v", sent)
	}
	h.press("down", "right")
	h.srv.last(t, protocol.TypeWhenStuck)
}

func TestTheSlidersWithTheMouse(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	r := h.m.slotRect(h.m.OpenFloatNow())
	rows := strings.Split(h.plain(), "\n")
	for y := r.Y; y < r.Y+r.H; y++ {
		if i := strings.Index(rows[y], "Popup box"); i >= 0 {
			for _, at := range []int{y, y - 1} { // its name, and the stop over it
				h.clicked(ansi.StringWidth(rows[y][:i]), at)
				if m := h.srv.last(t, protocol.TypeWhenStuck); m.Text != settings.StuckBox {
					t.Errorf("a click on row %d sent %+v", at, m)
				}
			}
			return
		}
	}
	t.Fatalf("no second slider in\n%s", h.plain())
}

// At 80x24 there's no room for a card beside them, so it waits until they close.
func TestTheCardIsNotOverTheSliders(t *testing.T) {
	h := slidersOn(t, 80, 24, "c")
	if r := cardRect(h); r.W != 0 {
		t.Errorf("the card is at %+v over\n%s", r, h.plain())
	}
	h.press("esc")
	if cardText(h) == "" {
		t.Error("closed, and there's no card")
	}
}

// Moving a slider leaves the screen where it is.
func TestTheSlidersStayPut(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	was := h.m.slotRect(h.m.OpenFloatNow())
	for n := 1; n <= 4; n++ {
		d := eggSteps()
		d.Projects["p1"] = n
		said(h, d)
		if r := h.m.slotRect(h.m.OpenFloatNow()); r != was {
			t.Errorf("at step %d it's at %+v, was %+v", n, r, was)
		}
		for _, name := range []string{"Nothing", "The easy ones", "All but what's hard to undo", "Everything it can"} {
			if !strings.Contains(h.plain(), name) {
				t.Errorf("at step %d there's no %q in\n%s", n, name, h.plain())
			}
		}
	}
}

// Whose way it is: the session's, then its project's, then the setting.
func TestWhoseWayOfTelling(t *testing.T) {
	tabs := stuckTabs()
	h := cardHarness(t, 80, 24, tabs)
	is := func(want string) {
		t.Helper()
		tab, _ := h.m.toastTab("a")
		if got := h.m.tellsWith(&tab); got != want {
			t.Errorf("it's %q, want %q", got, want)
		}
	}
	is(settings.StuckCard)
	projectSays(t, h, "p1", own("whenStuck", settings.StuckNotification))
	is(settings.StuckNotification)
	if strings.Contains(cardText(h), "Kiln") {
		t.Error("it has a card all the same")
	}
	tabs[0].WhenStuck = settings.StuckBox
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: stuckProjects()})
	is(settings.StuckBox)
}

// The project's settings say what its sessions decide now, also when that has
// just changed, among what's its own: the main settings have no such thing.
func TestTheProjectsSettingsFollowTheSlider(t *testing.T) {
	h := projectPage(t)
	row := func() settingRow {
		for _, r := range h.m.settingsPage.rows {
			if r.key == decidesRowKey {
				return r
			}
		}
		t.Fatal("there's no row")
		return settingRow{}
	}
	id := row().project
	for n, want := range map[int]string{2: "the easy ones ›", 4: "everything it can ›"} {
		said(h, &protocol.Decides{Projects: map[string]int{id: n}, Default: 2})
		if r := row(); r.empty != want || r.heading != headOwn {
			t.Errorf("on %d it's %q, under %q", n, r.empty, r.heading)
		} else if !r.changed || r.back {
			t.Errorf("its own is marked %v, and u puts it back %v", r.changed, r.back)
		}
	}
	if said(h, &protocol.Decides{Default: 2}); row().changed {
		t.Error("the default is marked as its own")
	}
}

// u straight after the first change takes that back, though the session has
// nothing of its own yet.
func TestUStraightAfterAChange(t *testing.T) {
	h := slidersOn(t, 80, 24, "a")
	h.press("right")
	h.srv.take()
	h.press("u")
	if m := h.srv.last(t, protocol.TypeDecides); m.Index != 0 {
		t.Errorf("u sent %d, want 0", m.Index)
	}
}
