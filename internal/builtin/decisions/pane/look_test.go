package pane

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var lookTheme = Theme{"background": "#101118", "border": "#2a2d3c", "selected": "#363a52", "highlight": "#2c2250", "text": "#d7d9e6", "accent": "#a98bff", "muted": "#8b90a8", "done": "#9ece6a"}

// cellOf is where text is drawn.
func cellOf(t *testing.T, m tea.Model, text string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(view(m), "\n") {
		if before, _, ok := strings.Cut(l, text); ok {
			return DisplayWidth(before), y
		}
	}
	t.Fatalf("no %q in:\n%s", text, view(m))
	return 0, 0
}

func clickOn(t *testing.T, m tea.Model, text string) tea.Model {
	t.Helper()
	x, y := cellOf(t, m, text)
	return stripStep(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// A fill InOut doesn't tell is its own for the background it's on, and the one
// it tells once it does.
func TestFillsAreInOuts(t *testing.T) {
	for background, want := range map[string]string{"#101118": "#282b3b", "#f7f8fc": "#dcdfeb"} {
		if got := (Theme{"background": background}).fill(fillButton); got != (Theme{"x": want}).colour("x") {
			t.Errorf("on %s: %v", background, got)
		}
	}
	told := themeOf(map[string]string{"INOUT_COLOUR_BACKGROUND": "#101118", "INOUT_COLOUR_HOVER_ROW": "#111111", "INOUT_COLOUR_HOVER": "#222222", "INOUT_COLOUR_BUTTON": "#333333", "INOUT_COLOUR_KEY_CAP": "#444444"})
	for _, f := range []string{fillHoverRow, fillHover, fillButton, fillCap} {
		if told[f] == "" || told.fill(f) != told.colour(f) {
			t.Errorf("%s isn't the one told: %v", f, told)
		}
	}
}

func TestBandKeepsTheRowAndFillsIt(t *testing.T) {
	l := band(Line{Key: "k", Name: "n", Segs: []Seg{{Text: "one"}}}, 10)
	if l.Key != "k" || l.Name != "n" || DisplayWidth(l.Text()) != 10 {
		t.Errorf("%+v", l)
	}
	for _, s := range l.Segs {
		if !s.Style.Selected {
			t.Errorf("%q isn't filled", s.Text)
		}
	}
}

// Short of room, caps and buttons take no more than the words did.
func TestCapsGiveWayToTheWords(t *testing.T) {
	hs := []Hint{letter("j", "down"), letter("k", "up")}
	if got := keyLine(hs, 40).Text(); got != " j  down   k  up" {
		t.Errorf("roomy %q", got)
	}
	if got := keyLine(hs, 13).Text(); got != "j down · k up" {
		t.Errorf("tight %q", got)
	}
	bs := []button{{"Send 1", "⏎", "enter"}, {"Talk", "t", "t"}}
	if got := buttonRow(bs, nil, 40).Text(); got != " Send 1  ⏎    Talk  t " {
		t.Errorf("roomy %q", got)
	}
	if got := buttonRow(bs, nil, 18).Text(); got != "Send 1 ⏎  Talk t" {
		t.Errorf("tight %q", got)
	}
	for w := range 40 {
		if got := DisplayWidth(buttonRow(bs, nil, w).Text()); got > w {
			t.Errorf("%d wide in %d", got, w)
		}
	}
}

func TestStripButtonsAreTheirKeys(t *testing.T) {
	s := snapshot()
	s.Decisions = s.Decisions[:1]
	s.Decisions[0].Session, s.Decisions[0].Folder = s.Session, t.TempDir()
	m, a := stripModel(t, s)
	m = resize(m, 120, 30)
	typing := clickOn(t, m, "Talk it through")
	if _, ok := typing.(Model).activeField(); !ok {
		t.Error("Talk didn't open its box")
	}
	// The keys are typed while a box is open, so the row has no buttons.
	x, y := cellOf(t, typing, "Talk it through")
	if k := pressAt(typing.(Model).screenLines(), x, y); k != "" {
		t.Errorf("Talk is still %q over an open box", k)
	}
	clickOn(t, m, "Send ")
	if _, ok := lastOf(a, "strip-answer"); !ok {
		t.Errorf("Send didn't send: %+v", a.got)
	}
}

// One click must not push: on a decision that leaves the machine there is no
// Send until the user has picked.
func TestNoSendBeforeAPickOnARiskyDecision(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = resize(m, 120, 20)
	if strings.Contains(view(m), "Send 1") {
		t.Fatalf("offered:\n%s", view(m))
	}
	if m = press(t, m, "1"); !strings.Contains(view(m), "Send 1") {
		t.Errorf("not offered once picked:\n%s", view(m))
	}
}

func TestTabButtonsAreTheirKeys(t *testing.T) {
	r := waitingOn(t, 137, 40, twoSnap())
	x, y := cellOf(t, r.m, "next view")
	r.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if r.tab().view != viewBoard {
		t.Errorf("g next view went to %d", r.tab().view)
	}
	r.send(tea.MouseMotionMsg{X: 1, Y: 0})
	if r.tab().view != viewBoard || view(r.m) == "" {
		t.Error("moving the mouse did something")
	}
}

// Space is added only when all of it fits.
func TestSpaceOnlyWhenItFits(t *testing.T) {
	d := designStrip(t).Decisions[0]
	ls := questionLines(d, openPanel(d), 100)
	if got := len(spaced(ls, len(ls), questionGaps...)); got != len(ls) {
		t.Errorf("%d rows in a room of %d", got, len(ls))
	}
	if got := len(spaced(ls, len(ls)+5, questionGaps...)); got != len(ls)+2 {
		t.Errorf("%d rows, want %d", got, len(ls)+2)
	}
	list := []Line{{Name: "a"}, {Key: "1"}, {Name: "b"}, {Key: "2"}}
	if got := len(groupsApart(list, 4)); got != 4 {
		t.Errorf("%d rows in 4", got)
	}
	if got := groupsApart(list, 5); len(got) != 5 || got[3].Name != "b" {
		t.Errorf("%+v", got)
	}
}

// The way back stays named on the tab row for as long as its words fit.
func TestTheWayBackOutlastsItsCap(t *testing.T) {
	d := designStrip(t).Decisions
	g := OverlayGroup{Tab: Tab{ID: "t2"}, Session: "s", Decisions: d}
	m := NewOverlay(Config{})
	const tabs = "◆ d16 Push to main waits │ ◇ d17 Half-typed answer"
	for extra, want := range map[int]string{24: "  esc  back to the list", 22: "  esc back to the list", 21: "answer"} {
		m.width = DisplayWidth(tabs) + extra
		if got := m.answerLayout(d[1], g, openPanel(d[1]), 30).tabLine.Text(); !strings.HasSuffix(got, want) {
			t.Errorf("%d spare: %q", extra, got)
		}
	}
}

// Keys that don't fit on one row go on to the next, none cut.
func TestKeyRowsKeepEveryKey(t *testing.T) {
	hs := []Hint{letter("x", "not needed"), letter("tab", "more"), letter("m", "details"), letter("p", "pane")}
	for w := 13; w < 70; w++ {
		all := ""
		for _, l := range keyRows(hs, w) {
			if DisplayWidth(l.Text()) > w {
				t.Errorf("%d: %q is too wide", w, l.Text())
			}
			all += l.Text() + "\n"
		}
		for _, h := range hs {
			if !strings.Contains(all, h.Label) {
				t.Errorf("%d: no %s in %q", w, h.Label, all)
			}
		}
	}
	if n := len(keyRows(nil, 20)); n != 0 {
		t.Errorf("%d rows for no keys", n)
	}
}

// However short the strip, the box the user is typing in shows what's typed.
func TestTheOpenBoxShowsInAShortStrip(t *testing.T) {
	for _, k := range []string{"3", "x"} {
		for h := 5; h < 16; h++ {
			m, _ := stripModel(t, designStrip(t))
			m = press(t, press(t, press(t, resize(m, 80, h), "l"), k), "H", "E", "Y")
			if !strings.Contains(view(m), "HEY") {
				t.Errorf("%s at %d rows:\n%s", k, h, view(m))
			}
		}
	}
}

// A click never types a button's letter in an open box.
func TestAClickNeverTypesInAnOpenBox(t *testing.T) {
	m, _ := stripModel(t, designStrip(t))
	m = press(t, press(t, resize(m, 180, 30), "l"), "3", "H", "I")
	nm := m.(Model)
	for y := range 30 {
		for x := 0; x < 180; x += 2 {
			// A tab may take the user to another decision. The draft must be whole.
			to := stripStep(nm, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}).(Model)
			if name, ok := to.activeField(); ok && to.openField(name).text() != "HI" {
				t.Fatalf("a click at %d, %d made it %q", x, y, to.openField(name).text())
			}
		}
	}
}

func TestInTheFloatAClickOnTalkLeavesAnOpenBox(t *testing.T) {
	r := waitingOn(t, 137, 40, panelSnap())
	r.press("enter", "1", "c")
	r.typed("why")
	r.click(r.find("back to the list"))
	if p := r.tab().waiting.panel; p == nil || p.Box != "condition" || p.Draft != "why" {
		t.Fatalf("a click on the way back: %+v", p)
	}
	r.click(r.find("Talk it through"))
	if p := r.tab().waiting.panel; p.Box != "ask" || p.Draft != "" {
		t.Errorf("talk: %+v", p)
	}
	r.press("esc", "c")
	if p := r.tab().waiting.panel; p.Draft != "why" {
		t.Errorf("the draft went: %+v", p)
	}
}

// The second click of a double click on Send isn't the next decision's Send.
func TestADoubleClickSendsOnce(t *testing.T) {
	s := snapshot()
	s.Decisions = s.Decisions[:1]
	s.Decisions[0].Session, s.Decisions[0].Folder = s.Session, t.TempDir()
	m, a := stripModel(t, s)
	m = resize(m, 120, 30)
	x, y := cellOf(t, m, "Send ")
	click := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
	before := len(a.got)
	m = stripStep(m, click)
	sent := len(a.got)
	if sent == before {
		t.Fatal("nothing sent")
	}
	stripStep(m, click)
	if len(a.got) != sent {
		t.Errorf("sent again: %+v", a.got[sent:])
	}
}

func TestShortOfRoomTheButtonsKeepTheirKeys(t *testing.T) {
	d := Decision{ID: "d1", Kind: "go-ahead", State: "open", Options: []Option{{ID: 1, Label: "Yes"}, {ID: 2, Label: "No"}}}
	for w := 34; w < 80; w++ {
		l := buttonRow(questionButtons(d, panelView{Picked: 1}), nil, w)
		got := map[string]bool{}
		for _, s := range l.Segs {
			if s.Style.Fill == fillCap {
				got[strings.TrimSpace(s.Text)] = true
			}
		}
		if !got["⏎"] || !got["c"] || !got["t"] {
			t.Errorf("%d: %q", w, l.Text())
		}
	}
}
