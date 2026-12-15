package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// recordPlugins are the decisions and notes plugins' commands the record
// uses.
var recordPlugins = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "decisions.overlay", Title: "Decisions", Plugin: "decisions"},
		{ID: "notes.record", Title: "Claude's record for this tab", Plugin: "notes"},
	},
}

// recordWindow is sessionWindow with the plugins running.
func recordWindow(t *testing.T, on string, tabs []protocol.TabInfo) *harness {
	t.Helper()
	h := sessionWindow(t, on, tabs)
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: recordPlugins})
	h.srv.take()
	return h
}

// recordText is the rows of the open float, as plain text.
func recordText(h *harness) string {
	h.t.Helper()
	f := h.m.OpenFloatNow()
	if f == nil {
		h.t.Fatal("no float is open")
	}
	r := h.m.slotRect(f)
	var out []string
	for _, l := range strings.Split(h.plain(), "\n")[r.Y : r.Y+r.H] {
		out = append(out, ansi.Cut(l, r.X, r.X+r.W))
	}
	return strings.Join(out, "\n")
}

// recordUp reports whether Claude's record is the open float.
func recordUp(h *harness) bool {
	_, ok := h.m.OpenFloatNow().(*recordFloat)
	return ok
}

// clickRecord clicks where text is drawn in the open float.
func clickRecord(h *harness, text string) tea.Cmd {
	h.t.Helper()
	r := h.m.slotRect(h.m.OpenFloatNow())
	for y, l := range strings.Split(recordText(h), "\n") {
		if at := strings.Index(l, text); at >= 0 {
			return h.update(tea.MouseClickMsg{X: r.X + ansi.StringWidth(l[:at]), Y: r.Y + y, Button: tea.MouseLeft})
		}
	}
	h.t.Fatalf("%q isn't in the record:\n%s", text, recordText(h))
	return nil
}

func TestRecordFloat(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("o")
	golden(t, h, "session-record-float")
	var got []string
	for _, l := range strings.Split(recordText(h), "\n") {
		got = append(got, strings.Join(strings.Fields(strings.Trim(l, "│╭╮╰╯─ ")), " "))
	}
	want := []string{
		"PURPOSE", "Building the answer box in the decisions pane, with vim keys.",
		"NOW", "wiring vim keys into the box",
		"PLAN · 3 of 5", "✓ 1 Box renders in the pane", "✓ 2 Enter sends, esc cancels", "✓ 3 Grows to 5 lines",
		"◌ 4 Vim keys (now)", "5 Tests and handover",
		"DECISIONS", "◆ 1 waiting · d to answer",
		"LINKS", "branch dr-textbox ⏎", "PR 412 open ⏎", "SD-1 ⏎",
		"STARTED 09:40 · last prompt 2m ago",
	}
	if !strings.HasPrefix(got[0], "5K1 Text box · record") || !strings.HasSuffix(got[0], "o / esc close") {
		t.Errorf("titled %q", got[0])
	}
	if !slices.Equal(got[1:1+len(want)], want) {
		t.Errorf("the record says\n%s\nwant\n%s", strings.Join(got[1:], "\n"), strings.Join(want, "\n"))
	}
}

// What the record leaves out has no heading of its own.
func TestRecordFloatMissingFacts(t *testing.T) {
	tabs := sessionTabs()
	tabs[3].Record = &protocol.SessionRecord{PlanDone: 1, PlanTotal: 4}
	tabs[3].Decorations, tabs[3].Branch, tabs[3].Created, tabs[3].PromptAt = nil, "", 0, 0
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	got := recordText(h)
	for _, s := range []string{"PLAN · 1 of 4", "None waiting"} {
		if !strings.Contains(got, s) {
			t.Errorf("%q isn't in it:\n%s", s, got)
		}
	}
	for _, s := range []string{"PURPOSE", "NOW", "LINKS", "STARTED", "last prompt"} {
		if strings.Contains(got, s) {
			t.Errorf("%q is in it with nothing to say:\n%s", s, got)
		}
	}
}

// The server sends the first twelve steps of a longer plan.
func TestRecordFloatLongPlan(t *testing.T) {
	tabs := sessionTabs()
	r := &protocol.SessionRecord{PlanDone: 2, PlanTotal: 15}
	for i := range 12 {
		r.Plan = append(r.Plan, protocol.PlanStep{Text: fmt.Sprint("step ", i+1)})
	}
	tabs[3].Record = r
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	if got := recordText(h); !strings.Contains(got, "12 step 12") || !strings.Contains(got, "and 3 more") {
		t.Errorf("a plan of 15 with 12 sent:\n%s", got)
	}
}

func TestRecordFloatLinks(t *testing.T) {
	opened := takeOpens(t)
	h := recordWindow(t, "k", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("o", "enter")
	if len(*opened) != 0 || !recordUp(h) {
		t.Fatalf("enter with no link picked opened %q", *opened)
	}
	h.press("tab", "tab")
	if got := recordText(h); !strings.Contains(got, "› PR 412 open") {
		t.Errorf("tab twice doesn't pick the PR:\n%s", got)
	}
	openLinks(h, h.press("enter"))
	openLinks(h, h.press("tab", "enter"))
	h.press("shift+tab")
	openLinks(h, clickRecord(h, "SD-1"))
	if want := []string{"https://example.test/pull/412", "https://example.test/browse/SD-1", "https://example.test/browse/SD-1"}; !slices.Equal(*opened, want) {
		t.Errorf("opened %q, want %q", *opened, want)
	}
	if !recordUp(h) {
		t.Error("opening a link closed the record")
	}
}

func TestRecordFloatCloses(t *testing.T) {
	for _, k := range []string{"o", "esc", "q"} {
		h := recordWindow(t, "k", sessionTabs())
		h.m.Focus(BlockSession)
		h.press("o")
		if !recordUp(h) {
			t.Fatal("o doesn't open the record")
		}
		h.press(k)
		if h.m.OpenFloatNow() != nil {
			t.Errorf("%s leaves the record up", k)
		}
		wantFocus(t, h, BlockSession, k)
	}
}

func TestRecordFloatScrolls(t *testing.T) {
	tabs := sessionTabs()
	for i := range 20 {
		tabs[3].Record.Links = append(tabs[3].Record.Links, protocol.SessionLink{URL: "https://a.test", Label: fmt.Sprint("link ", i+1)})
	}
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	top := recordText(h)
	if !strings.Contains(top, "PURPOSE") || strings.Contains(top, "link 20") {
		t.Fatalf("the record doesn't start at its top, longer than the float:\n%s", top)
	}
	h.press("G")
	if got := recordText(h); !strings.Contains(got, "STARTED") || strings.Contains(got, "PURPOSE") {
		t.Errorf("G doesn't go to the end:\n%s", got)
	}
	h.press("j", "j", "j")
	h.press("k")
	h.press("g", "g")
	if recordText(h) != top {
		t.Error("gg doesn't go back to the top")
	}
	h.press("j")
	if strings.Contains(recordText(h), "PURPOSE") {
		t.Error("j doesn't scroll")
	}
	h.press("up")
	if recordText(h) != top {
		t.Error("up doesn't scroll back")
	}
	f := h.m.OpenFloatNow().(*recordFloat)
	f.Wheel(h.m, 100)
	if got := recordText(h); !strings.Contains(got, "STARTED") {
		t.Errorf("the wheel doesn't stop at the end:\n%s", got)
	}
	f.Wheel(h.m, -100)
	if recordText(h) != top {
		t.Error("the wheel doesn't stop at the top")
	}
	// A picked link is scrolled to.
	h.press("shift+tab")
	if got := recordText(h); !strings.Contains(got, "› link 20") {
		t.Errorf("the picked link isn't on screen:\n%s", got)
	}
}

func TestRecordFallbackDossier(t *testing.T) {
	h := recordWindow(t, "a", sessionTabs())
	h.m.Focus(BlockSession)
	h.press("o")
	if recordUp(h) {
		t.Error("a session with no record opened an empty one")
	}
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != "notes.record" {
		t.Errorf("o ran %q, want notes.record", c.Name)
	}
}

func TestRecordFloatTabGone(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	tabs := slices.Delete(sessionTabs(), 3, 4)
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: tabs, Projects: sessionProjects, Project: "p"})
	if got := recordText(h); !strings.Contains(got, "This session has closed") {
		t.Errorf("after its session closed the record says:\n%s", got)
	}
	h.press("tab", "enter", "d", "j", "esc")
	if h.m.OpenFloatNow() != nil {
		t.Error("esc leaves it up")
	}
}

// d opens the decisions overlay. With 1F's RunCommandOver it opens over
// the record, which comes back when it closes; until that's merged the
// record closes and the overlay opens as ctrl+shift+d does.
func TestRecordDecisions(t *testing.T) {
	for name, open := range map[string]func(h *harness){
		"d":       func(h *harness) { h.press("d") },
		"a click": func(h *harness) { clickRecord(h, "1 waiting") },
	} {
		h := recordWindow(t, "k", sessionTabs())
		h.m.OpenRecord("k")
		open(h)
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.overlay" {
			t.Errorf("%s ran %q", name, c.Name)
		}
		if _, ok := any(h.m).(commandOver); !ok && recordUp(h) {
			t.Errorf("%s leaves the record over the overlay", name)
		}
	}
}

func TestSessionBadgeClick(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	clickSession(h, "1 decision")
	if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.overlay" {
		t.Errorf("a click on ◆ 1 decision ran %q", c.Name)
	}
}

func TestCtrlShiftORecord(t *testing.T) {
	for _, from := range []BlockID{BlockTerminal, BlockList, BlockProjects} {
		h := recordWindow(t, "k", sessionTabs())
		h.m.Focus(from)
		h.press("ctrl+shift+o")
		if !recordUp(h) {
			t.Fatalf("ctrl+shift+o from block %d doesn't open the record", from)
		}
		h.press("ctrl+shift+o")
		if h.m.OpenFloatNow() != nil {
			t.Errorf("ctrl+shift+o again leaves it up")
		}
		wantFocus(t, h, from, "closing the record")
	}
}

func TestRecordFloatFits(t *testing.T) {
	tabs := sessionTabs()
	tabs[3].Title = strings.Repeat("日本語", 40)
	tabs[3].Record.Summary = strings.Repeat("語", 150)
	tabs[3].Record.Links[0].Label = strings.Repeat("long ", 60)
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	f := h.m.OpenFloatNow()
	for _, w := range []int{100, 40, 12, 2} {
		for i, l := range strings.Split(f.View(h.m, w, 30), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("row %d is %d wide in a float %d wide: %q", i, got, w, ansi.Strip(l))
			}
		}
	}
}

// Until a plugin's space is a float, the terminal has to have focus for
// the space to get the keys.
func TestPluginSpaceGetsKeys(t *testing.T) {
	for name, c := range map[string]struct {
		on   string
		open func(h *harness)
	}{
		"the badge":        {"k", func(h *harness) { clickSession(h, "1 decision") }},
		"d in the record":  {"k", func(h *harness) { h.press("o", "d") }},
		"o with no record": {"a", func(h *harness) { h.press("o") }},
	} {
		h := recordWindow(t, c.on, sessionTabs())
		if _, ok := any(h.m).(commandOver); ok {
			t.Skip("spaces are floats, which take the keys themselves")
		}
		h.m.Focus(BlockSession)
		c.open(h)
		wantFocus(t, h, BlockTerminal, name)
	}
}

func TestRecordGoneNoDecisions(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	h.server(sessionMsg(slices.Delete(sessionTabs(), 3, 4)))
	h.srv.take()
	h.press("d")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand {
			t.Errorf("d in a closed session's record ran %q for another", m.Name)
		}
	}
}

func TestCtrlShiftONothingOpen(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("")
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand {
			t.Errorf("with nothing open ctrl+shift+o ran %q", m.Name)
		}
	}
}
