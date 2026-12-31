package notes

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/asks"
)

// quickTicks has the closing check run every 20 ms.
func quickTicks(t *testing.T) {
	old := askTick
	askTick = 20 * time.Millisecond
	t.Cleanup(func() { askTick = old })
}

// storeIn writes Asks into data's asks.json before Main starts.
func storeIn(t *testing.T, data string, list ...asks.Ask) {
	t.Helper()
	st, err := asks.Open(filepath.Join(data, "asks.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if err := st.Add(a); err != nil {
			t.Fatal(err)
		}
	}
}

// stored is what data's asks.json says of the open Ask in tab.
func stored(t *testing.T, data, tab string) (asks.Ask, bool) {
	t.Helper()
	st, err := asks.Open(filepath.Join(data, "asks.json"))
	if err != nil {
		t.Fatal(err)
	}
	return st.ByTab(tab)
}

// askRows are the Asks list's rows in the latest list/set.
func (h *fakeHost) askRows() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if c := h.calls[i]; c.Method == "list/set" && c.Params["list"] == "notes.asks" {
			var rows []map[string]any
			for _, r := range c.Params["rows"].([]any) {
				rows = append(rows, r.(map[string]any))
			}
			return rows
		}
	}
	return nil
}

// ask runs notes.ask on tab and answers its text field with question.
func (h *fakeHost) ask(tab, question string) {
	h.t.Helper()
	n := h.count("input/show", nil)
	h.notify("command/run", map[string]any{"command": "notes.ask", "tab": tab, "window": "w1"})
	eventually(h.t, "the text field", func() bool { return h.count("input/show", nil) > n })
	in := h.lastCall("input/show")
	if in["title"] != "Ask a quick question" || in["text"] != "" || in["tab"] != tab || in["command"] != "notes.ask" {
		h.t.Fatalf("the text field %v", in)
	}
	h.notify("input/answered", map[string]any{"input": h.lastInput(), "text": question, "cancelled": false, "tab": tab, "ask": "w1/q"})
}

// lastAskList is the params of the latest list/set of the Asks list.
func (h *fakeHost) lastAskList() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if c := h.calls[i]; c.Method == "list/set" && c.Params["list"] == "notes.asks" {
			return c.Params
		}
	}
	return nil
}

// lastCall is the params of the latest call of method.
func (h *fakeHost) lastCall(method string) map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if h.calls[i].Method == method {
			return h.calls[i].Params
		}
	}
	return nil
}

// lastInput is the id the fake gave the latest text field.
func (h *fakeHost) lastInput() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inputs[len(h.inputs)-1]
}

func TestAskOpensClaudeTab(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".claude", "decisions"), 0o755)
	project := t.TempDir()
	h := startHost(t,
		fakeTab{ID: "t1", Number: 1, Name: "deploy", Cwd: project, Project: project, Kind: "shell"},
		fakeTab{ID: "t2", Number: 2, Name: "other", Cwd: "/srv", Kind: "shell"})
	h.wait("the picker's rows", "list/set", nil)

	question := "Where is the spec for the sign-in flow, and did it merge?"
	h.ask("t1", question)
	open := h.wait("the Ask's tab", "tab/open", nil)
	prompt := asks.Prompt(question, &asks.Tab{ID: "t1", Number: 1, Name: "deploy", Cwd: project},
		[]asks.Tab{{ID: "t1", Number: 1, Name: "deploy", Cwd: project}, {ID: "t2", Number: 2, Name: "other", Cwd: "/srv"}},
		filepath.Join(home, ".claude", "projects"), filepath.Join(home, ".claude", "decisions"))
	want := map[string]any{"kind": "claude", "cwd": project, "name": "Where is the spec for the sign", "prompt": question,
		"claude": map[string]any{"appendSystemPrompt": prompt,
			"addDirs": []any{filepath.Join(home, ".claude", "projects"), filepath.Join(home, ".claude", "decisions")}},
		"group": "Quick questions", "after": "t1", "first": true}
	got, _ := json.Marshal(open)
	wantJSON, _ := json.Marshal(want)
	if string(got) != string(wantJSON) {
		t.Fatalf("tab/open\n%s\nwant\n%s", got, wantJSON)
	}
	id := "new2" // input1 was the text field
	h.wait("first in the bar", "tab/update", func(p map[string]any) bool { return p["tab"] == id && p["position"] == float64(1) })
	h.wait("the window to go there", "tab/goto", func(p map[string]any) bool { return p["tab"] == id && p["ask"] == "w1/q" })
	a, ok := stored(t, h.data, id)
	if !ok || a.Question != question || a.Session != "session-2" || a.Cwd != project || a.AskedAt != testNow.Unix() || a.Kept || !a.Open {
		t.Fatalf("stored %+v %v", a, ok)
	}

	// Without a decisions folder, only the transcripts are added; a blank
	// or cancelled question opens nothing.
	os.RemoveAll(filepath.Join(home, ".claude", "decisions"))
	h.ask("t2", "  ")
	h.notify("command/run", map[string]any{"command": "notes.ask", "tab": "t2", "window": "w1"})
	eventually(t, "the text field", func() bool { return h.count("input/show", nil) == 3 })
	h.notify("input/answered", map[string]any{"input": h.lastInput(), "text": "typed then", "cancelled": true, "tab": "t2"})
	time.Sleep(50 * time.Millisecond)
	if n := h.count("tab/open", nil); n != 1 {
		t.Fatalf("a blank or cancelled question opened an Ask (%d)", n)
	}
	// A window that waits for the tab hears that there's none.
	for i, m := range []struct{ method, input, tab string }{{"input/answered", h.lastInput(), "t2"}, {"command/run", "", "nope"}} {
		ask := fmt.Sprintf("w1/none-%d", i)
		h.notify(m.method, map[string]any{"input": m.input, "command": "notes.ask", "text": "why?", "cancelled": false, "tab": m.tab, "ask": ask})
		h.wait("that no Ask comes", "tab/goto", func(p map[string]any) bool { return p["tab"] == "" && p["ask"] == ask })
	}
	h.ask("t2", "quick one")
	eventually(t, "the second Ask", func() bool { return h.count("tab/open", nil) == 2 })
	dirs, _ := json.Marshal(h.lastCall("tab/open")["claude"].(map[string]any)["addDirs"])
	if string(dirs) != `["`+filepath.Join(home, ".claude", "projects")+`"]` {
		t.Fatalf("addDirs %s", dirs)
	}
}

// The palette's typed row sends the question with notes.ask, so the Ask
// opens without the text field.
func TestAskFromThePalette(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	h := startHost(t, fakeTab{ID: "t1", Number: 1, Name: "deploy", Cwd: project, Project: project, Kind: "shell"})
	h.wait("the picker's rows", "list/set", nil)

	h.notify("command/run", map[string]any{"command": "notes.ask", "tab": "t1", "window": "w1", "text": "  where is the sign-in spec?  "})
	open := h.wait("the Ask's tab", "tab/open", nil)
	if open["prompt"] != "where is the sign-in spec?" || open["cwd"] != project {
		t.Fatalf("tab/open %v", open)
	}
	if n := h.count("input/show", nil); n != 0 {
		t.Fatalf("asked for the question again (%d text fields)", n)
	}
}

func TestAskUnreadBadge(t *testing.T) {
	data := dataDir(t)
	project := t.TempDir()
	storeIn(t, data, asks.Ask{Tab: "a1", Session: "s1", Question: "Q", AskedAt: 1, Open: true})
	h := startHostIn(t, data, map[string]any{},
		fakeTab{ID: "a1", Name: "Q", Cwd: project, Project: project, Kind: "claude", Mine: true, State: "done"},
		fakeTab{ID: "t1", Name: "else", Cwd: project, Project: project})
	h.wait("the picker's rows", "list/set", nil)

	h.stop("a1", project, "")
	eventually(t, "the unread badge", func() bool {
		text, style, _ := h.decorated("a1", "tab.badge")
		return text == "●" && style == "accent"
	})
	if a, _ := stored(t, data, "a1"); a.RepliedAt != testNow.Unix() || a.AnsweredAt != testNow.Unix() || a.SeenAt != 0 {
		t.Fatalf("stored %+v", a)
	}
	// Going to another tab leaves it; going to it reads it.
	h.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	time.Sleep(50 * time.Millisecond)
	if text, _, _ := h.decorated("a1", "tab.badge"); text != "●" {
		t.Fatal("the badge went when the window went elsewhere")
	}
	if note := h.lastAskList()["note"]; note != "1 new" {
		t.Fatalf("the Asks list's note %q", note)
	}
	h.notify("window/focus", map[string]any{"window": "w1", "tab": "a1"})
	eventually(t, "the badge to clear", func() bool { text, _, ok := h.decorated("a1", "tab.badge"); return ok && text == "" })
	eventually(t, "the note to clear", func() bool { return h.lastAskList()["note"] == "" })
	if a, _ := stored(t, data, "a1"); a.SeenAt != testNow.Unix() {
		t.Fatalf("stored %+v", a)
	}

	// An answer while a window is on it is read straight away.
	h.setTabs(func(tabs []fakeTab) { tabs[0].Shown = true })
	n := h.count("tab/decorate", func(p map[string]any) bool { return p["slot"] == "tab.badge" })
	h.stop("a1", project, "")
	time.Sleep(100 * time.Millisecond)
	if text, _, _ := h.decorated("a1", "tab.badge"); text != "" || h.count("tab/decorate", func(p map[string]any) bool { return p["slot"] == "tab.badge" }) != n {
		t.Fatal("an answer on screen showed as unread")
	}
}

func TestAskClosesAfterHours(t *testing.T) {
	quickTicks(t)
	data := dataDir(t)
	now := testNow.Unix()
	storeIn(t, data,
		asks.Ask{Tab: "due", Session: "s1", Question: "Due", AskedAt: 1, AnsweredAt: now - 2*3600, Open: true},
		asks.Ask{Tab: "atLimit", Session: "s2", Question: "At the limit", AskedAt: 2, AnsweredAt: now - 3600, Open: true},
		asks.Ask{Tab: "fresh", Session: "s3", Question: "Fresh", AskedAt: 3, AnsweredAt: now - 1800, Open: true},
		asks.Ask{Tab: "kept", Session: "s4", Question: "Kept", AskedAt: 4, AnsweredAt: now - 9*3600, Kept: true, Open: true},
		asks.Ask{Tab: "working", Session: "s5", Question: "Working", AskedAt: 5, AnsweredAt: now - 9*3600, Open: true},
		asks.Ask{Tab: "waiting", Session: "s6", Question: "Waiting", AskedAt: 6, AnsweredAt: now - 9*3600, Open: true},
		// Reopened, its Claude not yet heard from: no countdown until it's
		// done, as on its card.
		asks.Ask{Tab: "reopened", Session: "s7", Question: "Reopened", AskedAt: 7, AnsweredAt: now - 9*3600, Open: true})
	tab := func(id, state string) fakeTab { return fakeTab{ID: id, Kind: "claude", Mine: true, State: state} }
	h := startHostIn(t, data, map[string]any{"askHours": 1},
		tab("due", "done"), tab("atLimit", "done"), tab("fresh", "done"), tab("kept", "done"),
		tab("working", "working"), tab("waiting", "needs_you"), tab("reopened", ""))
	h.wait("the due Ask to close", "tab/close", func(p map[string]any) bool { return p["tab"] == "due" })
	h.wait("the Ask at its limit to close", "tab/close", func(p map[string]any) bool { return p["tab"] == "atLimit" })
	time.Sleep(100 * time.Millisecond)
	if n := h.count("tab/close", nil); n != 2 {
		t.Fatalf("closed %d", n)
	}
	for _, r := range h.askRows() {
		if r["id"] == "open/reopened" && strings.Contains(r["detail"].(string), "closes in") {
			t.Fatalf("a reopened Ask counts down before it's done: %v", r)
		}
	}
	// Closed, they're earlier Asks.
	eventually(t, "the closed Asks to be earlier ones", func() bool {
		_, due := stored(t, data, "due")
		_, limit := stored(t, data, "atLimit")
		return !due && !limit
	})
}

func TestAskNotClosedWhileShown(t *testing.T) {
	quickTicks(t)
	data := dataDir(t)
	old := testNow.Unix() - 9*3600
	storeIn(t, data,
		asks.Ask{Tab: "shown", Session: "s1", Question: "On screen", AskedAt: 1, AnsweredAt: old, Open: true},
		asks.Ask{Tab: "last", Session: "s2", Question: "Last gone to", AskedAt: 2, AnsweredAt: old, Open: true})
	h := startHostIn(t, data, map[string]any{},
		fakeTab{ID: "shown", Kind: "claude", Mine: true, State: "done", Shown: true},
		fakeTab{ID: "last", Kind: "claude", Mine: true, State: "done"})
	h.notify("window/focus", map[string]any{"window": "w1", "tab": "last"})
	time.Sleep(200 * time.Millisecond)
	if n := h.count("tab/close", nil); n != 0 {
		t.Fatalf("closed an Ask on screen (%d)", n)
	}
	// Once the window is elsewhere, its time is up.
	h.setTabs(func(tabs []fakeTab) { tabs[0].Shown = false })
	h.notify("window/focus", map[string]any{"window": "w1", "tab": "shown"})
	h.wait("the Ask left behind to close", "tab/close", func(p map[string]any) bool { return p["tab"] == "last" })
}

// InOut starts its plugins while it's still bringing tabs back. A tab that
// comes back later gets its label and its Ask then, rather than the Ask
// staying closed.
func TestATabBackAfterTheStart(t *testing.T) {
	data, project := dataDir(t), t.TempDir()
	path := writeNote(t, project, "20261201-aaaa", "# Note\n", time.Now())
	os.WriteFile(strings.TrimSuffix(path, ".md")+".claude.json", []byte(`{"mark":"review"}`), 0o644)
	storeIn(t, data, asks.Ask{Tab: "late", Session: "s1", Question: "Q", AskedAt: 1, AnsweredAt: testNow.Unix(), Open: true})
	h := startHostIn(t, data, map[string]any{}, fakeTab{ID: "t1", Kind: "shell"})
	h.wait("the rows", "list/set", nil)
	late := fakeTab{ID: "late", Kind: "claude", Mine: true, State: "done", Project: project, Note: "20261201-aaaa"}
	h.addTab(late)
	h.notify("tab/opened", map[string]any{"tab": late})
	eventually(t, "its label", func() bool { text, _, _ := h.decorated("late", "tab.label"); return text == "review" })
	eventually(t, "its Ask open again", func() bool { a, _ := stored(t, data, "late"); return a.Open })
}

func TestKeepToggles(t *testing.T) {
	data := dataDir(t)
	storeIn(t, data, asks.Ask{Tab: "a1", Session: "s1", Question: "Q", AskedAt: 1, AnsweredAt: 5, Open: true})
	h := startHostIn(t, data, map[string]any{"askHours": 2},
		fakeTab{ID: "a1", Kind: "claude", Mine: true, State: "done"},
		fakeTab{ID: "t1", Kind: "shell"})
	h.wait("the rows", "list/set", nil)
	keep := func(tab string) {
		h.notify("command/run", map[string]any{"command": "notes.keep", "tab": tab, "window": "w1"})
	}

	keep("a1")
	h.wait("kept", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "a1" && p["text"] == "Keeping this quick question open"
	})
	if a, _ := stored(t, data, "a1"); !a.Kept || a.AnsweredAt != 5 {
		t.Fatalf("stored %+v", a)
	}
	// Letting go restarts the clock.
	keep("a1")
	h.wait("let go", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "a1" && p["text"] == "This quick question closes in 2h"
	})
	if a, _ := stored(t, data, "a1"); a.Kept || a.AnsweredAt != testNow.Unix() {
		t.Fatalf("stored %+v", a)
	}
	// On a tab that isn't an Ask, nothing.
	keep("t1")
	time.Sleep(50 * time.Millisecond)
	if n := h.count("strip/say", nil); n != 2 {
		t.Fatalf("said %d", n)
	}
}

func TestAsksListRows(t *testing.T) {
	data := dataDir(t)
	project := t.TempDir()
	now := testNow.Unix()
	notes := filepath.Join(project, ".nvim", "fterm", "notes")
	os.MkdirAll(notes, 0o755)
	os.WriteFile(filepath.Join(notes, "20261205-aaaa.md"), []byte("# Q\n"), 0o644)
	os.WriteFile(filepath.Join(notes, "20261205-aaaa.claude.json"), []byte(`{"question":"Q","answer":"Yes: it merged\u001b[2J","follow_ups":[]}`), 0o644)
	storeIn(t, data,
		asks.Ask{Tab: "a1", Session: "s1", Question: "Did it\nmerge?", AskedAt: 30, AnsweredAt: now - 600, RepliedAt: 20, Open: true},
		asks.Ask{Tab: "a2", Session: "s2", Question: "Kept one", AskedAt: 20, AnsweredAt: 1, Kept: true, Open: true},
		asks.Ask{Session: "s3", Question: "Older", AskedAt: 10},
		asks.Ask{Session: "s4", Question: "Newer", AskedAt: 15})
	h := startHostIn(t, data, map[string]any{},
		fakeTab{ID: "a1", Kind: "claude", Mine: true, State: "done", Project: project, Note: "20261205-aaaa"},
		fakeTab{ID: "a2", Kind: "claude", Mine: true, State: "working"})
	eventually(t, "the Asks list's rows", func() bool { return len(h.askRows()) == 4 })
	type r struct {
		ID, Text, Detail, Style string
		When                    float64
		New                     bool
	}
	var got []r
	for _, row := range h.askRows() {
		s := func(k string) string { v, _ := row[k].(string); return v }
		isNew, _ := row["new"].(bool)
		got = append(got, r{s("id"), s("text"), s("detail"), s("style"), row["when"].(float64), isNew})
	}
	want := []r{
		// Unread new, so the whole row is in the text colour, and the
		// rest muted, as InOut's notifications list draws new and seen
		// entries.
		{"open/a1", "Did it merge?", "Yes: it merged · closes in 3h 50m", "", 0, true},
		{"open/a2", "Kept one", "kept", "muted", 0, false},
		{"earlier/s4", "Newer", "", "muted", 15, false},
		{"earlier/s3", "Older", "", "muted", 10, false},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows\n%+v\nwant\n%+v", got, want)
	}
	if note := h.lastAskList()["note"]; note != "1 new" {
		t.Fatalf("the title's note %q", note)
	}
	// The strip on the Ask shows its answer.
	text, style, _ := h.decorated("a1", "strip")
	if text != "Yes: it merged" || style != "done" {
		t.Fatalf("strip %q %q", text, style)
	}

	chosen := func(row, key string) {
		h.notify("list/chosen", map[string]any{"list": "notes.asks", "row": row, "key": key, "tab": "a2", "window": "w1", "ask": "w1/ask-2"})
	}
	chosen("open/a1", "enter")
	h.wait("the window to go to the Ask", "tab/goto", func(p map[string]any) bool { return p["tab"] == "a1" && p["ask"] == "w1/ask-2" })
	chosen("open/a1", "p")
	eventually(t, "a1 kept", func() bool { a, _ := stored(t, data, "a1"); return a.Kept })
	chosen("open/a1", "x")
	h.wait("a1 to close", "tab/close", func(p map[string]any) bool { return p["tab"] == "a1" })
	eventually(t, "a1's row to go", func() bool {
		return !slices.ContainsFunc(h.askRows(), func(r map[string]any) bool { return r["id"] == "open/a1" })
	})
}

func TestReopenEarlierAsk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	data := dataDir(t)
	cwd := t.TempDir()
	project := t.TempDir()
	storeIn(t, data, asks.Ask{Session: "3f2a9c1e-7b4d", Question: "Which branch had the fix for the sign-in?", Cwd: cwd, AskedAt: 10})
	h := startHostIn(t, data, map[string]any{},
		fakeTab{ID: "t1", Number: 1, Name: "here", Cwd: project, Project: project, Kind: "shell"})
	eventually(t, "the earlier row", func() bool { return len(h.askRows()) == 1 })
	h.notify("list/chosen", map[string]any{"list": "notes.asks", "row": "earlier/3f2a9c1e-7b4d", "key": "enter", "tab": "t1", "window": "w1", "ask": "w1/ask-1"})
	open := h.wait("the Ask's tab", "tab/open", nil)
	prompt := asks.Prompt("Which branch had the fix for the sign-in?", &asks.Tab{ID: "t1", Number: 1, Name: "here", Cwd: project},
		[]asks.Tab{{ID: "t1", Number: 1, Name: "here", Cwd: project}}, filepath.Join(home, ".claude", "projects"), "")
	want := map[string]any{"kind": "claude", "cwd": cwd, "name": "Which branch had the fix for t", "resume": "3f2a9c1e-7b4d",
		"claude": map[string]any{"appendSystemPrompt": prompt, "addDirs": []any{filepath.Join(home, ".claude", "projects")}},
		"group":  "Quick questions", "after": "t1", "first": true}
	got, _ := json.Marshal(open)
	wantJSON, _ := json.Marshal(want)
	if string(got) != string(wantJSON) {
		t.Fatalf("tab/open\n%s\nwant\n%s", got, wantJSON)
	}
	h.wait("first in the bar", "tab/update", func(p map[string]any) bool { return p["tab"] == "new1" && p["position"] == float64(1) })
	h.wait("the window to go there", "tab/goto", func(p map[string]any) bool { return p["tab"] == "new1" && p["ask"] == "w1/ask-1" })
	a, ok := stored(t, data, "new1")
	if !ok || a.Session != "3f2a9c1e-7b4d" || a.AnsweredAt != testNow.Unix() || a.AskedAt != 10 {
		t.Fatalf("stored %+v %v", a, ok)
	}
	eventually(t, "the row to be an open one", func() bool {
		rows := h.askRows()
		return len(rows) == 1 && rows[0]["id"] == "open/new1"
	})
	// Picked again before the window had the new rows: it's that tab. One that
	// can't open says so, as the window is waiting.
	pick := func(row, on, ask string) {
		h.notify("list/chosen", map[string]any{"list": "notes.asks", "row": row, "key": "enter", "tab": on, "window": "w1", "ask": ask})
	}
	pick("earlier/3f2a9c1e-7b4d", "t1", "w1/ask-2")
	h.wait("the tab it's in", "tab/goto", func(p map[string]any) bool { return p["tab"] == "new1" && p["ask"] == "w1/ask-2" })
	for i, row := range []string{"earlier/nobody", "open/nobody"} {
		ask := fmt.Sprintf("w1/none-%d", i)
		pick(row, "t1", ask)
		h.wait("that nothing came of "+row, "tab/goto", func(p map[string]any) bool { return p["tab"] == "" && p["ask"] == ask })
	}
}

// A question picked in an Ask's record comes as notes.ask with the record as
// its source, and is asked in that Ask, once it has finished answering.
func TestFollowUpOnlyWhenDone(t *testing.T) {
	data := dataDir(t)
	storeIn(t, data, asks.Ask{Tab: "a1", Session: "s1", Question: "Q", AskedAt: 1, Open: true})
	h := startHostIn(t, data, map[string]any{},
		fakeTab{ID: "a1", Kind: "claude", Mine: true, State: "working"},
		fakeTab{ID: "t1", Kind: "shell"})
	h.wait("the rows", "list/set", nil)
	followUp := func(tab, text string) {
		h.notify("command/run", map[string]any{"command": "notes.ask", "tab": tab, "window": "w1", "text": text, "source": "record"})
	}
	says := func(tab, text string) {
		t.Helper()
		h.wait("the strip", "strip/say", func(p map[string]any) bool { return p["tab"] == tab && p["text"] == text })
	}

	followUp("a1", "And the tests?")
	says("a1", "Claude hasn't finished answering this question yet")
	followUp("t1", "hello")
	says("t1", "This quick question has closed")
	if h.count("tab/send", nil) != 0 || h.count("tab/open", nil) != 0 {
		t.Fatal("typed into a tab that isn't a finished Ask, or opened another")
	}

	h.setTabs(func(tabs []fakeTab) { tabs[0].State = "done" })
	followUp("a1", "And the tests?")
	send := h.wait("the follow-up asked about", "tab/send", nil)
	if send["tab"] != "a1" || send["text"] != "And the tests?" || send["enter"] != true || send["as"] != "A quick question" {
		t.Fatalf("tab/send %v", send)
	}
	h.mu.Lock()
	h.sendFails = true
	h.mu.Unlock()
	followUp("a1", "again")
	says("a1", "Nothing was typed: tab 3 has something typed and not sent")
}

func TestAsksSurviveRestart(t *testing.T) {
	quickTicks(t)
	data := dataDir(t)
	project := t.TempDir()
	h := startHostIn(t, data, map[string]any{"askHours": 1},
		fakeTab{ID: "t1", Name: "here", Cwd: project, Project: project, Kind: "shell"})
	h.ask("t1", "First?")
	h.wait("the Ask", "tab/goto", nil)
	h.stop("new2", project, "")
	eventually(t, "the answer kept", func() bool { a, _ := stored(t, data, "new2"); return a.RepliedAt == testNow.Unix() })
	h.shutdown()

	// A new process, the Ask's tab still open and another Ask's gone: the
	// clock is the one kept, its badge comes back, and the gone one is an
	// earlier Ask.
	storeIn(t, data, asks.Ask{Tab: "gone", Session: "s9", Question: "Gone", AskedAt: 2, Open: true})
	again := startHostIn(t, data, map[string]any{"askHours": 1},
		fakeTab{ID: "t1", Name: "here", Cwd: project, Project: project, Kind: "shell"},
		fakeTab{ID: "new2", Name: "First?", Cwd: project, Project: project, Kind: "claude", Mine: true, State: "done"})
	eventually(t, "the badge back", func() bool { text, _, _ := again.decorated("new2", "tab.badge"); return text == "●" })
	eventually(t, "the rows", func() bool {
		rows := again.askRows()
		return len(rows) == 2 && rows[0]["detail"] == "closes in 1h" && rows[1]["id"] == "earlier/s9"
	})
	time.Sleep(100 * time.Millisecond)
	if again.count("tab/close", nil) != 0 {
		t.Fatal("the restart closed an Ask")
	}
	if a, _ := stored(t, data, "new2"); a.AnsweredAt != testNow.Unix() {
		t.Fatalf("the clock moved: %+v", a)
	}
}

// The floatterm's Asks are read once, from the floattermAsks setting's
// file, into the earlier ones.
func TestAsksImportedFromFloatterm(t *testing.T) {
	src := filepath.Join(t.TempDir(), "floatterm-asks.json")
	os.WriteFile(src, []byte(`[{"asked_at":7,"session_id":"abc-1","title":"From nvim","cwd":"/w"}]`), 0o644)
	h2 := startHostWith(t, map[string]any{"floattermAsks": src})
	eventually(t, "the imported row", func() bool {
		rows := h2.askRows()
		return len(rows) == 1 && rows[0]["text"] == "From nvim" && rows[0]["when"] == float64(7)
	})
	if b, _ := os.ReadFile(src); !strings.Contains(string(b), "From nvim") {
		t.Fatal("the floatterm's file changed")
	}
}

// A tab that can't be opened says so in the strip, rather than nothing
// happening after A typed the question.
func TestAskThatCantOpenSaysSo(t *testing.T) {
	h := startHost(t, fakeTab{ID: "t1", Name: "here", Cwd: t.TempDir(), Kind: "shell"})
	h.wait("the rows", "list/set", nil)
	h.mu.Lock()
	h.openFails = true
	h.mu.Unlock()
	h.ask("t1", "Where is it?")
	h.wait("the strip", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["text"] == "Couldn't open the quick question"
	})
	h.wait("the window to hear of it", "tab/goto", func(p map[string]any) bool { return p["tab"] == "" && p["ask"] == "w1/q" })
	if h.count("tab/goto", nil) != 1 {
		t.Fatal("went to an Ask that didn't open")
	}
}

func TestAnAsksNameHasNoPartOfAKey(t *testing.T) {
	const key = "aB3dE5fG7hJ9kL1mN2pQ4rS6tU8vW0xY1zA3bC5dE7fG9hJ2kL" // made up
	if got := nameOf(key + " what is this for?"); strings.Contains(got, key[:8]) {
		t.Errorf("part of a key: %q", got)
	}
}
