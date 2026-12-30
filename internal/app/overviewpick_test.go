package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

var closedRecently = []protocol.FoundSession{
	{Closed: "c1", Session: "k1", Name: "Certs for the docs site", ProjectID: "p"},
	{Closed: "c2", Session: "k2", Name: "Price list"},
}

var someAsks = []protocol.ListRow{
	{ID: "open/a1", Text: "How do I undo a merge?", Detail: "Use git reset", New: true},
	{ID: "earlier/k9", Text: "Which port does the demo use?", Style: "muted", When: time.Date(2025, 11, 9, 10, 0, 0, 0, time.UTC).UnixMilli()},
}

// pickWindow is the overview over n sessions, with what there is to pick up.
func pickWindow(t *testing.T, w, h, n int) *harness {
	t.Helper()
	hs := col1Window(t, overviewProjects, overviewTabs(n), "s0")
	hs.srv.finds = true
	hs.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Lists: []protocol.PluginList{{ID: asksList, Title: "Quick questions"}}}})
	hs.server(protocol.Message{Type: protocol.TypeListRows, List: asksList, ListRows: someAsks})
	hs.update(windowSize(w, h))
	hs.srv.take()
	hs.press("ctrl+b", "w")
	if ask := hs.finds(closedRecently...); ask.Kind != "recent" || ask.Text != "" {
		t.Fatalf("asked %+v", ask)
	}
	return hs
}

func TestOverviewListsWhatToPickUp(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	for _, want := range []string{"Closed tabs", "Certs for the docs site · Plugins", "Price list · Top level", "Quick questions", "How do I undo a merge?", "Which port", "9 Nov", "lists below"} {
		if !strings.Contains(h.plain(), want) {
			t.Errorf("no %q:\n%s", want, h.plain())
		}
	}
	if n := strings.Count(h.plain(), "session 5"); n == 0 {
		t.Errorf("the cards went:\n%s", h.plain())
	}
	// Every row stays inside the window, at each size.
	for _, s := range [][2]int{{160, 50}, {120, 40}, {80, 24}, {57, 30}} {
		h = pickWindow(t, s[0], s[1], 6)
		lines := strings.Split(h.plain(), "\n")
		if len(lines) != s[1] || !strings.Contains(h.plain(), "Closed tabs") {
			t.Errorf("%v: %d rows:\n%s", s, len(lines), h.plain())
		}
	}
	// With no room for a card as well, the cards have the page.
	h = pickWindow(t, 100, 17, 6)
	if strings.Contains(h.plain(), "Closed tabs") || !strings.Contains(h.plain(), "session 0") || strings.Contains(h.plain(), "lists below") {
		t.Errorf("too small:\n%s", h.plain())
	}
}

func TestOverviewResumesAClosedSession(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	h.press("tab", "down")
	h.srv.take()
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeReopen); m.Tab != "c2" || m.Session != "k2" {
		t.Fatalf("reopened %+v", m)
	}
	if h.m.shell.float != nil {
		t.Error("the page stayed up")
	}
}

func TestOverviewOpensAnAsk(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	h.press("tab", "tab", "down")
	h.srv.take()
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeListChosen); m.List != asksList || m.Row != "earlier/k9" || m.ListKey != "enter" || m.Tab != "s0" {
		t.Fatalf("chose %+v", m)
	}
	if h.m.shell.float != nil {
		t.Error("the page stayed up")
	}
}

func TestOverviewPickKeys(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	p := overview(h)
	on := func(list, row int) {
		t.Helper()
		if l, r := p.picked(h.m); l != list || r != row {
			t.Fatalf("on list %d row %d, want %d, %d", l, r, list, row)
		}
	}
	on(pickNone, 0)
	h.press("tab", "right", "down", "down", "down")
	on(pickAsks, 1)
	h.press("left")
	on(pickClosed, 1)
	h.press("up", "up")
	on(pickNone, 0) // back on the cards
	h.press("shift+tab")
	on(pickAsks, 1) // where it was
	h.press("tab")
	on(pickNone, 0)
	h.press("tab", "pgdown")
	on(pickNone, 0)
	// Nothing in either list: tab stays on the cards.
	h.server(protocol.Message{Type: protocol.TypeListRows, List: asksList})
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	h.finds()
	h.press("tab")
	on(pickNone, 0)
	if !strings.Contains(h.plain(), "Nothing closed yet") || !strings.Contains(h.plain(), "None yet. ") {
		t.Errorf("empty:\n%s", h.plain())
	}
}

// Another tab closing, or a new answer, puts rows above the one highlighted.
func TestOverviewPickStaysOnItsRow(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	h.press("tab", "down")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	h.finds(append([]protocol.FoundSession{{Closed: "c0", Session: "k0", Name: "Just closed"}}, closedRecently...)...)
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeReopen); m.Tab != "c2" {
		t.Fatalf("reopened %+v", m)
	}
}

// One pushed past the rows there's room for stays, as the last, while it's
// the one highlighted.
func TestOverviewPickIsntPushedOff(t *testing.T) {
	h := pickWindow(t, 80, 24, 6) // room for three
	h.press("tab", "down")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	h.finds(append([]protocol.FoundSession{{Session: "k5", Name: "Five"}, {Session: "k6", Name: "Six"}, {Session: "k7", Name: "Seven"}}, closedRecently...)...)
	if !strings.Contains(h.plain(), "Price list") {
		t.Fatalf("it went:\n%s", h.plain())
	}
	h.press("enter")
	if m := h.srv.last(t, protocol.TypeReopen); m.Session != "k2" {
		t.Fatalf("reopened %+v", m)
	}
}

// An answer that comes while something is over the page isn't lost, and the
// palette's search isn't replaced by the page's.
func TestOverviewPickUnderAnotherFloat(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	h.press("space")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	h.finds(protocol.FoundSession{Session: "k0", Name: "Just closed"})
	h.press("esc")
	if !strings.Contains(h.plain(), "Just closed") {
		t.Fatalf("lost under a peek:\n%s", h.plain())
	}
	h.press("ctrl+alt+p")
	h.srv.take()
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	h.srv.none(t, protocol.TypeFind)
	h.press("esc", "esc") // the first leaves insert mode
	if ask := h.srv.last(t, protocol.TypeFind); ask.Kind != "recent" {
		t.Fatalf("asked %+v", ask)
	}
}

// A server too old to say what closed: the page doesn't claim nothing has.
func TestOverviewPickOlderServer(t *testing.T) {
	h := col1Window(t, overviewProjects, overviewTabs(3), "s0")
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{Lists: []protocol.PluginList{{ID: asksList, Title: "Quick questions"}}}})
	h.press("ctrl+b", "w")
	if s := h.plain(); strings.Contains(s, "Closed tabs") || strings.Contains(s, "Nothing closed") || !strings.Contains(s, "None yet. ") {
		t.Errorf("it says:\n%s", s)
	}
}

func TestOverviewPickClicks(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	click := func(text string) {
		x, y := cellOf(t, h, text)
		h.update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		h.update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	h.srv.take()
	click("Closed tabs")
	h.srv.none(t, protocol.TypeReopen)
	click("Price list")
	if m := h.srv.last(t, protocol.TypeReopen); m.Tab != "c2" {
		t.Fatalf("reopened %+v", m)
	}
	h = pickWindow(t, 160, 50, 6)
	h.srv.take()
	click("How do I undo")
	if m := h.srv.last(t, protocol.TypeListChosen); m.Row != "open/a1" {
		t.Fatalf("chose %+v", m)
	}
}

// The section keeps its height whatever is in it, so no card moves when the
// server answers, and only as many rows as fit are listed.
func TestOverviewPickKeepsItsHeight(t *testing.T) {
	h := pickWindow(t, 160, 50, 12)
	p := overview(h)
	per := p.perPage(h.m)
	h.server(protocol.Message{Type: protocol.TypeClosedTabs})
	var many []protocol.FoundSession
	for i := range 8 {
		many = append(many, protocol.FoundSession{Closed: "m" + strconv.Itoa(i), Session: "n" + strconv.Itoa(i), Name: "old " + strconv.Itoa(i)})
	}
	h.finds(many...)
	if got := p.perPage(h.m); got != per {
		t.Errorf("%d cards a page, was %d", got, per)
	}
	if n := strings.Count(h.plain(), "· Top level"); strings.Count(h.plain(), "old ") > pickMost || n == 0 {
		t.Errorf("rows:\n%s", h.plain())
	}
}

// In the lists the bar offers only what works there: a closed session or an
// Ask has no screen to peek at, and the filters are the cards'.
func TestOverviewPickHints(t *testing.T) {
	h := pickWindow(t, 160, 50, 6)
	says := func() string {
		var out []string
		for _, hint := range overview(h).Hints(h.m) {
			out = append(out, hint.Key+" "+hint.Label)
		}
		return strings.Join(out, " · ")
	}
	if got := says(); got != "⏎ open · space peek · f/F next, previous filter · ⇥ lists below · hjkl move · esc close" {
		t.Errorf("on the cards: %s", got)
	}
	h.press("tab")
	if got := says(); got != "⏎ resume · ⇥ quick questions · esc close" {
		t.Errorf("on a closed session: %s", got)
	}
	h.press("tab")
	if got := says(); got != "⏎ open · ⇥ sessions · esc close" {
		t.Errorf("on an Ask: %s", got)
	}
}
