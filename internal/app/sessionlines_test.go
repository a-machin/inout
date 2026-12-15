package app

import (
	"slices"
	"strings"
	"testing"
	"time"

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

// lineTexts is what blockLines draws for f at w, as plain text.
func lineTexts(f sessionFacts, w int) []string {
	var out []string
	for _, l := range blockLines(theme.Default(), f, w) {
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

func TestBlockLinesS05(t *testing.T) {
	got := lineTexts(sessionFacts{Tab: textBoxTab(), Badge: "◆ 1", Now: sessionNow}, 33)
	want := []string{
		"5K1 Text box · builder",
		"◌ working 2m · Edit pane/text.go",
		"Building the answer box in the",
		"decisions pane, with vim keys.",
		"Now: wiring vim keys into the box",
		"Plan ▰▰▰▱▱ 3 of 5",
		"Branch dr-textbox",
		"Context 38% · ◆ 1 decision",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBlockLinesVariants(t *testing.T) {
	bare := withTab(textBoxTab(), func(t *protocol.TabInfo) { t.Record = nil })
	if got := lineTexts(sessionFacts{Tab: bare, Now: sessionNow}, 33); !slices.Equal(got, []string{
		"5K1 Text box · builder", "◌ working 2m · Edit pane/text.go",
		"Asked: make the text box take vim", "keys", "Branch dr-textbox", "Context 38%",
	}) {
		t.Errorf("no record: %q", got)
	}
	shell := protocol.TabInfo{ID: "z", Name: "zsh", Kind: "shell", Cwd: "/home/me/inout", Branch: "main"}
	if got := lineTexts(sessionFacts{Tab: shell, Num: 3, Home: "/home/me", Now: sessionNow}, 33); !slices.Equal(got, []string{
		"3 zsh · shell", "~/inout", "Branch main",
	}) {
		t.Errorf("shell: %q", got)
	}
	links := withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Record.Links = []protocol.SessionLink{{URL: "https://a.test/1"}, {URL: "https://a.test/2"}}
	})
	if got := lineTexts(sessionFacts{Tab: links, Now: sessionNow}, 33); !slices.Contains(got, "Branch dr-textbox · 2 links") {
		t.Errorf("a record's links aren't counted on the Branch line: %q", got)
	}
	links.Branch = ""
	if got := lineTexts(sessionFacts{Tab: links, Now: sessionNow}, 33); !slices.Contains(got, "2 links") || strings.Contains(strings.Join(got, "\n"), "Branch") {
		t.Errorf("links outside git: %q", got)
	}
	empty := withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Branch, t.ContextUsed = "", 0
		t.Record = &protocol.SessionRecord{Title: "Text box"}
	})
	if got := lineTexts(sessionFacts{Tab: empty, Now: sessionNow}, 33); len(got) != 2 {
		t.Errorf("facts that are missing still draw a line: %q", got)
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
		for _, l := range blockLines(theme.Default(), sessionFacts{Tab: tab, Badge: badge, Now: sessionNow}, 20) {
			if w := ansi.StringWidth(l.render()); w > 20 {
				t.Errorf("%d wide: %q", w, l.text())
			}
		}
	}
	if got := wrap2(strings.Repeat("word ", 30), 20); len(got) != 2 || !strings.HasSuffix(got[1], "…") {
		t.Errorf("wrap2 = %q, want two lines, the second ending …", got)
	}
}

// A long link is cut, not the count after it.
func TestLongLinkKeepsCount(t *testing.T) {
	tab := withTab(textBoxTab(), func(t *protocol.TabInfo) {
		t.Record.Links = []protocol.SessionLink{{URL: "https://example.test/1", Label: "PR 412 Vim keys in the decisions answer box"}}
	})
	got := strings.Join(lineTexts(sessionFacts{Tab: tab, Pick: 2, Now: sessionNow}, 33), "\n")
	if !strings.Contains(got, "› PR 412 Vim") || !strings.Contains(got, "2 of 2") {
		t.Errorf("the block says:\n%s", got)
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
		if got := sessionName(c.tab); got != c.want {
			t.Errorf("%+v is called %q, want %q", []string{c.tab.Key, c.tab.Title, c.tab.Name}, got, c.want)
		}
	}
}
