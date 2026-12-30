package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

// finishTabs is five sessions of two projects, each with something to say.
func finishTabs() []protocol.TabInfo {
	at := col1Now.Unix()
	tab := func(id, name, project, state string, order int) protocol.TabInfo {
		return protocol.TabInfo{ID: id, Name: name, Kind: "claude", Running: true, ProjectID: project, Order: order, State: state, Since: at - 60}
	}
	tabs := []protocol.TabInfo{tab("o", "open one", "p", "done", 0), tab("import", "Import recipes", "p", "done", 1), tab("offline", "Offline mode", "p", "done", 2),
		tab("login", "Login page", "q", "working", 3), tab("photo", "Photo upload", "q", "needs_you", 4), tab("notes", "Release notes", "q", "working", 5)}
	tabs[1].AgentNotes, tabs[1].AgentNotesAt = []string{"The import works, the photos are next"}, at-100
	tabs[2].AgentNotes, tabs[2].AgentNotesAt = []string{"From this morning"}, at-9000
	tabs[2].Record = &protocol.SessionRecord{Now: "Half way through the sync test", UpdatedAt: at - 50}
	return tabs
}

// finishing is how those sessions are getting on: one of each kind of row.
func finishing() *protocol.Finish {
	at := col1Now.Unix()
	row := func(tab, name, does string, ago int64) protocol.FinishRow {
		return protocol.FinishRow{Tab: tab, Name: name, Project: "p", Asked: at - ago, Until: at - ago + 900, Told: at - ago, Does: does}
	}
	rows := []protocol.FinishRow{row("import", "Import recipes", protocol.FinishStopped, 720), row("offline", "Offline mode", protocol.FinishStopped, 720),
		row("login", "Login page", protocol.FinishWorking, 240), row("photo", "Photo upload", protocol.FinishNeedsYou, 540),
		row("notes", "Release notes", protocol.FinishWorking, 1320), row("gone", "Bread oven", protocol.FinishClosed, 720)}
	rows[0].Stopped, rows[0].Git = at-60, protocol.GitClean
	rows[1].Stopped, rows[1].Git, rows[1].Files = at-60, protocol.GitDirty, 3
	rows[5].Stopped, rows[5].Git, rows[5].Mid = at-60, protocol.GitDirty, "merge"
	return &protocol.Finish{Rows: rows}
}

// finishWindow is a window with the page open on finishing.
func finishWindow(t *testing.T) *harness {
	t.Helper()
	h := col1Window(t, overviewProjects, finishTabs(), "o")
	h.server(protocol.Message{Type: protocol.TypeFinishUp, Finish: finishing()})
	h.m.do(keys.FinishUp)
	if _, up := h.m.shell.float.(*finishPage); !up {
		t.Fatalf("the page isn't up:\n%s", h.plain())
	}
	return h
}

// finishOffer is what the palette calls the action, "" when it isn't there.
func finishOffer(h *harness) string {
	h.press("ctrl+alt+p")
	typeText(h, "finish up")
	defer h.press("esc", "esc") // out of the query, then the palette
	for _, it := range h.m.paletteResults() {
		if it.action == keys.FinishUp {
			return it.label
		}
	}
	return ""
}

func TestFinishUpInThePalette(t *testing.T) {
	h := col1Window(t, overviewProjects, finishTabs(), "o")
	if got := finishOffer(h); got != "Have all sessions finish up and stop · 3" {
		t.Errorf("with three at work: %q", got)
	}
	h.server(protocol.Message{Type: protocol.TypeFinishUp, Finish: finishing()})
	if got := finishOffer(h); got != "Have all sessions finish up and stop · 3 of 6 stopped" {
		t.Errorf("once they're asked: %q", got)
	}
	idle := col1Window(t, overviewProjects, finishTabs()[:3], "o")
	if got := finishOffer(idle); got != "" {
		t.Errorf("with nothing at work: %q", got)
	}
}

// It asks first, and nobody is asked on a no.
func TestFinishUpAsksFirst(t *testing.T) {
	h := col1Window(t, overviewProjects, finishTabs(), "o")
	h.m.do(keys.FinishUp)
	if out := h.plain(); !strings.Contains(out, "Ask 3 working sessions to finish up and stop?") {
		t.Fatalf("it doesn't ask:\n%s", out)
	}
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeFinishUp)
	h.m.do(keys.FinishUp)
	h.arm()
	h.press("y")
	h.srv.last(t, protocol.TypeFinishUp)
	if out := h.plain(); !strings.Contains(out, "Asking them…") {
		t.Errorf("the page isn't up while they're asked:\n%s", out)
	}
}

func TestFinishUpPage(t *testing.T) {
	h := finishWindow(t)
	out := h.plain()
	for _, want := range []string{
		"3 of 6 stopped. 2 have work that isn't committed.",
		"all committed", "The import works, the photos are next",
		"3 files not committed", "Half way through the sync test",
		"finishing its step · 4m", "waiting for you · 9m", "not finished in time · 22m",
		"Bread oven", "closed · in the middle of a merge", "let them carry on",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the page has no %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "From this morning") {
		t.Error("a note from before it was asked shows as where it got to")
	}
	golden(t, h, "finish-up")
}

func TestFinishUpKeys(t *testing.T) {
	h := finishWindow(t)
	h.srv.last(t, protocol.TypeFinishLook) // git is looked at again
	h.press("down", "enter")
	if h.m.focused != "offline" || h.m.shell.float != nil {
		t.Errorf("enter on the second went to %q", h.m.focused)
	}

	h = finishWindow(t)
	now := col1Now
	h.m.now = func() time.Time { return now }
	h.srv.take()
	h.press("c")
	h.srv.none(t, protocol.TypeFinishUndo)
	if out := h.plain(); !strings.Contains(out, "Start 2 stopped sessions again?") || strings.Contains(out, "budget") {
		t.Errorf("it doesn't ask first:\n%s", out)
	}
	now = now.Add(offerArm)
	h.press("n")
	h.srv.none(t, protocol.TypeFinishUndo)
	projects := slices.Clone(overviewProjects)
	projects[0].BudgetStops = true
	h.tabs(projects, finishTabs(), "o")
	h.press("c")
	if out := strings.Join(strings.Fields(h.plain()), " "); !strings.Contains(out, "budget") {
		t.Errorf("it doesn't say a budget is lifted:\n%s", h.plain())
	}
	now = now.Add(offerArm)
	h.press("y")
	h.srv.last(t, protocol.TypeFinishUndo)
	if h.m.shell.float != nil {
		t.Error("the page stays up once they carry on")
	}

	// One that's started working since can be asked too.
	h = finishWindow(t)
	h.srv.take()
	h.press("a")
	h.srv.none(t, protocol.TypeFinishUp)
	tabs := finishTabs()
	tabs[0].State = "working"
	h.tabs(overviewProjects, tabs, "o")
	if out := h.plain(); !strings.Contains(out, "1 more is working.") || !strings.Contains(out, "ask 1 more") {
		t.Errorf("it doesn't say one more is working:\n%s", out)
	}
	h.press("a")
	h.srv.last(t, protocol.TypeFinishUp)
	h.press("esc")
	if h.m.shell.float != nil {
		t.Error("esc leaves it up")
	}
}

// Every row fits a narrow pane, its state cut before its name goes.
func TestFinishUpNarrow(t *testing.T) {
	h := finishWindow(t)
	for _, inner := range []int{16, 30, 40, 80} {
		for _, r := range finishing().Rows {
			for _, l := range h.m.finishLines(r, inner, 2, true) {
				if w := ansi.StringWidth(l); w != inner {
					t.Errorf("%s in %d cells is %d wide", r.Tab, inner, w)
				}
			}
		}
	}
}

func TestFinishSays(t *testing.T) {
	now := time.Unix(10_000, 0)
	base := protocol.FinishRow{Asked: 9_940, Until: 10_840, Told: 9_940, Does: protocol.FinishWorking}
	with := func(change func(*protocol.FinishRow)) protocol.FinishRow {
		r := base
		change(&r)
		return r
	}
	for want, r := range map[string]protocol.FinishRow{
		"◌ finishing its step · 1m":             base,
		"◌ still to be told · 1m":               with(func(r *protocol.FinishRow) { r.Told = 0 }),
		"◌ not told in time · 1m":               with(func(r *protocol.FinishRow) { r.Told, r.Until = 0, 9_999 }),
		"◌ not finished in time · 1m":           with(func(r *protocol.FinishRow) { r.Until = 9_999 }),
		"◌ working again":                       with(func(r *protocol.FinishRow) { r.Stopped = 9_990 }),
		"◌ work running in the background · 1m": with(func(r *protocol.FinishRow) { r.Does = protocol.FinishBackground }),
		"◌ asking git":                          with(func(r *protocol.FinishRow) { r.Does = protocol.FinishStopped }),
		"✗ git didn't answer":                   with(func(r *protocol.FinishRow) { r.Does, r.Git = protocol.FinishStopped, protocol.GitUnknown }),
		"✓ stopped · not in git":                with(func(r *protocol.FinishRow) { r.Does, r.Git = protocol.FinishStopped, protocol.GitNone }),
		"✗ 1 file not committed":                with(func(r *protocol.FinishRow) { r.Does, r.Git, r.Files = protocol.FinishStopped, protocol.GitDirty, 1 }),
		"✗ stopped on an error · all committed": with(func(r *protocol.FinishRow) { r.Does, r.Git = protocol.FinishError, protocol.GitClean }),
		"✓ paused · all committed":              with(func(r *protocol.FinishRow) { r.Does, r.Git = protocol.FinishPaused, protocol.GitClean }),
	} {
		mark, text := finishSays(r, now)
		if got := mark + " " + text; got != want {
			t.Errorf("%+v says %q, want %q", r, got, want)
		}
	}
}

// One that has ended its turn with a question has already stopped.
func TestASessionThatAskedInChatIsntAtWork(t *testing.T) {
	tabs := finishTabs()
	h := col1Window(t, overviewProjects, tabs, "o")
	before := h.m.toFinish()
	for i := range tabs {
		tabs[i].InChat = tabs[i].State == "needs_you"
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: overviewProjects})
	if got := h.m.toFinish(); got != before-1 {
		t.Errorf("%d to finish, want %d", got, before-1)
	}
	// In a turn it started by itself it's at work, whatever it still asks.
	for i := range tabs {
		tabs[i].InTurn = tabs[i].InChat
	}
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: overviewProjects})
	if got := h.m.toFinish(); got != before {
		t.Errorf("%d to finish with it in a turn, want %d", got, before)
	}
}

// Another agent at work is asked too, and the page names those that couldn't be.
func TestFinishUpAndOtherAgents(t *testing.T) {
	tabs := finishTabs()
	tabs[3].Kind, tabs[3].OtherAgent = "agent", "Codex"
	h := col1Window(t, overviewProjects, tabs, "o")
	if got := finishOffer(h); got != "Have all sessions finish up and stop · 3" {
		t.Errorf("with a Codex at work: %q", got)
	}
	f := finishing()
	f.Rows[0].Cant, f.Rows[0].Told = "something was typed there and not sent", 0
	f.Missed = []protocol.FinishMissed{{Tab: "x", Name: "Bread oven", Why: "Codex hasn't said what it's doing"}}
	h.server(protocol.Message{Type: protocol.TypeFinishUp, Finish: f})
	h.m.do(keys.FinishUp)
	wantText(t, h, "couldn't be asked · all committed", "something was typed there and not sent", "Couldn't ask Bread oven: Codex hasn't said what it's doing")
}
