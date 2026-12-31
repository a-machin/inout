package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

func askPlugin() *protocol.PluginsInfo {
	return &protocol.PluginsInfo{Commands: []protocol.PluginCommand{
		{ID: "notes.ask", Title: "Ask a question", Typed: "✳ Ask Claude", Plugin: "notes", PluginName: "Notes", Builtin: true}}}
}

var certs = protocol.FoundSession{Closed: "c1", Session: "s1", Name: "Certs for the docs site", ProjectID: "p1", Claude: true,
	Line: "…so the CloudFront certificate has to be in us-east-1, which is why…"}

// withFinds is a window on a server that finds old sessions, in 2026.
func withFinds(t *testing.T) *harness {
	t.Helper()
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.srv.finds = true
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs, Projects: []protocol.ProjectInfo{{ID: "p1", Name: "Kitchen Timer"}}})
	h.srv.take()
	h.press("ctrl+alt+p")
	return h
}

// finds answers the window's last find with found.
func (h *harness) finds(found ...protocol.FoundSession) protocol.Message {
	h.t.Helper()
	ask := h.srv.last(h.t, protocol.TypeFind)
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: found})
	return ask
}

func TestPaletteFindsAnOldSession(t *testing.T) {
	h := withFinds(t)
	if ask := h.srv.last(t, protocol.TypeFind); !ask.Open {
		t.Fatalf("opening it has the server read what's new: %+v", ask)
	}
	typeText(h, "cloudfront certificate")
	c := certs
	c.At = h.m.now().Add(-14 * 24 * time.Hour).UnixMilli()
	if ask := h.finds(c); ask.Text != "cloudfront certificate" || ask.Kind != "" {
		t.Fatalf("asked %+v", ask)
	}
	rows := rowsOf(h)
	at := indexOfRow(rows, "Certs for the docs site · Kitchen Timer")
	if at < 1 || !strings.Contains(rows[at-1], "HISTORY") || !strings.Contains(rows[at], "closed · "+h.m.noteWhen(c.At)) ||
		!strings.Contains(rows[at+1], "Claude: …so the CloudFront certificate has to be") {
		t.Fatalf("the session, its project, its date and the line:\n%s", h.plain())
	}
	h.press("enter")
	if ask := h.srv.last(t, protocol.TypeReopen); ask.Session != "s1" || ask.Tab != "c1" || h.m.paletteUp() {
		t.Fatalf("enter resumes it: %+v", ask)
	}
}

func TestPaletteGoesToAFoundOpenSession(t *testing.T) {
	h := withFinds(t)
	typeText(h, "certificate")
	h.finds(protocol.FoundSession{Tab: "c", Session: "s3", Name: "logs", Line: "the certificate"})
	h.press("enter")
	h.srv.none(t, protocol.TypeReopen)
	if h.m.focused != "c" {
		t.Fatalf("on %q", h.m.focused)
	}
}

func TestPaletteHistoryKeepsTheHighlight(t *testing.T) {
	h := withFinds(t)
	typeText(h, "l")
	h.press("down")
	res := h.m.paletteResults()
	was := res[h.m.palette.sel]
	h.finds(certs)
	if now := h.m.paletteResults()[h.m.palette.sel]; now.label != was.label || now.kind != was.kind {
		t.Fatalf("was on %q, now on %q", was.label, now.label)
	}
}

func TestPaletteHistoryIgnoresAnOldAnswer(t *testing.T) {
	h := withFinds(t)
	typeText(h, "cert")
	old := h.srv.last(t, protocol.TypeFind)
	typeText(h, "x")
	h.server(protocol.Message{Type: protocol.TypeFind, ID: old.ID, Found: []protocol.FoundSession{certs}})
	if indexOfRow(rowsOf(h), "HISTORY") >= 0 {
		t.Fatalf("an answer to an older query shows:\n%s", h.plain())
	}
	// Moving in the query asks nothing.
	h.srv.take()
	h.press("left")
	h.srv.none(t, protocol.TypeFind)
}

func TestPaletteFilters(t *testing.T) {
	h := withFinds(t)
	h.press("alt+s")
	if ask := h.finds(certs); ask.Kind != "closed" || ask.Text != "" {
		t.Fatalf("asked %+v", ask)
	}
	rows := rowsOf(h)
	if indexOfRow(rows, "Certs for the docs site") < 0 || indexOfRow(rows, "logs") >= 0 || indexOfRow(rows, "New shell") >= 0 || !strings.Contains(rows[1], "closed only") {
		t.Fatalf("closed sessions only:\n%s", h.plain())
	}
	h.press("alt+t")
	h.srv.none(t, protocol.TypeFind) // SESSIONS has them all
	rows = rowsOf(h)
	if indexOfRow(rows, "Certs for the docs site") >= 0 || indexOfRow(rows, "logs") < 0 || indexOfRow(rows, "New shell") >= 0 || !strings.Contains(rows[1], "open only") {
		t.Fatalf("open tabs only:\n%s", h.plain())
	}
	typeText(h, "certs")
	if ask := h.srv.last(t, protocol.TypeFind); ask.Kind != "open" {
		t.Fatalf("asked %+v", ask)
	}
	for range len("certs") {
		h.press("backspace")
	}
	h.press("alt+t")
	if rows = rowsOf(h); indexOfRow(rows, "New shell") < 0 || strings.Contains(rows[1], "only") {
		t.Fatalf("again shows everything:\n%s", h.plain())
	}
	if h.m.palette.input.Value() != "" {
		t.Fatalf("typed %q", h.m.palette.input.Value())
	}
}

// Both of a found row's lines are on screen when it's highlighted, and a click
// on either goes to it.
func TestPaletteFoundRowsTakeTwoLines(t *testing.T) {
	h := withFinds(t)
	h.press("alt+s")
	var many []protocol.FoundSession
	for range 30 {
		many = append(many, certs)
	}
	many[29].Name, many[29].Line = "The last one", "its line"
	h.finds(many...)
	h.press("esc", "G")
	rows := rowsOf(h)
	at := indexOfRow(rows, "The last one")
	if at < 0 || !strings.Contains(rows[at+1], "its line") {
		t.Fatalf("the last row shows whole:\n%s", h.plain())
	}
	x, y, _, _ := h.m.paletteRect()
	h.m.paletteClick(x+5, y+at+1)
	if h.m.paletteUp() || h.srv.last(t, protocol.TypeReopen).Session != "s1" {
		t.Fatal("a click on its line opens it")
	}
}

func TestPaletteWithAnOlderServer(t *testing.T) {
	h := start(t, testSettings(t), 120, 60, threeTabs)
	h.press("ctrl+alt+p", "x")
	h.srv.none(t, protocol.TypeFind)
}

func TestPastingInThePaletteSearches(t *testing.T) {
	h := withFinds(t)
	h.srv.take()
	h.update(tea.PasteMsg{Content: "cloudfront certificate"})
	if ask := h.finds(certs); ask.Text != "cloudfront certificate" {
		t.Fatalf("asked %+v", ask)
	}
	if indexOfRow(rowsOf(h), "Certs for the docs site") < 0 {
		t.Fatalf("no row:\n%s", h.plain())
	}
}

// The server answers the same ask again once it has read more: what's
// highlighted by then stays, unless it's only "Ask Claude".
func TestPaletteSecondAnswerKeepsTheHighlight(t *testing.T) {
	h := withFinds(t)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: askPlugin()})
	typeText(h, "certificate")
	ask := h.finds()
	on := func() palItem { return h.m.paletteResults()[h.m.palette.sel] }
	if on().kind != palTyped {
		t.Fatalf("with nothing found it's on %+v", on())
	}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: []protocol.FoundSession{certs}})
	if on().session != "s1" {
		t.Fatalf("the first row found is picked over Ask Claude: %+v", on())
	}
	newer := protocol.FoundSession{Closed: "c2", Session: "s2", Name: "Newer", Line: "certificate"}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: []protocol.FoundSession{newer, certs}})
	if on().session != "s1" {
		t.Fatalf("a second answer moved it to %+v", on())
	}
}

// Rows for what was typed before stay on screen until the answer comes, but
// enter doesn't take one.
func TestPaletteEnterSkipsRowsOfAnOlderQuery(t *testing.T) {
	h := withFinds(t)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: askPlugin()})
	typeText(h, "certificate")
	h.finds(certs)
	typeText(h, "s")
	if indexOfRow(rowsOf(h), "Certs for the docs site") < 0 {
		t.Fatalf("the rows went before the answer:\n%s", h.plain())
	}
	h.press("enter")
	h.srv.none(t, protocol.TypeReopen)

	h = withFinds(t)
	h.press("alt+s")
	h.finds(certs)
	typeText(h, "x")
	h.press("enter")
	h.srv.none(t, protocol.TypeReopen)
	if !h.m.paletteUp() {
		t.Fatal("enter closed it with nothing taken")
	}
}

// Asked for a pull request, enter goes to the session that has it, though
// another has the number in its name.
func TestPaletteGoesToThePullRequestsSession(t *testing.T) {
	h := withFinds(t)
	tabs := slices.Clone(threeTabs)
	tabs[0].Name = "Kiln 51"
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs})
	typeText(h, "#51")
	h.finds(protocol.FoundSession{Tab: "c", Session: "s1", Name: "logs", Pull: "example/shelf #51 is one of its links"})
	rows := rowsOf(h)
	if at := indexOfRow(rows, "example/shelf #51 is one of its links"); at < 1 || !strings.Contains(rows[at-1], "logs") {
		t.Errorf("it doesn't say why:\n%s", strings.Join(rows, "\n"))
	}
	h.press("enter")
	if h.m.focused != "c" {
		t.Errorf("enter went to %q", h.m.focused)
	}
}

// While conversations are read for a link the palette says so, takes what's
// found, and closing it stops the reading.
func TestPaletteSaysItsLookingForAPullRequest(t *testing.T) {
	h := withFinds(t)
	typeText(h, "https://github.com/example/shelf/pull/51")
	ask := h.srv.last(t, protocol.TypeFind)
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Looking: true})
	if !strings.Contains(h.plain(), "looking through") {
		t.Errorf("it doesn't say it's looking:\n%s", h.plain())
	}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: []protocol.FoundSession{{Tab: "c", Session: "s1", Name: "logs", Pull: "opened example/shelf #51"}}})
	if strings.Contains(h.plain(), "looking through") {
		t.Errorf("it still says it's looking:\n%s", h.plain())
	}
	if res := h.m.paletteResults(); h.m.palette.sel < 0 || res[h.m.palette.sel].tabID != "c" {
		t.Errorf("the highlight isn't on it: %d of %+v", h.m.palette.sel, res)
	}
	h.srv.take()
	h.press("esc", "esc")
	h.srv.none(t, protocol.TypeFind)

	for name, stop := range map[string]func(){
		"closing it":         func() { h.m.CloseFloat() },
		"clearing the query": func() { h.press("ctrl+u") },
	} {
		for _, looking := range []bool{true, false} { // the server may not have said so yet
			h.press("ctrl+alt+p")
			typeText(h, "https://github.com/example/shelf/pull/52")
			ask = h.srv.last(t, protocol.TypeFind)
			if looking {
				h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Looking: true})
			}
			h.srv.take()
			stop()
			if got := h.srv.last(t, protocol.TypeFind); got.Text != "" || got.Open {
				t.Errorf("%s asked %+v", name, got)
			}
			h.m.CloseFloat()
		}
	}
}

// A pull request's link that no session has is said to have been looked for,
// once it has been.
func TestPaletteSaysNoSessionHasAPullRequest(t *testing.T) {
	const none = "Found no session with this pull request"
	h := withFinds(t)
	typeText(h, "https://github.com/example/shelf/pull/51")
	if strings.Contains(h.plain(), none) {
		t.Error("it says so before the server answers")
	}
	ask := h.srv.last(t, protocol.TypeFind)
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Looking: true})
	if strings.Contains(h.plain(), none) {
		t.Error("it says so while it looks")
	}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID}) // a server that doesn't look, or couldn't
	if strings.Contains(h.plain(), none) {
		t.Error("it says so when none were read")
	}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Looked: true})
	if !strings.Contains(h.plain(), none) {
		t.Errorf("it doesn't say so:\n%s", h.plain())
	}
	h.server(protocol.Message{Type: protocol.TypeFind, ID: ask.ID, Found: []protocol.FoundSession{{Tab: "c", Session: "s1", Name: "logs", Pull: "opened example/shelf #51"}}})
	if strings.Contains(h.plain(), none) {
		t.Error("it says so beside the session that has it")
	}
	h.press("ctrl+u")
	typeText(h, "kiln")
	h.finds()
	if strings.Contains(h.plain(), none) {
		t.Error("it says so of a word")
	}
}
