package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// sessionNow is the time the Session block's tests run at.
var sessionNow = time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

// ago is d before sessionNow, in unix seconds.
func ago(d time.Duration) int64 { return sessionNow.Add(-d).Unix() }

// textBoxTab is S05's 5K1 Text box: working, with a record, a plan 3 of 5
// and a branch.
func textBoxTab() protocol.TabInfo {
	return protocol.TabInfo{
		ID: "k", Name: "5K1 Text box", Key: "5K1", Title: "Text box", Kind: "claude", RoleLabel: "builder",
		Cwd: "/home/me/inout-dr-textbox", Repo: "/home/me/inout-dr-textbox", Running: true,
		State: "working", Since: ago(2 * time.Minute), Tool: "Edit pane/text.go", Branch: "dr-textbox",
		ContextUsed: 76, ContextWindow: 200,
		Created: ago(80 * time.Minute), PromptAt: ago(2 * time.Minute), LastPrompt: "make the text box take vim keys",
		Record: &protocol.SessionRecord{
			Title: "Text box", Summary: "Building the answer box in the decisions pane, with vim keys.",
			Now: "wiring vim keys into the box", PlanDone: 3, PlanTotal: 5,
			Plan: []protocol.PlanStep{
				{Text: "Box renders in the pane", Status: "done"}, {Text: "Enter sends, esc cancels", Status: "done"},
				{Text: "Grows to 5 lines", Status: "done"}, {Text: "Vim keys", Status: "active"},
				{Text: "Tests and handover", Status: "todo"},
			},
		},
	}
}

// with is t changed by f.
func withTab(t protocol.TabInfo, f func(*protocol.TabInfo)) protocol.TabInfo {
	f(&t)
	return t
}

// lineTexts is what blockLines draws for f at w with all the room it needs,
// as plain text.
func lineTexts(f sessionFacts, w int) []string {
	var out []string
	for _, l := range blockLines(theme.Default(), f, w, unbounded) {
		out = append(out, l.text())
	}
	return out
}

func TestStateLine(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*protocol.TabInfo)
		want string
	}{
		{"working on a tool", func(*protocol.TabInfo) {}, "◌ working 2m · Edit pane/text.go"},
		{"working between tools", func(t *protocol.TabInfo) { t.Tool = "" }, "◌ working 2m"},
		{"needs you", func(t *protocol.TabInfo) { t.State, t.Since = "needs_you", ago(5*time.Minute) }, "● needs you 5m"},
		{"waiting on its background", func(t *protocol.TabInfo) { t.Tool, t.Background = "", 2 }, "◌ working 2m · 2 in the background"},
		{"a usage limit", func(t *protocol.TabInfo) {
			t.State, t.Stopped, t.Since = "error", "usage limit until 9pm", ago(5*time.Minute)
		}, "✗ stopped: usage limit until 9pm · 5m"},
		{"an error it doesn't name", func(t *protocol.TabInfo) { t.State, t.Since = "error", 0 }, "✗ stopped: error"},
		{"paused", func(t *protocol.TabInfo) { t.State, t.Since = "paused", ago(5*time.Minute) }, "‖ paused 5m"},
		{"finished today", func(t *protocol.TabInfo) { t.State, t.Since = "done", ago(2*time.Minute) }, "✓ finished 10:58"},
		{"finished yesterday", func(t *protocol.TabInfo) { t.State, t.Since = "done", ago(24*time.Hour) }, "✓ finished 14 Dec 11:00"},
		{"flagged", func(t *protocol.TabInfo) { t.Look = "stuck" }, "✦ ◌ working 2m · Edit pane/text.go"},
		{"no state yet", func(t *protocol.TabInfo) { t.State = "" }, ""},
		{"stopped", func(t *protocol.TabInfo) { t.State, t.Running = "", false }, "not running"},
	} {
		got := stateLine(theme.Default(), sessionFacts{Tab: withTab(textBoxTab(), c.set), Now: sessionNow}).text()
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlanBar(t *testing.T) {
	for _, c := range []struct {
		done, total int
		want        string
	}{{3, 5, "▰▰▰▱▱"}, {0, 1, "▱"}, {10, 20, "▰▰▰▰▰▱▱▱▱▱"}, {19, 20, "▰▰▰▰▰▰▰▰▰▱"}, {7, 5, "▰▰▰▰▰"}} {
		if got := planBar(c.done, c.total); got != c.want {
			t.Errorf("planBar(%d, %d) = %q, want %q", c.done, c.total, got, c.want)
		}
	}
}

func TestDecisionText(t *testing.T) {
	for badge, want := range map[string]string{"◆ 1": "◆ 1 decision", "◆ 3": "◆ 3 decisions", "↗": "↗ held", "": ""} {
		if got := decisionText(badge); got != want {
			t.Errorf("decisionText(%q) = %q, want %q", badge, got, want)
		}
	}
}

func TestKindOf(t *testing.T) {
	bare := withTab(textBoxTab(), func(t *protocol.TabInfo) { t.Record = nil })
	inShell := protocol.TabInfo{Kind: "shell", State: "working"}
	for _, c := range []struct {
		name    string
		tab     protocol.TabInfo
		harness bool
		want    sessionKind
	}{
		{"record", textBoxTab(), false, kindClaudeRecord}, {"no record", bare, false, kindClaudeBare},
		{"harness", textBoxTab(), true, kindHarness}, {"shell", protocol.TabInfo{Kind: "shell"}, false, kindShell},
		{"a Claude in a shell", inShell, false, kindClaudeBare},
	} {
		if got := kindOf(c.tab, c.harness); got != c.want {
			t.Errorf("%s: kind %d, want %d", c.name, got, c.want)
		}
	}
}

func TestSessionLinks(t *testing.T) {
	tab := withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Record.Links = []protocol.SessionLink{
			{URL: "https://a.test/pull/4", Kind: "pr", State: "open"},
			{URL: "https://a.test/x", Label: "Notes"},
			{URL: "https://docs.test/y"},
			{URL: "file:///home/me/plan.md", Kind: "file"},
		}
	})
	var got []string
	for _, l := range sessionLinks(tab) {
		got = append(got, linkLabel(l))
	}
	if want := []string{"branch dr-textbox", "PR open", "Notes", "docs.test", "plan.md"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}
	if l := sessionLinks(tab)[0]; l.Path != tab.Repo {
		t.Errorf("the branch opens %q, want its folder", l.Path)
	}
	if n := len(sessionLinks(protocol.TabInfo{})); n != 0 {
		t.Errorf("%d links on a tab with none", n)
	}
}

func TestLinesFitWidth(t *testing.T) {
	tab := withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Title, t.Tool = "日本語のメモ日本語のメモ", "🍒🍒 Edit 日本語/🍒🍒🍒🍒🍒.go"
		t.Branch = strings.Repeat("long-", 20)
		t.Record.Summary, t.Record.Now = strings.Repeat("x", 300), strings.Repeat("語", 80)
	})
	for _, badge := range []string{"◆ 12345678901234567890", ""} {
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Badge: badge, Now: sessionNow}, 20, unbounded) {
			if w := ansi.StringWidth(l.render()); w > 20 {
				t.Errorf("%d wide: %q", w, l.text())
			}
		}
	}
	if got := wrapTo(strings.Repeat("word ", 30), 20, 2); len(got) != 2 || !strings.HasSuffix(got[1], "…") {
		t.Errorf("wrapTo = %q, want two lines, the second ending …", got)
	}
	if got := wrapTo("one two", 20, 2); !slices.Equal(got, []string{"one two"}) {
		t.Errorf("wrapTo cut text that fits: %q", got)
	}
	if got := wrapTo(strings.Repeat("語", 40), 20, 3); len(got) != 3 || ansi.StringWidth(got[2]) > 20 || !strings.HasSuffix(got[2], "…") {
		t.Errorf("wide characters: %q", got)
	}
}

// clock is 14:02 on sessionNow's day, in unix seconds.
var clock = time.Date(2026, 12, 15, 14, 2, 0, 0, time.UTC).Unix()

// drawing is the spec's picture of a session: 5K1 Text box with two notes.
func drawing() sessionFacts {
	tab := textBoxTab()
	tab.Record.UpdatedAt = ago(time.Minute)
	tab.Branch = ""
	tab.AgentNotes = []string{"Left paste out, it needs a server change", "Check ctrl+c in the box first"}
	tab.AgentNotesAt = clock
	return sessionFacts{Tab: tab, Badge: "◆ 1", Now: sessionNow}
}

func TestAccountOf(t *testing.T) {
	at := sessionNow.Unix()
	rec := func(updated int64, summary, now string) *protocol.SessionRecord {
		return &protocol.SessionRecord{Summary: summary, Now: now, UpdatedAt: updated, PlanDone: 1, PlanTotal: 4}
	}
	auto := func(updated int64, summary, now string) *protocol.SessionRecord {
		r := rec(updated, summary, now)
		r.PlanDone, r.PlanTotal = 2, 3
		return r
	}
	for _, c := range []struct {
		name         string
		record, auto *protocol.SessionRecord
		promptAt     int64
		want         account
	}{
		{"record only", rec(at-60, "S", "N"), nil, at - 600, account{"S", "N", at - 60, false, 1, 4}},
		{"auto only", nil, auto(at-60, "AS", "AN"), at - 600, account{"AS", "AN", at - 60, false, 2, 3}},
		{"nothing", nil, nil, at - 600, account{}},
		{"a record with a title takes auto's", &protocol.SessionRecord{Title: "T"}, auto(at-60, "AS", "AN"), at - 600,
			account{"AS", "AN", at - 60, false, 2, 3}},
		{"the record's summary wins", rec(at-120, "S", ""), auto(at-60, "AS", "AN"), at - 600, account{"S", "AN", at - 60, false, 1, 4}},
		{"a record's old now loses to a newer one", rec(at-3600, "S", "N"), auto(at-300, "AS", "AN"), at - 600,
			account{"S", "AN", at - 300, false, 1, 4}},
		{"a record's new now wins", rec(at-60, "S", "N"), auto(at-30, "AS", "AN"), at - 600, account{"S", "N", at - 60, false, 1, 4}},
		{"both old, auto newer", rec(at-3600, "S", "N"), auto(at-1200, "AS", "AN"), at - 600, account{"S", "AN", at - 1200, true, 1, 4}},
		{"both old, record newer", rec(at-1200, "S", "N"), auto(at-3600, "AS", "AN"), at - 600, account{"S", "N", at - 1200, true, 1, 4}},
		{"no prompt is never old", rec(at-86400, "S", "N"), nil, 0, account{"S", "N", at - 86400, false, 1, 4}},
		{"an old summary with no now", rec(at-3600, "S", ""), nil, at - 600, account{"S", "", at - 3600, true, 1, 4}},
		{"text is made safe", rec(at-60, "S\x1b[31m red", "N\nM"), nil, 0, account{"S red", "N M", at - 60, false, 1, 4}},
	} {
		tab := protocol.TabInfo{Record: c.record, Auto: c.auto, PromptAt: c.promptAt}
		if got := accountOf(tab); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestNowLabel(t *testing.T) {
	if got := nowLabel(account{At: clock}, sessionNow); got != "Now: " {
		t.Errorf("%q", got)
	}
	if got := nowLabel(account{At: clock, Old: true}, sessionNow); got != "At 14:02: " {
		t.Errorf("%q", got)
	}
}

func TestBlockLines(t *testing.T) {
	th := theme.Default()
	draw := func(f sessionFacts, h int) []string {
		var out []string
		for _, l := range blockLines(th, f, 33, h) {
			out = append(out, l.text())
		}
		return out
	}
	check := func(name string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: got\n%s\nwant\n%s", name, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	check("the spec's drawing", draw(drawing(), unbounded), []string{
		"5K1 Text box · builder",
		"◌ working 2m · Edit pane/text.go",
		"Building the answer box in the",
		"decisions pane, with vim keys.",
		"Now: wiring vim keys into the box",
		"Plan ▰▰▰▱▱ 3 of 5",
		"✓ 1 Box renders in the pane",
		"✓ 2 Enter sends, esc cancels",
		"✓ 3 Grows to 5 lines",
		"◌ 4 Vim keys",
		"  5 Tests and handover",
		"Claude's notes · 14:02",
		"- Left paste out, it needs a",
		"  server change",
		"- Check ctrl+c in the box first",
		"Context 38% · ◆ 1 decision",
	})

	waiting := drawing()
	waiting.Tab.NeedsYou = "Shall I drop the old answer box, or keep it behind a flag until the vim keys are in?"
	got := draw(waiting, unbounded)
	check("waiting on A", got[3:7], []string{"decisions pane, with vim keys.", "Shall I drop the old answer box,", "or keep it behind a flag until", "the vim keys are in?"})
	if strings.Contains(strings.Join(got, "\n"), "Now:") {
		t.Errorf("a question and Now both show:\n%s", strings.Join(got, "\n"))
	}
	purple := lipgloss.NewStyle().Foreground(th.NeedsYou).GetForeground()
	for _, l := range blockLines(th, waiting, 33, unbounded) {
		if strings.HasPrefix(l.text(), "Shall") && l[0].style.GetForeground() != purple {
			t.Errorf("the question is %v, want the needs-you colour", l[0].style.GetForeground())
		}
	}
	look := drawing()
	look.Tab.Look = "stuck on the migration"
	if got := draw(look, unbounded); !slices.Contains(got, "stuck on the migration") || slices.Contains(got, "Now: wiring vim keys into the box") {
		t.Errorf("Look doesn't take Now's place:\n%s", strings.Join(got, "\n"))
	}

	old := drawing()
	old.Tab.PromptAt = sessionNow.Unix()
	old.Tab.Record.UpdatedAt = ago(time.Hour)
	if got := draw(old, unbounded); !slices.Contains(got, "At 10:00: wiring vim keys into") {
		t.Errorf("an old now:\n%s", strings.Join(got, "\n"))
	}
	old.Tab.Record.Now = ""
	if got := draw(old, unbounded); !slices.Contains(got, "As of 10:00") {
		t.Errorf("an old summary with no now:\n%s", strings.Join(got, "\n"))
	}

	bare := sessionFacts{Tab: protocol.TabInfo{ID: "a", Name: "1A1 Sending", Key: "1A1", Title: "Sending", Kind: "claude", Running: true,
		State: "working", Since: ago(7 * time.Minute), LastPrompt: "fix the login redirect", Branch: "main"}, Now: sessionNow}
	check("neither source", draw(bare, unbounded), []string{"1A1 Sending", "◌ working 7m", "\"fix the login redirect\""})
	bare.Tab.LastPrompt = strings.Repeat("redirect ", 20)
	if got := draw(bare, unbounded); len(got) != 4 || !strings.HasSuffix(got[3], "…") {
		t.Errorf("a long prompt takes more than two rows:\n%s", strings.Join(got, "\n"))
	}
	bare.Tab.LastPrompt = ""
	check("no prompt either", draw(bare, unbounded), []string{"1A1 Sending", "◌ working 7m", "No summary yet"})
	for name, set := range map[string]func(*protocol.TabInfo){
		"a record": func(t *protocol.TabInfo) { t.Record = &protocol.SessionRecord{Summary: "Fixing it."} },
		"auto":     func(t *protocol.TabInfo) { t.Auto = &protocol.SessionRecord{Summary: "Fixing it."} },
	} {
		tab := bare.Tab
		tab.LastPrompt = "fix the login redirect"
		set(&tab)
		check(name+" alone", draw(sessionFacts{Tab: tab, Now: sessionNow}, unbounded), []string{"1A1 Sending", "◌ working 7m", "Fixing it."})
	}

	shell := protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout", Branch: "main", Running: true, Command: "make test",
		AgentNotes: []string{"not drawn"}}
	check("a running shell", draw(sessionFacts{Tab: shell, Num: 3, Home: "/home/me", Now: sessionNow}, unbounded),
		[]string{"3 zsh · shell", "$ make test", "~/inout"})
	shell.Running, shell.Command = false, "zsh"
	check("an idle shell", draw(sessionFacts{Tab: shell, Num: 3, Home: "/home/me", Now: sessionNow}, unbounded),
		[]string{"3 zsh · shell", "~/inout"})
	// A tab that isn't a Claude session never shows notes, even with some set.
	other := protocol.TabInfo{ID: "o", Name: "logs", Kind: "pr", Running: true, AgentNotes: []string{"not drawn"}}
	if got := strings.Join(draw(sessionFacts{Tab: other, Now: sessionNow}, unbounded), "\n"); strings.Contains(got, "not drawn") {
		t.Errorf("notes on a program that isn't Claude:\n%s", got)
	}
}

// The block says what A can't see elsewhere: not the prompt, the branch or
// links.
func TestBlockNeverSaysWhatWent(t *testing.T) {
	f := drawing()
	f.Tab.Branch = "dr-textbox"
	f.Tab.LastPrompt = "make the text box take vim keys"
	f.Tab.Record.Links = []protocol.SessionLink{{URL: "https://a.test/1"}, {URL: "https://a.test/2"}}
	got := strings.Join(lineTexts(f, 33), "\n")
	for _, no := range []string{"Asked", "Branch", "link", "dr-textbox", "make the text box"} {
		if strings.Contains(got, no) {
			t.Errorf("the block says %q:\n%s", no, got)
		}
	}
}

func TestBlockLinesFit(t *testing.T) {
	th := theme.Default()
	f := drawing()
	f.Tab.AgentNotes = nil
	for i := range 5 {
		f.Tab.AgentNotes = append(f.Tab.AgentNotes, strings.Repeat("note "+strings.Repeat("x", i)+" ", 32)[:160])
	}
	f.Tab.Record.Summary = strings.Repeat("a long summary ", 30)
	f.Tab.Record.Now = strings.Repeat("語", 80)
	partly := 0
	for _, h := range []int{22, 17, 9, 5} {
		rows := blockLines(th, f, 33, h)
		if len(rows) > h {
			t.Errorf("h %d: %d rows", h, len(rows))
		}
		var texts []string
		for _, l := range rows {
			texts = append(texts, l.text())
			if w := ansi.StringWidth(l.render()); w > 33 {
				t.Errorf("h %d: %d wide: %q", h, w, l.text())
			}
		}
		all := strings.Join(texts, "\n")
		if h >= 9 {
			if texts[0] != "5K1 Text box · builder" || !strings.HasPrefix(texts[1], "◌ working") || texts[len(texts)-1] != "Context 38% · ◆ 1 decision" {
				t.Errorf("h %d: name, state and context aren't all there:\n%s", h, all)
			}
		}
		if h == 9 && !strings.Contains(all, "5 notes from Claude") {
			t.Errorf("h 9: nothing says there are notes:\n%s", all)
		}
		if h == 5 && (texts[0] != "5K1 Text box · builder" || texts[len(texts)-1] != "Context 38% · ◆ 1 decision") {
			t.Errorf("h 5:\n%s", all)
		}
		if left := 5 - strings.Count(all, "- note"); left > 0 && strings.Contains(all, "Claude's notes") {
			partly++
			want := "+" + strconv.Itoa(left) + " more notes"
			if left == 1 {
				want = "+1 more note"
			}
			if texts[len(texts)-2] != want {
				t.Errorf("h %d: %d notes left out, and no row says %q:\n%s", h, left, want, all)
			}
		}
	}
	if partly == 0 {
		t.Error("no height left some notes out and some in")
	}
	// The order rows give way in: notes, then the summary to 2 and 1 rows,
	// then Now to 1, then rows above the context.
	f.Tab.Record.Summary = strings.Repeat("summary ", 30)
	f.Tab.AgentNotes = f.Tab.AgentNotes[:1]
	count := func(h int) (summary, now int, notes string) {
		for _, l := range blockLines(th, f, 33, h) {
			switch tx := l.text(); {
			case strings.Contains(tx, "summary"):
				summary++
			case strings.HasPrefix(tx, "Now") || strings.HasPrefix(tx, "語"):
				now++
			case strings.HasPrefix(tx, "Claude's notes"), strings.HasSuffix(tx, "from Claude"):
				notes = tx
			}
		}
		return
	}
	for _, c := range []struct {
		h, summary, now int
		notes           string
	}{
		{unbounded, 3, 2, "Claude's notes · 14:02"}, {12, 3, 2, "Claude's notes · 14:02"}, {11, 3, 2, "1 note from Claude"},
		{10, 3, 2, "1 note from Claude"}, {9, 2, 2, "1 note from Claude"}, {8, 1, 2, "1 note from Claude"},
		{7, 1, 1, "1 note from Claude"}, {6, 1, 1, ""}, {5, 1, 1, ""}, {4, 1, 0, ""}, {3, 0, 0, ""},
	} {
		if s, n, notes := count(c.h); s != c.summary || n != c.now || notes != c.notes {
			t.Errorf("h %d: summary %d, now %d, notes %q; want %d, %d, %q", c.h, s, n, notes, c.summary, c.now, c.notes)
		}
	}
	f.Tab.AgentNotes = append(f.Tab.AgentNotes, "two")
	if _, _, notes := count(10); notes != "2 notes from Claude" {
		t.Errorf("two notes with no room: %q", notes)
	}
}

func TestStateLineStale(t *testing.T) {
	stale := withTab(textBoxTab(), func(t *protocol.TabInfo) { t.Stale = true })
	line := func(tab protocol.TabInfo, w int) string {
		return blockLines(theme.Default(), sessionFacts{Tab: tab, Now: sessionNow}, w, unbounded)[1].text()
	}
	if got := line(stale, 60); got != "◌ working 2m · Edit pane/text.go · older build" {
		t.Errorf("a stale tab: %q", got)
	}
	if got := line(stale, 40); strings.Contains(got, "older build") {
		t.Errorf("it doesn't fit and shows: %q", got)
	}
	if got := line(textBoxTab(), 60); strings.Contains(got, "older build") {
		t.Errorf("a current tab: %q", got)
	}
	shell := protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Stale: true, Running: true, Command: "make"}
	for _, l := range blockLines(theme.Default(), sessionFacts{Tab: shell, Now: sessionNow}, 60, unbounded) {
		if strings.Contains(l.text(), "older build") {
			t.Errorf("a shell says %q", l.text())
		}
	}
}

// A rename changes a tab's name and leaves the title its session started
// with, so the name counts once it isn't the one it was given.
func TestSessionName(t *testing.T) {
	for _, c := range []struct {
		tab  protocol.TabInfo
		want string
	}{
		{protocol.TabInfo{Key: "5K1", Title: "Text box", Name: "5K1 Text box"}, "5K1 Text box"},
		{protocol.TabInfo{Key: "5K1", Title: "Text box"}, "5K1 Text box"},
		{protocol.TabInfo{Key: "5K1", Title: "Text box", Name: "5K1 Answer box"}, "5K1 Answer box"},
		{protocol.TabInfo{Key: "5K1", Title: "Text box", Name: "Answer box"}, "5K1 Answer box"},
		{protocol.TabInfo{Title: "Home by repo", Name: "Builder", RoleLabel: "Builder"}, "Home by repo"},
		{protocol.TabInfo{Title: "Home by repo", Name: "Home page", RoleLabel: "Builder"}, "Home page"},
		{protocol.TabInfo{Key: "main", Title: "Planner", Name: "Decisions revamp"}, "Decisions revamp"},
		{protocol.TabInfo{Name: "zsh"}, "zsh"},
	} {
		if got := sessionName(nil, c.tab); got != c.want {
			t.Errorf("%+v is called %q, want %q", []string{c.tab.Key, c.tab.Title, c.tab.Name}, got, c.want)
		}
	}
}

// Notes show whole when everything fits, else each is cut to 2 rows.
func TestBlockNotesWholeWhenThereIsRoom(t *testing.T) {
	f := drawing()
	long := strings.Repeat("a note that runs on ", 8)[:159] + "!"
	f.Tab.AgentNotes = []string{long, "short"}
	f.Tab.Record.Plan = nil // the steps are indented as a note's rows are
	rows := func(h int) int {
		n := 0
		for _, l := range blockLines(theme.Default(), f, 33, h) {
			if strings.HasPrefix(l.text(), "  ") || strings.HasPrefix(l.text(), "- ") {
				n++
			}
		}
		return n
	}
	whole := rows(unbounded)
	if whole < 6 {
		t.Fatalf("a 160 character note and a short one took %d rows, want it whole", whole)
	}
	var parts []string
	for _, l := range lineTexts(f, 33) {
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "  ") {
			parts = append(parts, l[2:])
		}
	}
	if got := strings.Join(parts, " "); !strings.HasPrefix(got, long) {
		t.Errorf("the note isn't whole:\n%q", got)
	}
	// With room for the cut notes only, each is 2 rows at most.
	if cut := rows(len(blockLines(theme.Default(), f, 33, unbounded)) - 1); cut >= whole || cut > 4 {
		t.Errorf("without room the notes took %d rows, want at most 4 (whole is %d)", cut, whole)
	}
}

// The role is left out of the name row when it says the name again.
func TestBlockNameWithoutRepeatedRole(t *testing.T) {
	tab := withTab(textBoxTab(), func(t *protocol.TabInfo) { t.Key, t.Title, t.Name, t.RoleLabel = "main", "", "Harness", "harness" })
	if got := lineTexts(sessionFacts{Tab: tab, Main: true, Now: sessionNow}, 33)[0]; got != "Harness" {
		t.Errorf("name row %q, want Harness", got)
	}
	tab.RoleLabel = "planner"
	if got := lineTexts(sessionFacts{Tab: tab, Main: true, Now: sessionNow}, 33)[0]; got != "Harness · planner" {
		t.Errorf("name row %q, want Harness · planner", got)
	}
}

// A shell with no program running is waiting at its prompt, not stopped.
func TestStateLineOfAShell(t *testing.T) {
	got := stateLine(theme.Default(), sessionFacts{Tab: protocol.TabInfo{Kind: "shell", Name: "zsh"}, Now: sessionNow}).text()
	if got != "shell at its prompt" {
		t.Errorf("%q", got)
	}
}

// What a main agent last did to the session goes at the end of a row that has
// room, and never takes a row.
func TestBlockSaysWhatAMainAgentDid(t *testing.T) {
	acted := func(by string) func(*protocol.TabInfo) {
		return func(t *protocol.TabInfo) {
			t.State, t.Tool, t.Since = "done", "", ago(2*time.Minute)
			t.Acted = &protocol.Acted{By: by, Did: "typed", At: ago(time.Minute)}
		}
	}
	with := func(by string, w int) []string {
		return lineTexts(sessionFacts{Tab: withTab(textBoxTab(), acted(by)), Now: sessionNow}, w)
	}
	none := lineTexts(sessionFacts{Tab: withTab(textBoxTab(), func(t *protocol.TabInfo) { acted("")(t); t.Acted = nil }), Now: sessionNow}, 33)
	for _, c := range []struct {
		by   string
		w    int
		want string
	}{
		{"InOut", 60, "✓ finished 10:58 · InOut typed 10:59"},
		{"InOut", 33, " · InOut typed 10:59"},
		{"A project with a very long name", 33, "… typed 10:59"},
	} {
		got := with(c.by, c.w)
		if !strings.Contains(strings.Join(got, "\n"), c.want) {
			t.Errorf("%s in %d: %q", c.by, c.w, got)
		}
		if c.w == 33 && len(got) != len(none) {
			t.Errorf("%s took a row: %d rows, want %d", c.by, len(got), len(none))
		}
	}
	if got := strings.Join(with("InOut", 18), "\n"); strings.Contains(got, "typed") {
		t.Errorf("with no room it says %q", got)
	}
	shell := protocol.TabInfo{Name: "zsh", Kind: "shell", Cwd: "/w/app", Acted: &protocol.Acted{By: "Harness", Did: "renamed", At: ago(time.Minute)}}
	if got := lineTexts(sessionFacts{Tab: shell, Now: sessionNow}, 40); got[len(got)-1] != "/w/app · Harness renamed 10:59" {
		t.Errorf("a shell's block %q", got)
	}
}

// everythingOn is a session with every line the block can have under its state
// line, and its points.
func everythingOn() sessionFacts {
	return sessionFacts{Now: sessionNow, CarryAt: sessionNow.Add(time.Hour).Unix(), Projects: []protocol.ProjectInfo{{ID: "p", Name: "Recipe app", Budget: "The week is at 85%. Stopped by your budget."}}, Tab: withTab(textBoxTab(), func(tab *protocol.TabInfo) {
		tab.State, tab.Tool, tab.ProjectID = "idle", "", "p"
		tab.Waits = []protocol.Wait{{ID: "w", What: "offline-mode to reach main", Since: ago(5 * time.Minute), Until: sessionNow.Add(time.Hour).Unix()}}
		tab.Closing = &protocol.Closing{Answers: []string{"the login page on a phone", "the cache is only cleared at midnight", ""}, At: ago(time.Minute)}
		tab.Stage, tab.StageWhy = "build", "3 files not committed, changed since its last tests"
		tab.Tests, tab.TestsAt = "TestSave and TestLoad failed before this session changed anything, and still do, TestOpen fails since", ago(time.Minute)
		tab.Points = []protocol.PointList{{ID: "a", At: ago(time.Minute), Current: true, Asked: true, Answered: true, Ended: true,
			Points: []protocol.Point{{Text: "the map", State: "done"}, {Text: "colours", State: "disagreed"}, {Text: "search"}}}}
	}), Same: []samePlace{{"2 Photo upload", protocol.SamePlace{File: "src/keys.go", Func: "handleKey"}}, {"3 Login page", protocol.SamePlace{File: "src/save.go"}}}}
}

// With everything on at once, in a block of any height, nothing the block has
// without those lines and matters more is pushed out: what the session asks
// and how full its context is, and unless it's short what it's doing.
func TestTheBlockWithEverythingOn(t *testing.T) {
	const ask = "Drop the old box, or keep it beside the new one until everybody has moved over?"
	draw := func(f sessionFacts, h int) string {
		var out []string
		for _, l := range blockLines(theme.Default(), f, 40, h) {
			out = append(out, l.text())
		}
		return strings.Join(out, "\n")
	}
	for name, change := range map[string]func(*protocol.TabInfo){
		"nothing asked": func(*protocol.TabInfo) {},
		"asks, with no summary on low": func(tab *protocol.TabInfo) {
			tab.State, tab.NeedsYou, tab.Record, tab.LastPrompt = "needs_you", ask+" Nobody has asked for it.", nil, ""
		},
		"asks":    func(tab *protocol.TabInfo) { tab.State, tab.NeedsYou = "needs_you", ask },
		"flagged": func(tab *protocol.TabInfo) { tab.Look = ask },
	} {
		all := everythingOn()
		all.Tab = withTab(all.Tab, change)
		bare := sessionFacts{Now: all.Now, Tab: withTab(textBoxTab(), func(tab *protocol.TabInfo) { tab.State, tab.Tool = "idle", "" })}
		bare.Tab = withTab(bare.Tab, change)
		all.SummariesOff = strings.Contains(name, "low")
		bare.SummariesOff = all.SummariesOff
		for h := 5; h <= 40; h++ {
			got, without := draw(all, h), draw(bare, h)
			// What's cut to a row says so, or ends on something whole.
			if strings.Contains(got, "You said") && !strings.Contains(got, "1 done") && !strings.Contains(got, "\nYou said 3 things · 1 no answer\n") ||
				strings.Contains(got, "Waiting for") && !strings.Contains(got, "until") && !strings.Contains(got, "…") ||
				strings.Contains(got, "The week is") && !strings.Contains(got, "budget.") && !strings.Contains(got, "…") {
				t.Errorf("%s, in %d rows, a line is cut without saying so:\n%s", name, h, got)
			}
			if n := strings.Count(got, "\n") + 1; n > h {
				t.Errorf("%s, %d rows in %d:\n%s", name, n, h, got)
			}
			keeps := []string{"Context 38%"}
			if name != "nothing asked" {
				keeps = append(keeps, strings.Fields(all.Tab.NeedsYou+" "+all.Tab.Look)...)
			} else if h >= sameRoom+3 { // with room for a row of each
				keeps = append(keeps, "Now:")
			}
			for _, word := range keeps {
				if strings.Contains(without, word) && !strings.Contains(got, word) {
					t.Errorf("%s, in %d rows, lost %q:\n%s\n-- without:\n%s", name, h, word, got, without)
					break
				}
			}
		}
		if got := draw(all, 40); !strings.Contains(got, "Building: ") || !strings.Contains(got, "Tests at") || !strings.Contains(got, "Waiting for offline-mode") || name == "nothing asked" && !strings.Contains(got, "Not tested:") || !strings.Contains(got, "Carrying on at") || !strings.Contains(got, "The week is at 85%") || !strings.Contains(got, "keys.go") || !strings.Contains(got, "You said 3 things") {
			t.Errorf("%s, with room for all of it:\n%s", name, got)
		}
	}
}

// The points and the closing answers each have a row from the height where
// there's one for everything, and at every height above it: the lines under the
// state line take their second rows after that.
func TestThePointsAndClosingAnswersKeepARow(t *testing.T) {
	notes := func(tab *protocol.TabInfo) { tab.AgentNotes = []string{"Try it on a phone"} }
	for name, c := range map[string]struct {
		change          func(*protocol.TabInfo)
		points, closing int // the first height with each
	}{
		"no notes": {func(*protocol.TabInfo) {}, 11, 15},
		"a note":   {notes, 11, 17},
	} {
		f := everythingOn()
		f.Tab = withTab(f.Tab, c.change)
		for h := 5; h <= 45; h++ {
			var out []string
			for _, l := range blockLines(theme.Default(), f, 40, h) {
				out = append(out, l.text())
			}
			got := strings.Join(out, "\n")
			if has := strings.Contains(got, "You said 3 things"); has != (h >= c.points) {
				t.Errorf("%s, in %d rows, the points show: %v\n%s", name, h, has, got)
			}
			if has := strings.Contains(got, "2 closing answers") || strings.Contains(got, "Not tested:"); has != (h >= c.closing) {
				t.Errorf("%s, in %d rows, the closing answers show: %v\n%s", name, h, has, got)
			}
		}
	}
}

func stagedTab() protocol.TabInfo {
	return withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Stage, t.StageWhy, t.StageAt = "passed", "the 12 tests it ran passed on what's committed", ago(58*time.Minute)
	})
}

func TestTheBlockSaysHowFarAlong(t *testing.T) {
	if got := lineTexts(sessionFacts{Tab: stagedTab(), Now: sessionNow}, 80); got[2] != "Passed at 10:02: the 12 tests it ran passed on what's committed" {
		t.Errorf("%q", got[2])
	}
	if got := lineTexts(sessionFacts{Tab: stagedTab(), Now: sessionNow}, 33); got[2] != "Passed at 10:02: the 12 tests it" || got[3] != "ran passed on what's committed" {
		t.Errorf("33 wide: %q", got[2:4])
	}
	for _, stage := range []string{"", "a later InOut's"} {
		tab := withTab(stagedTab(), func(t *protocol.TabInfo) { t.Stage = stage })
		if got := strings.Join(lineTexts(sessionFacts{Tab: tab, Now: sessionNow}, 80), "\n"); strings.Contains(got, "12 tests") {
			t.Errorf("stage %q:\n%s", stage, got)
		}
	}
}

// A session's question isn't pushed out by how far along it is.
func TestStageGivesWayToAQuestion(t *testing.T) {
	for _, ask := range []func(*protocol.TabInfo){
		func(t *protocol.TabInfo) { t.State, t.NeedsYou = "needs_you", "Which colour?" },
		func(t *protocol.TabInfo) { t.Look = "Which colour?" },
	} {
		for h, want := range map[int]bool{5: false, 9: false, 10: true} {
			var out []string
			for _, l := range blockLines(theme.Default(), sessionFacts{Tab: withTab(stagedTab(), ask), Now: sessionNow}, 60, h) {
				out = append(out, l.text())
			}
			got := strings.Join(out, "\n")
			if !strings.Contains(got, "Which colour?") || strings.Contains(got, "Passed at ") != want {
				t.Errorf("%d rows:\n%s", h, got)
			}
		}
	}
}

// The row has the word only where the whole name fits beside it, and what's
// clicked at the right doesn't move for it.
func TestTheRowSaysHowFarAlong(t *testing.T) {
	h := sessionWindow(t, "k", sessionTabs())
	row := func(w int) string {
		r := listRow{Kind: lrSession, Group: "sessions", Num: 2, Left: "5K1 Text box", Right: "◌2m 38%", Stage: "build"}
		return ansi.Strip(h.m.drawListRow(r, w, true, false, false))
	}
	if got := row(35); got != " 2 5K1 Text box       build ◌2m 38%" {
		t.Errorf("%q", got)
	}
	for w := 20; w < 45; w++ {
		got := row(w)
		if ansi.StringWidth(got) != w || !strings.HasSuffix(got, "◌2m 38%") {
			t.Errorf("%d wide: %q", w, got)
		}
		if strings.Contains(got, "build") && !strings.Contains(got, "5K1 Text box ") {
			t.Errorf("%d wide, the name is cut for it: %q", w, got)
		}
	}
}

// One that's blocked on a decision has stopped, and not because it's done.
func TestTheStateLineMarksADecision(t *testing.T) {
	blocked := protocol.TabInfo{Kind: "claude", State: "done", Attention: []protocol.Attention{{Source: decisionsPlugin, Text: "blocked on a decision"}}}
	if got := stateLine(theme.Default(), sessionFacts{Tab: blocked, Now: sessionNow}).text(); !strings.HasPrefix(got, "◆ ✓ finished") {
		t.Errorf("it says %q", got)
	}
	blocked.State = "working"
	if got := stateLine(theme.Default(), sessionFacts{Tab: blocked, Now: sessionNow}).text(); strings.Contains(got, "◆") {
		t.Errorf("at work it says %q", got)
	}
}
