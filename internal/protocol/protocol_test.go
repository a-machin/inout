package protocol

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/side"
	uv "github.com/charmbracelet/ultraviolet"
)

func roundTrip(t *testing.T, m Message) Message {
	t.Helper()
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Send(m); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("not one line: %q", buf.String())
	}
	got, err := NewDecoder(&buf).Next()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRoundTripEveryType(t *testing.T) {
	key := KeyFrom(uv.Key{Code: 'n', Mod: uv.ModCtrl | uv.ModShift, Text: "N"})
	msgs := []Message{
		{Type: TypeHello, Version: Version},
		{Type: TypeShow, Shown: []ShownTab{{Tab: "a", Cols: 80, Rows: 24}, {Tab: "b", Cols: 40, Rows: 10}}, Focused: "a"},
		{Type: TypeKey, Tab: "a", Key: &key},
		{Type: TypePaste, Tab: "a", Text: "héllo\nworld"},
		{Type: TypeWheel, Tab: "a", Up: true, X: 3, Y: 4, Mod: 1},
		{Type: TypeMouse, Tab: "a", Mouse: &MouseEvent{X: 3, Y: 4, Button: 1, Kind: MousePress, Mod: 1}},
		{Type: TypeMouse, Tab: "a", Mouse: &MouseEvent{Kind: MouseMotion}},
		{Type: TypeScreen, Tab: "a", Rows: 1, Lines: map[int]string{0: "x"}, WantsMouse: true},
		{Type: TypeHistory, ID: "h1", Tab: "a", From: 10, Count: 50, Plain: true},
		{Type: TypeRewind, ID: "r1", Tab: "a", Rewind: &Rewind{Step: 7, By: -1, Ms: -10000}},
		{Type: TypeRewind, ID: "r1", Tab: "a", Rewind: &Rewind{Step: 6, Oldest: 1, Newest: 7, At: 1700000000000, Cols: 80, Rows: []string{"x", ""}}},
		{Type: TypeNew, Kind: "shell", Argv: []string{"zsh", "-l"}, Cwd: "/tmp", Name: "x"},
		{Type: TypeNew, ID: "f1", Kind: "shell", FloatShell: true, Project: "ab-616", Tab: "a"},
		{Type: TypeShell, Tab: "s", Project: "ab-616"},
		{Type: TypeTabs, Tabs: []TabInfo{{ID: "s", Name: "zsh", Kind: "shell", ProjectID: "ab-616", FloatShell: true}}},
		{Type: TypeNew, ID: "new-1", Kind: "agent", Agent: "codex"},
		{Type: TypeAgents, ID: "agents-1", Project: "ab-616"},
		{Type: TypeAgents, ID: "agents-2", Global: true},
		{Type: TypeAgents, ID: "agents-1", Agents: []AgentChoice{{ID: "claude", Name: "Claude", Default: true, Models: []AgentModel{{ID: "opus", Name: "Opus"}}},
			{ID: "codex", Name: "Codex", Why: "not installed"}}},
		{Type: TypeClose, Tab: "a"},
		{Type: TypeRename, Tab: "a", Name: "renamed"},
		{Type: TypeMove, Tab: "a", To: 2},
		{Type: TypeRestart},
		{Type: TypeShutdown},
		{Type: TypeWelcome, Version: Version},
		{Type: TypeTabs, Tabs: []TabInfo{{ID: "a", Name: "n", Kind: "shell", Cwd: "/", Running: true, Order: 1}}},
		{Type: TypeScreen, Tab: "a", Rows: 24, Lines: map[int]string{0: "\x1b[1mhi\x1b[m", 5: "x"}, Full: true,
			Cursor: &Cursor{X: 2, Y: 3, Hidden: true}, WantsWheel: true},
		{Type: TypeHistory, ID: "h1", Total: 100, Lines: map[int]string{10: "a", 11: "b"}},
		{Type: TypeHistory, ID: "h2", Total: 100, From: 7, PlainLines: []PlainLine{{Text: "a", Wrapped: true}, {Text: "b"}, {Text: ""}}},
		{Type: TypeScreen, Tab: "a", Rows: 2, Lines: map[int]string{0: "", 1: "x"}},
		{Type: TypeError, ID: "h1", Text: "no such tab"},
		{Type: TypeTabs, Project: "ab-616", Tabs: []TabInfo{{ID: "a", Name: "1B1 Expired sign-in", Kind: "claude",
			ProjectID: "ab-616", Role: "builder", RoleLabel: "Builder", RoleLine: "Builder: Opus, all tools", Key: "1B1", Title: "Expired sign-in", Depth: 2}},
			Projects: []ProjectInfo{{ID: "ab-616", Name: "AB-616 Sign-in", Ticket: "AB-616", Main: "m", Waiting: 2},
				{ID: "old", Name: "Old", Archived: true}}},
		{Type: TypeProject, Project: "ab-616"},
		{Type: TypeNext},
		{Type: TypePrevious},
		{Type: TypeGoToNumber, Index: 3},
		{Type: TypeMoveTab, Tab: "a", Project: "ab-616"},
		{Type: TypeNewProject, Name: "Tidy up"},
		{Type: TypeArchiveProject, Project: "ab-616"},
		{Type: TypeHarness, ID: "h3"},
		{Type: TypeHarness, ID: "h3", Tab: "h"},
		{Type: TypeSide, Tab: "a", Side: &side.View{Title: "Plan", Text: "# Plan\n", Format: side.Markdown,
			Rev: 1<<62 + 1, At: time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)}},
		{Type: TypeSideClose, Tab: "a", Title: "Plan"},
		{Type: TypeDevServer, Op: "dev-stop", Project: "ab-616", Name: "web@/src/tags"},
		{Type: TypeTabs, Tabs: []TabInfo{{ID: "a", Side: &SideInfo{Title: "Plan", Rev: 1<<62 + 1}}}},
	}
	for _, m := range msgs {
		if got := roundTrip(t, m); !reflect.DeepEqual(got, m) {
			t.Errorf("%s: got %+v want %+v", m.Type, got, m)
		}
	}
}

// The biggest side view fits in a line, whatever JSON and the cleaning make
// of its text: "<" is written as six bytes, and a tab becomes four spaces.
func TestBiggestSideViewFits(t *testing.T) {
	for _, char := range []string{"<", "\t"} {
		v, err := side.New("Plan", strings.Repeat(char, side.MaxText), side.Text, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := NewEncoder(&buf).Send(Message{Type: TypeSide, Tab: "a", Side: &v}); err != nil {
			t.Fatalf("%q: %v", char, err)
		}
		if buf.Len() >= MaxLine {
			t.Errorf("%q takes %d bytes, the most is %d", char, buf.Len(), MaxLine)
		}
	}
}

func TestEmptyShow(t *testing.T) {
	got := roundTrip(t, Message{Type: TypeShow, Shown: []ShownTab{}})
	if got.Type != TypeShow || len(got.Shown) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestSendRefusesOverlongLine(t *testing.T) {
	var buf bytes.Buffer
	err := NewEncoder(&buf).Send(Message{Type: TypePaste, Text: strings.Repeat("x", MaxLine)})
	if err != ErrTooLong || buf.Len() != 0 {
		t.Fatalf("err %v, wrote %d bytes", err, buf.Len())
	}
}

func TestKeyRoundTrip(t *testing.T) {
	for _, k := range []uv.Key{
		{Code: uv.KeyEnter, Mod: uv.ModShift},
		{Code: 'n', Mod: uv.ModCtrl | uv.ModShift, Text: "N", ShiftedCode: 'N', BaseCode: 'n'},
	} {
		if got := KeyFrom(k).UV(); got != k {
			t.Errorf("got %+v want %+v", got, k)
		}
		m := Message{Type: TypeKey, Tab: "a"}
		kk := KeyFrom(k)
		m.Key = &kk
		if got := roundTrip(t, m).Key.UV(); got != k {
			t.Errorf("over the wire: got %+v want %+v", got, k)
		}
	}
}

func TestLargeScreenLine(t *testing.T) {
	m := Message{Type: TypeScreen, Tab: "a", Lines: map[int]string{0: strings.Repeat("x", 1<<20)}}
	if got := roundTrip(t, m); len(got.Lines[0]) != 1<<20 {
		t.Fatalf("got %d bytes", len(got.Lines[0]))
	}
}

func TestDecoderStreamAndEOF(t *testing.T) {
	d := NewDecoder(strings.NewReader("{\"type\":\"restart\"}\n\n{\"type\":\"shutdown\"}\n"))
	for _, want := range []string{TypeRestart, TypeShutdown} {
		m, err := d.Next()
		if err != nil || m.Type != want {
			t.Fatalf("got %v %v want %s", m, err, want)
		}
	}
	if _, err := d.Next(); err != io.EOF {
		t.Fatalf("got %v want EOF", err)
	}
	if _, err := NewDecoder(strings.NewReader("nope\n")).Next(); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

func TestConcurrentSendKeepsLinesWhole(t *testing.T) {
	var buf bytes.Buffer
	e := NewEncoder(&buf)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Send(Message{Type: TypePaste, Tab: "a", Text: strings.Repeat("y", 5000)})
		}()
	}
	wg.Wait()
	d := NewDecoder(&buf)
	for i := 0; i < 50; i++ {
		if m, err := d.Next(); err != nil || len(m.Text) != 5000 {
			t.Fatalf("message %d: %v", i, err)
		}
	}
}

func TestRoundTripPluginMessages(t *testing.T) {
	msgs := []Message{
		{Type: TypeTabs, Tabs: []TabInfo{{ID: "a", Name: "n", Kind: "claude", Decorations: []Decoration{
			{Plugin: "tally", Slot: "tab.badge", Text: "#4", Style: "muted"},
			{Plugin: "tally", Slot: "strip", Text: "4 turns", Style: "accent"},
		}}}},
		{Type: TypeToast, Tab: "a", Name: "Tally", Text: "20 turns"},
		{Type: TypeToast, Name: "Tally", Text: "no tab"},
		{Type: TypePopup, ID: "p1", Tab: "a", Name: "Reset?", Text: "Start counting again", Open: true,
			Choices: []Choice{{Key: "y", Label: "Yes"}, {Key: "n", Label: "No"}}},
		{Type: TypePopup, ID: "p1", Tab: "a"},
		{Type: TypePopupAnswer, ID: "p1", Choice: "y"},
		{Type: TypePlugins, Plugins: &PluginsInfo{
			Commands: []PluginCommand{{ID: "tally.reset", Title: "Tally: reset", When: []string{"tab.claude"}, Plugin: "tally", PluginName: "Tally", Stopped: true},
				{ID: "tally.panel", Title: "Tally: panel", Panel: "tally", Plugin: "tally", PluginName: "Tally"}},
			Keys:   []PluginKey{{Key: "prefix T", Command: "tally.reset", When: []string{"tab.claude"}}},
			Panels: []PluginPanel{{ID: "tally", Title: "Tally", Width: "40%", Plugin: "tally", PluginName: "Tally", Tab: "p"}},
		}},
		{Type: TypeCommand, Name: "tally.reset", Tab: "a"},
		{Type: TypePanel, Name: "tally", Open: true, Focus: true, Tab: "p"},
		{Type: TypePanel, Name: "tally"},
	}
	for _, m := range msgs {
		if got := roundTrip(t, m); !reflect.DeepEqual(got, m) {
			t.Errorf("%s: got %+v want %+v", m.Type, got, m)
		}
	}
	var buf bytes.Buffer
	if err := NewEncoder(&buf).Send(Message{Type: TypeTabs, Tabs: []TabInfo{{ID: "a"}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "decorations") {
		t.Errorf("a tab with no decorations sent them: %s", buf.String())
	}
}

func TestFactsRoundTrip(t *testing.T) {
	in := Message{Type: TypeTabs, Tabs: []TabInfo{{ID: "t1", Branch: "main", Tool: "Edit a.go", Created: 5,
		Record: &SessionRecord{Title: "x", PlanDone: 1, PlanTotal: 3,
			Links: []SessionLink{{URL: "https://e/1", Kind: "pr", State: "open"}}}}},
		Projects: []ProjectInfo{{ID: "p", Repo: "/r", RepoSeen: []string{"/a", "/b"}, Working: 1,
			ForumLatest: &ForumPost{ID: "f"}, ForumNew: 2, LastTab: "t1"}}}
	if got := roundTrip(t, in); !reflect.DeepEqual(got, in) {
		t.Fatalf("got %+v", got)
	}
	if roundTrip(t, Message{Type: TypeForumSeen, Project: "p"}).Type != TypeForumSeen {
		t.Fatal("forum-seen lost")
	}
}
