package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// recordPlugins are the decisions and notes plugins' commands the record
// uses.
var recordPlugins = &protocol.PluginsInfo{
	Commands: []protocol.PluginCommand{
		{ID: "decisions.overlay", Title: "Decisions", Plugin: "decisions"},
		{ID: "notes.ask", Title: "Ask a question", Plugin: "notes"},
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
		"DECISIONS", "◆ 1 waiting",
		"LINKS", "branch dr-textbox", "PR 412 open", "AB-1",
		"STARTED 09:40 · last prompt 2m ago",
	}
	if !strings.HasPrefix(got[0], "5K1 Text box · record") || strings.Contains(got[0], "close") {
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
	openLinks(h, clickRecord(h, "AB-1"))
	if want := []string{"https://example.test/pull/412", "https://example.test/browse/AB-1", "https://example.test/browse/AB-1"}; !slices.Equal(*opened, want) {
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
		tabs[3].Record.Links = append(tabs[3].Record.Links, protocol.SessionLink{URL: fmt.Sprint("https://a.test/", i+1), Label: fmt.Sprint("link ", i+1)})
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

// d opens the decisions overlay over the record, which comes back when it
// closes.
func TestRecordDecisions(t *testing.T) {
	for name, open := range map[string]func(h *harness){
		"d":        func(h *harness) { h.press("d") },
		"a click":  func(h *harness) { clickRecord(h, "1 waiting") },
		"its hint": func(h *harness) { clickHint(t, h, "d decision") },
	} {
		h := recordWindow(t, "k", sessionTabs())
		h.m.OpenRecord("k")
		open(h)
		if c := h.srv.last(t, protocol.TypeCommand); c.Name != "decisions.overlay" {
			t.Errorf("%s ran %q", name, c.Name)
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

// What opens a plugin's space runs its command, over the record when it was
// asked for from there.
func TestPluginSpaceOpens(t *testing.T) {
	for name, c := range map[string]struct {
		on, command string
		record      bool
		open        func(h *harness)
	}{
		"the badge":       {"k", "decisions.overlay", false, func(h *harness) { clickSession(h, "1 decision") }},
		"d in the record": {"k", "decisions.overlay", true, func(h *harness) { h.press("o", "d") }},
	} {
		h := recordWindow(t, c.on, sessionTabs())
		h.m.Focus(BlockSession)
		c.open(h)
		if m := h.srv.last(t, protocol.TypeCommand); m.Name != c.command {
			t.Errorf("%s ran %q, want %q", name, m.Name, c.command)
		}
		if recordUp(h) != c.record {
			t.Errorf("%s: the record is up %v, want %v", name, !c.record, c.record)
		}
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

// recordBody is the rows of the open float without its border, each on a
// line, and recordWords the same with every run of spaces made one and the
// line breaks gone.
func recordBody(h *harness) []string {
	h.t.Helper()
	var out []string
	for _, l := range strings.Split(recordText(h), "\n") {
		out = append(out, strings.TrimRight(strings.Trim(l, "│╭╮╰╯─ "), " "))
	}
	return out
}

func recordWords(h *harness) string {
	h.t.Helper()
	return strings.Join(strings.Fields(strings.Join(recordBody(h), " ")), " ")
}

// inOrder fails unless each of want is in got, after the one before.
func inOrder(t *testing.T, got string, want ...string) {
	t.Helper()
	rest := got
	for _, w := range want {
		i := strings.Index(rest, w)
		if i < 0 {
			t.Errorf("%q isn't in the record, or isn't after the one before it:\n%s", w, got)
			return
		}
		rest = rest[i+len(w):]
	}
}

// autoTab is tab k as a session whose agent keeps no record and InOut has
// summarised: the plan comes with the detail's answer.
func autoTab() []protocol.TabInfo {
	tabs := sessionTabs()
	tabs[3].Record = nil
	tabs[3].Auto = &protocol.SessionRecord{Summary: "InOut's view of the box work.", Now: "reading the tests",
		PlanDone: 1, PlanTotal: 3, UpdatedAt: ago(time.Minute)}
	return tabs
}

var autoDetail = &protocol.RecordDetail{
	Plan: []protocol.PlanStep{
		{Text: "Read the code", Status: "done", Note: "found the box"},
		{Text: "Change it", Status: "active", Note: "half way"},
		{Text: "Ship it", Status: "blocked", Note: "waiting on a key"},
	},
	Links:   []protocol.SessionLink{{Label: "Ticket 7", URL: "https://example.test/browse/T-7", State: "open"}},
	Decided: []string{"keep the old keys"},
	Details: []string{"the box is 5 rows"},
}

// answerRecord gives the window the answer to its last ask of the record.
func answerRecord(h *harness, tab string, d *protocol.RecordDetail) {
	h.t.Helper()
	ask := h.srv.last(h.t, protocol.TypeRecord)
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: ask.ID, Tab: tab, Detail: d})
}

func TestRecordShowsNotes(t *testing.T) {
	long := strings.Repeat("a long note word ", 9) + "end"
	tabs := sessionTabs()
	tabs[3].AgentNotes = []string{long, "second note"}
	tabs[3].AgentNotesAt = time.Date(2026, 12, 15, 10, 2, 0, 0, time.UTC).Unix()
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	inOrder(t, strings.Join(recordBody(h), "\n"), "NOW", "CLAUDE'S NOTES · 10:02", "PLAN")
	if got := recordWords(h); !strings.Contains(got, "- "+long) || !strings.Contains(got, "- second note") {
		t.Errorf("the notes aren't in full:\n%s", got)
	}

	h = recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	if got := recordWords(h); strings.Contains(got, "NOTES") {
		t.Errorf("a heading for no notes:\n%s", got)
	}
}

func TestOpenRecordAlways(t *testing.T) {
	notes := sessionTabs()
	notes[2].AgentNotes = []string{"mind the cache"}
	auto := sessionTabs()
	auto[2].Auto = &protocol.SessionRecord{Summary: "built-in", UpdatedAt: ago(time.Minute)}
	for name, c := range map[string]struct {
		tabs []protocol.TabInfo
		on   string
		want string
	}{
		"a record":      {sessionTabs(), "k", "PURPOSE"},
		"notes only":    {notes, "a", "mind the cache"},
		"built-in only": {auto, "a", "built-in"},
		"nothing":       {sessionTabs(), "a", "Nothing written yet. It comes after its next turn."},
	} {
		for how, open := range map[string]func(h *harness){
			"o":                func(h *harness) { h.m.Focus(BlockSession); h.press("o") },
			"ctrl+shift+o":     func(h *harness) { h.press("ctrl+shift+o") },
			"from the list":    func(h *harness) { h.m.OpenRecord(c.on) },
			"over another tab": func(h *harness) { h.m.setFocus("z"); h.m.OpenRecord(c.on) },
		} {
			h := recordWindow(t, c.on, c.tabs)
			open(h)
			if !recordUp(h) {
				t.Errorf("%s by %s: no record opened", name, how)
				continue
			}
			if got := recordWords(h); !strings.Contains(got, c.want) {
				t.Errorf("%s by %s says\n%s\nwant %q", name, how, got, c.want)
			}
			for _, m := range h.srv.take() {
				if m.Type == protocol.TypeCommand {
					t.Errorf("%s by %s ran %q", name, how, m.Name)
				}
			}
		}
	}
	// A shell opens nothing.
	h := recordWindow(t, "z", sessionTabs())
	h.m.OpenRecord("z")
	h.press("ctrl+shift+o")
	if h.m.OpenFloatNow() != nil {
		t.Error("a shell opened a record")
	}
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeCommand || m.Type == protocol.TypeRecord {
			t.Errorf("a shell sent %q", m.Type)
		}
	}
}

func TestRecordFillsFromAuto(t *testing.T) {
	opened := takeOpens(t)
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	answerRecord(h, "k", autoDetail)
	body := strings.Join(recordBody(h), "\n")
	inOrder(t, body, "PURPOSE", "InOut's view of the box work.", "NOW", "reading the tests", "PLAN · 1 of 3",
		"✓ 1 Read the code · found the box", "◌ 2 Change it (now) · half way", "! 3 Ship it · waiting on a key",
		"DECISIONS", "LINKS", "branch dr-textbox", "Ticket 7 open", "DECIDED", "- keep the old keys", "DETAILS", "- the box is 5 rows", "STARTED")

	// What the agent's record has comes first, and a link is shown once.
	tabs := autoTab()
	tabs[3].Record = &protocol.SessionRecord{Summary: "The agent's own words.",
		Links: []protocol.SessionLink{{Label: "Same ticket", URL: "https://example.test/browse/T-7"}, {Label: "PR 1", URL: "https://example.test/pull/1"}}}
	h = recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	answerRecord(h, "k", &protocol.RecordDetail{Links: []protocol.SessionLink{
		{Label: "Ticket 7", URL: "https://example.test/browse/T-7"}, {Label: "Doc", URL: "https://example.test/doc"}}})
	got := recordWords(h)
	if !strings.Contains(got, "The agent's own words.") || strings.Contains(got, "InOut's view") {
		t.Errorf("the agent's summary doesn't win:\n%s", got)
	}
	if strings.Count(got, "T-7") != 0 || strings.Contains(got, "Ticket 7") {
		t.Errorf("a link by its URL is shown twice:\n%s", got)
	}
	inOrder(t, got, "Same ticket", "PR 1", "Doc")

	// tab then Enter opens a link that came from the detail.
	h.press("tab", "tab", "tab", "tab")
	openLinks(h, h.press("enter"))
	if want := []string{"https://example.test/doc"}; !slices.Equal(*opened, want) {
		t.Errorf("opened %q, want %q", *opened, want)
	}

	// An Ask has its question, then its answer.
	tabs = autoTab()
	tabs[3].Auto.Summary = "Because it is cheaper."
	h = recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	answerRecord(h, "k", &protocol.RecordDetail{Question: "Why is it cheaper?"})
	body = strings.Join(recordBody(h), "\n")
	inOrder(t, body, "QUESTION", "Why is it cheaper?", "ANSWER", "Because it is cheaper.", "NOW")
	if strings.Contains(body, "PURPOSE") {
		t.Errorf("an Ask has a purpose:\n%s", body)
	}
}

// A blocked step is purple only where purple already means waiting.
func TestRecordBlockedColour(t *testing.T) {
	colour := func(tabs []protocol.TabInfo) string {
		h := recordWindow(t, "k", tabs)
		h.m.OpenRecord("k")
		answerRecord(h, "k", autoDetail)
		f := h.m.OpenFloatNow().(*recordFloat)
		for _, r := range f.rows(h.m, 80) {
			for _, s := range r.line {
				if s.text == "! " {
					return fmt.Sprint(s.style.GetForeground())
				}
			}
		}
		t.Fatal("no blocked step")
		return ""
	}
	th := theme.Default()
	quiet := autoTab()
	quiet[3].Decorations = nil
	if got, want := colour(quiet), fmt.Sprint(lipgloss.NewStyle().Foreground(th.Running).GetForeground()); got != want {
		t.Errorf("with nothing waiting a blocked step is %s, want %s", got, want)
	}
	tabs := autoTab()
	tabs[3].Decorations = []protocol.Decoration{{Plugin: "decisions", Slot: "tab.badge", Text: "◆ 1"}}
	if got, want := colour(tabs), fmt.Sprint(lipgloss.NewStyle().Foreground(th.NeedsYou).GetForeground()); got != want {
		t.Errorf("with a decision waiting a blocked step is %s, want %s", got, want)
	}
}

func TestRecordAsks(t *testing.T) {
	asks := func(h *harness) []protocol.Message {
		var out []protocol.Message
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeRecord {
				out = append(out, m)
			}
		}
		return out
	}
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	first := asks(h)
	if len(first) != 1 || first[0].Tab != "k" || first[0].ID == "" {
		t.Fatalf("opening sent %+v", first)
	}

	// With no answer the record still shows what the tab list gave.
	if got := recordWords(h); !strings.Contains(got, "InOut's view of the box work.") || strings.Contains(got, "DETAILS") {
		t.Errorf("before the answer:\n%s", got)
	}

	// An answer for another tab, or another ask, is ignored.
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: first[0].ID, Tab: "a", Detail: autoDetail})
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: "record-999", Tab: "k", Detail: autoDetail})
	if got := recordWords(h); strings.Contains(got, "DETAILS") {
		t.Errorf("an answer that wasn't asked for was taken:\n%s", got)
	}
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: first[0].ID, Tab: "k", Detail: autoDetail})
	if got := recordWords(h); !strings.Contains(got, "DETAILS") {
		t.Fatalf("the answer wasn't taken:\n%s", got)
	}

	// The same summary asks nothing more; a new one asks once.
	h.server(sessionMsg(autoTab()))
	if n := len(asks(h)); n != 0 {
		t.Errorf("a tabs message with the same summary asked %d times", n)
	}
	newer := autoTab()
	newer[3].Auto.UpdatedAt = ago(10 * time.Second)
	h.server(sessionMsg(newer))
	second := asks(h)
	if len(second) != 1 || second[0].ID == first[0].ID {
		t.Fatalf("a new summary asked %+v", second)
	}
	// While it's on its way the old detail stays, and its answer is the old ID's.
	if got := recordWords(h); !strings.Contains(got, "DETAILS") {
		t.Errorf("the old detail went while waiting:\n%s", got)
	}
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: first[0].ID, Tab: "k", Detail: &protocol.RecordDetail{Details: []string{"stale"}}})
	if got := recordWords(h); strings.Contains(got, "stale") {
		t.Errorf("an old answer was taken:\n%s", got)
	}
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: second[0].ID, Tab: "k", Detail: &protocol.RecordDetail{Details: []string{"fresh"}}})
	if got := recordWords(h); !strings.Contains(got, "fresh") || strings.Contains(got, "the box is 5 rows") {
		t.Errorf("the new answer wasn't taken:\n%s", got)
	}

	// An answer with no detail clears it.
	newest := autoTab()
	newest[3].Auto.UpdatedAt = ago(5 * time.Second)
	h.server(sessionMsg(newest))
	h.server(protocol.Message{Type: protocol.TypeRecord, ID: asks(h)[0].ID, Tab: "k"})
	if got := recordWords(h); strings.Contains(got, "fresh") {
		t.Errorf("an answer with no detail left the old one:\n%s", got)
	}

	// A tab with no summary asks nothing, and when it loses its summary the
	// detail goes.
	h = recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	if n := len(asks(h)); n != 0 {
		t.Errorf("a tab with no summary asked %d times", n)
	}
	h = recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	answerRecord(h, "k", autoDetail)
	h.server(sessionMsg(sessionTabs()))
	if got := recordWords(h); strings.Contains(got, "DETAILS") {
		t.Errorf("detail of a summary that has gone:\n%s", got)
	}
}

func TestRecordCopies(t *testing.T) {
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	answerRecord(h, "k", autoDetail)
	h.press("y")
	if len(h.copied) != 1 {
		t.Fatalf("y copied %d times", len(h.copied))
	}
	got := h.copied[0]
	if ansi.Strip(got) != got || strings.ContainsAny(got, "│╭╮╰╯") {
		t.Errorf("the copy has colour or borders:\n%q", got)
	}
	inOrder(t, got, "PURPOSE\nInOut's view of the box work.", "NOW\nreading the tests", "PLAN · 1 of 3\n✓ 1 Read the code · found the box",
		"DECISIONS", "LINKS\nbranch dr-textbox\nTicket 7 open https://example.test/browse/T-7", "DECIDED\n- keep the old keys", "DETAILS\n- the box is 5 rows", "STARTED")
	if !strings.HasPrefix(h.m.notice, "Copied ") {
		t.Errorf("the bar says %q", h.m.notice)
	}
}

func TestRecordHasNoHints(t *testing.T) {
	opened := takeOpens(t)
	h := recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	got := recordText(h)
	for _, s := range []string{"tab links", "o / esc close", "d to answer", "⏎"} {
		if strings.Contains(got, s) {
			t.Errorf("%q is in the record:\n%s", s, got)
		}
	}
	var keys []string
	for _, k := range h.m.OpenFloatNow().Hints(h.m) {
		keys = append(keys, k.Key)
	}
	if want := []string{"tab", "d", "y", "j/k", "esc"}; !slices.Equal(keys, want) {
		t.Errorf("hints %q, want %q", keys, want)
	}
	openLinks(h, clickRecord(h, "AB-1"))
	if want := []string{"https://example.test/browse/AB-1"}; !slices.Equal(*opened, want) {
		t.Errorf("a click opened %q, want %q", *opened, want)
	}
}

// Every text wraps in full, and what the float draws is as wide as it is.
func TestRecordWrapsEverything(t *testing.T) {
	long := strings.Repeat("longword ", 40) + "end"
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	answerRecord(h, "k", &protocol.RecordDetail{
		Plan:    []protocol.PlanStep{{Text: long, Status: "blocked", Note: long}},
		Links:   []protocol.SessionLink{{Label: long, URL: "https://example.test/long"}},
		Decided: []string{long}, Details: []string{long},
	})
	got := recordWords(h)
	if n := strings.Count(got, long); n < 4 {
		t.Errorf("%d of the long texts are in full, want the step, its note, a decision and a detail:\n%s", n, got)
	}
	for _, w := range []int{100, 40, 12} {
		for i, l := range strings.Split(h.m.OpenFloatNow().View(h.m, w, 30), "\n") {
			if got := ansi.StringWidth(l); got != w {
				t.Errorf("row %d is %d wide in a float %d wide", i, got, w)
			}
		}
	}
}

func TestRecordGolden(t *testing.T) {
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	answerRecord(h, "k", autoDetail)
	golden(t, h, "record-auto")

	tabs := autoTab()
	tabs[3].Auto.Summary = "Because the small model is cheaper per turn."
	tabs[3].Auto.Now, tabs[3].Auto.PlanDone, tabs[3].Auto.PlanTotal = "", 0, 0
	h = recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	answerRecord(h, "k", askDetail)
	golden(t, h, "record-ask")
}

// A Now from before A's last prompt is headed with when it was written.
func TestRecordOldNowHeading(t *testing.T) {
	tabs := sessionTabs()
	tabs[3].Record.UpdatedAt = ago(30 * time.Minute)
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	got := strings.Join(recordBody(h), "\n")
	if want := "AT " + clockTime(ago(30*time.Minute), sessionNow); !strings.Contains(got, want+"\nwiring vim keys") || strings.Contains(got, "\nNOW\n") {
		t.Errorf("want %q over the old Now:\n%s", want, got)
	}
}

// An Ask's answer is InOut's, even when its Claude keeps a record with a
// summary of its own.
func TestRecordAskAnswerIsInOuts(t *testing.T) {
	tabs := autoTab()
	tabs[3].Record = &protocol.SessionRecord{Summary: "The agent's own purpose."}
	tabs[3].Auto.Summary = "InOut's answer."
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	answerRecord(h, "k", &protocol.RecordDetail{Question: "Why?"})
	body := strings.Join(recordBody(h), "\n")
	inOrder(t, body, "QUESTION\nWhy?", "ANSWER\nInOut's answer.")
	if strings.Contains(body, "own purpose") {
		t.Errorf("the agent's purpose is shown as the answer:\n%s", body)
	}
}

// askDetail is an Ask's long parts, with two questions to ask next.
var askDetail = &protocol.RecordDetail{Question: "Why does the summary use the small model?",
	FollowUps: []string{"What does it cost?", "Can I turn it off?"},
	Links:     []protocol.SessionLink{{Label: "Cost note", URL: "https://example.test/cost"}}}

// An Ask's record has what A may ask next: tab walks them before the links,
// and Enter or a click goes to the Ask and sends the question to the notes
// plugin, which asks A before typing it.
func TestRecordAsksNext(t *testing.T) {
	sent := func(h *harness) []protocol.Message {
		var out []protocol.Message
		for _, m := range h.srv.take() {
			if m.Type == protocol.TypeCommand {
				out = append(out, m)
			}
		}
		return out
	}
	open := func() *harness {
		h := recordWindow(t, "a", autoTab())
		h.m.OpenRecord("k")
		answerRecord(h, "k", askDetail)
		h.srv.take()
		return h
	}
	for name, c := range map[string]struct {
		do   func(h *harness)
		want string
	}{
		"enter": {func(h *harness) { h.press("tab", "tab", "enter") }, "Can I turn it off?"},
		"click": {func(h *harness) { clickRecord(h, "What does it cost?") }, "What does it cost?"},
	} {
		h := open()
		inOrder(t, strings.Join(recordBody(h), "\n"), "QUESTION", "ANSWER", "ASK NEXT", "What does it cost?", "Can I turn it off?", "LINKS", "Cost note")
		c.do(h)
		got := sent(h)
		if len(got) != 1 || got[0].Name != "notes.ask" || got[0].Tab != "k" || got[0].Text != c.want || got[0].Source != "record" {
			t.Errorf("%s sent %+v, want %q to the Ask", name, got, c.want)
		}
		if recordUp(h) || h.m.focused != "k" {
			t.Errorf("%s left the record up (%v) or A on %q", name, recordUp(h), h.m.focused)
		}
	}
	h := open()
	if text := h.m.shell.float.(*recordFloat).text(h.m); !strings.Contains(text, "What does it cost?\n") {
		t.Errorf("the copied record has no follow-ups:\n%s", text)
	}
}

// linkTabs is autoTab with an agent's link or two.
func linkTabs(links ...string) []protocol.TabInfo {
	tabs := autoTab()
	tabs[3].Record = &protocol.SessionRecord{}
	for _, l := range links {
		tabs[3].Record.Links = append(tabs[3].Record.Links, protocol.SessionLink{Label: l, URL: "https://example.test/" + l})
	}
	return tabs
}

// The picked link is the link, not its place in a list that changes.
func TestRecordPickFollowsTheLink(t *testing.T) {
	opened := takeOpens(t)
	h := recordWindow(t, "k", linkTabs("a"))
	h.m.OpenRecord("k")
	answerRecord(h, "k", &protocol.RecordDetail{Links: []protocol.SessionLink{{Label: "d", URL: "https://example.test/d"}}})
	h.press("tab", "tab", "tab") // branch, a, d
	// An agent link arrives before it.
	later := linkTabs("a", "b")
	later[3].Auto.UpdatedAt++
	h.server(sessionMsg(later))
	openLinks(h, h.press("enter"))
	if want := []string{"https://example.test/d"}; !slices.Equal(*opened, want) {
		t.Fatalf("after a link was added Enter opened %q, want %q", *opened, want)
	}
	if got := recordWords(h); !strings.Contains(got, "› d") {
		t.Errorf("the picked link isn't marked:\n%s", got)
	}
	// The new detail has gone from the one picked: nothing is picked.
	answerRecord(h, "k", &protocol.RecordDetail{Links: []protocol.SessionLink{{Label: "e", URL: "https://example.test/e"}}})
	*opened = nil
	openLinks(h, h.press("enter"))
	if len(*opened) != 0 || strings.Contains(recordWords(h), "› ") {
		t.Errorf("a link that has gone is still picked: %q\n%s", *opened, recordWords(h))
	}
	// The branch is picked by its folder.
	h.press("tab")
	later[3].Auto.UpdatedAt++
	h.server(sessionMsg(later))
	if got := recordWords(h); !strings.Contains(got, "› branch dr-textbox") {
		t.Errorf("the branch lost its pick:\n%s", got)
	}
}

// The agent's own links are shown once by URL too.
func TestRecordAgentLinksOnce(t *testing.T) {
	tabs := linkTabs("a")
	tabs[3].Record.Links = append(tabs[3].Record.Links, protocol.SessionLink{Label: "a again", URL: "https://example.test/a"})
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	if got := recordWords(h); strings.Contains(got, "a again") || strings.Count(got, "LINKS branch dr-textbox a ") != 1 {
		t.Errorf("a repeated URL shows twice:\n%s", got)
	}
}

// What A is reading stays where it is when the record grows above it.
func TestRecordKeepsItsPlace(t *testing.T) {
	tabs := autoTab()
	h := recordWindow(t, "k", tabs)
	h.m.OpenRecord("k")
	var details []string
	for i := range 40 {
		details = append(details, fmt.Sprint("detail number ", i))
	}
	answerRecord(h, "k", &protocol.RecordDetail{Details: details})
	h.press("G")
	top := func() string { return recordBody(h)[1] }
	h.press("k", "k")
	was := top()
	if was == "PURPOSE" {
		t.Fatal("didn't scroll")
	}
	more := autoTab()
	more[3].AgentNotes = []string{"one note", "another note"}
	more[3].Auto.UpdatedAt++
	h.server(sessionMsg(more))
	if got := top(); got != was {
		t.Errorf("the top row moved from %q to %q", was, got)
	}
	// At the very top the record stays there.
	h.press("g", "g")
	more[3].AgentNotes = append(more[3].AgentNotes, "a third")
	h.server(sessionMsg(more))
	if got := top(); got != "PURPOSE" {
		t.Errorf("at the top the record moved to %q", got)
	}
}

// An ask the old connection never answered is made again after a reconnect.
func TestRecordAsksAfterReconnect(t *testing.T) {
	h := recordWindow(t, "k", autoTab())
	h.m.OpenRecord("k")
	h.srv.take()
	h.update(reconnectedMsg{h.srv})
	h.srv.take()
	h.server(sessionMsg(autoTab()))
	h.srv.last(t, protocol.TypeRecord)
}

// Each of the record's hints does on a click what its key does.
func TestRecordHintsClick(t *testing.T) {
	opened := takeOpens(t)
	h := recordWindow(t, "k", linkTabs("a"))
	h.m.OpenRecord("k")
	clickHint(t, h, "tab links") // the branch
	clickHint(t, h, "tab links")
	if got := recordWords(h); !strings.Contains(got, "› a") {
		t.Fatalf("two clicks on tab links picked no link:\n%s", got)
	}
	x, y := barHintX(t, h, "⏎ open")
	h.m.barChanged = time.Time{}
	openLinks(h, h.update(click(x, y)))
	openLinks(h, h.update(release(x, y)))
	if want := []string{"https://example.test/a"}; !slices.Equal(*opened, want) {
		t.Errorf("a click on open opened %q, want %q", *opened, want)
	}
	clickHint(t, h, "y copy it all")
	if !strings.HasPrefix(h.m.notice, "Copied ") {
		t.Errorf("a click on copy says %q", h.m.notice)
	}
	h.m.notice = ""
	clickHint(t, h, "esc close")
	if recordUp(h) {
		t.Error("a click on esc close left the record up")
	}
}

// Without the Decisions plugin the record has no decisions, and no key for them.
func TestRecordWithoutDecisions(t *testing.T) {
	h := recordWindow(t, "k", sessionTabs())
	h.m.OpenRecord("k")
	has := func() bool {
		return strings.Contains(recordText(h), "DECISIONS") || slices.ContainsFunc(h.m.OpenFloatNow().(*recordFloat).Hints(h.m), func(x Hint) bool { return x.Key == "d" })
	}
	if !has() {
		t.Fatal("nothing about decisions with the plugin running")
	}
	h.server(protocol.Message{Type: protocol.TypePlugins, Plugins: &protocol.PluginsInfo{}})
	if has() {
		t.Errorf("still there without it:\n%s", recordText(h))
	}
}
