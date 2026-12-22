package asks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain keeps the tests off A's live InOut and A's own files: their own
// config and state folders, no socket or tab, and a HOME of their own.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "inout-asks")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	os.Setenv("HOME", filepath.Join(dir, "home"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "asks.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Open()) != 0 || len(st.Earlier()) != 0 {
		t.Fatal("a new store has Asks")
	}
	one := Ask{Tab: "t1", Session: "s1", Question: "Where's the spec?", Cwd: "/w", AskedAt: 100, Open: true}
	two := Ask{Tab: "t2", Session: "s2", Question: "Did it merge?", Cwd: "/w", AskedAt: 200, Open: true}
	old := Ask{Session: "s0", Question: "Earlier", AskedAt: 50}
	for _, a := range []Ask{one, two, old} {
		if err := st.Add(a); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.Update("t1", func(a *Ask) { a.AnsweredAt, a.RepliedAt, a.Kept = 150, 150, true }); !ok || err != nil {
		t.Fatalf("update %v %v", ok, err)
	}
	if ok, _ := st.Update("t9", func(a *Ask) {}); ok {
		t.Fatal("updated an Ask that isn't there")
	}

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	open := again.Open()
	if len(open) != 2 || open[0].Tab != "t2" || open[1].Tab != "t1" {
		t.Fatalf("open, newest first: %+v", open)
	}
	got, ok := again.ByTab("t1")
	want := one
	want.AnsweredAt, want.RepliedAt, want.Kept = 150, 150, true
	if !ok || got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if e := again.Earlier(); len(e) != 1 || e[0] != old {
		t.Fatalf("earlier %+v", e)
	}

	// Reopening an earlier one by its session makes it open again.
	if ok, _ := again.UpdateSession("s0", func(a *Ask) { a.Tab, a.Open = "t3", true }); !ok {
		t.Fatal("no Ask with session s0")
	}
	if _, ok := again.ByTab("t3"); !ok || len(again.Earlier()) != 0 {
		t.Fatal("the reopened Ask isn't open")
	}

	// The file is the shape the Claude tab reads: {"asks":[...]} with
	// camelCase fields, and it was written through a rename (no temp file
	// left behind).
	b, _ := os.ReadFile(path)
	var raw struct {
		Asks []map[string]any `json:"asks"`
	}
	if err := json.Unmarshal(b, &raw); err != nil || len(raw.Asks) != 3 {
		t.Fatalf("asks.json %s (%v)", b, err)
	}
	for _, key := range []string{"tab", "session", "question", "cwd", "askedAt", "answeredAt", "repliedAt", "seenAt", "kept", "open"} {
		if _, ok := raw.Asks[0][key]; !ok {
			t.Errorf("asks.json has no %q: %s", key, b)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("the data folder has %v", entries)
	}
}

func TestStoreKeeps500(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asks.json")
	st, _ := Open(path)
	// The oldest is open: it stays, and the oldest earlier ones go.
	st.Add(Ask{Tab: "open", Session: "open", AskedAt: 1, Open: true})
	for i := range 520 {
		if err := st.Add(Ask{Session: fmt.Sprintf("s%d", i), AskedAt: int64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	again, _ := Open(path)
	earlier := again.Earlier()
	if n := len(earlier) + len(again.Open()); n != 500 {
		t.Fatalf("kept %d", n)
	}
	if _, ok := again.ByTab("open"); !ok {
		t.Fatal("an open Ask was dropped")
	}
	if earlier[0].Session != "s519" || earlier[len(earlier)-1].Session != "s21" {
		t.Fatalf("kept %s to %s", earlier[0].Session, earlier[len(earlier)-1].Session)
	}
}

const floattermAsks = `[{"asked_at":1796164565,"session_id":"150f683d-ace3","title":"Did the PRs merge?","cwd":"/w/cp"},
{"cwd":"/w/cc","session_id":"fb8c048f-c473","asked_at":1796079779,"title":"Byte budget?"},
{"session_id":"","title":"no session","asked_at":1},
"junk"]`

func TestImportOnce(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "floatterm-asks.json")
	os.WriteFile(src, []byte(floattermAsks), 0o644)
	st, _ := Open(filepath.Join(dir, "asks.json"))
	if err := Import(st, src); err != nil {
		t.Fatal(err)
	}
	earlier := st.Earlier()
	if len(earlier) != 2 {
		t.Fatalf("imported %+v", earlier)
	}
	want := Ask{Session: "150f683d-ace3", Question: "Did the PRs merge?", Cwd: "/w/cp", AskedAt: 1796164565}
	if earlier[0] != want || earlier[1].Session != "fb8c048f-c473" || earlier[1].Cwd != "/w/cc" {
		t.Fatalf("imported %+v", earlier)
	}
	// A second time, even after a new Ask, adds nothing.
	os.WriteFile(src, []byte(`[{"asked_at":5,"session_id":"new-one","title":"Later","cwd":"/w"}]`), 0o644)
	if err := Import(st, src); err != nil {
		t.Fatal(err)
	}
	again, _ := Open(filepath.Join(dir, "asks.json"))
	if err := Import(again, src); err != nil {
		t.Fatal(err)
	}
	if n := len(again.Earlier()); n != 2 {
		t.Fatalf("imported again: %d earlier", n)
	}
	if b, _ := os.ReadFile(src); !strings.Contains(string(b), "new-one") {
		t.Fatal("the floatterm's file changed")
	}
}

func TestImportLeavesFileAsItWas(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "floatterm-asks.json")
	os.WriteFile(src, []byte(floattermAsks), 0o644)
	info, _ := os.Stat(src)
	st, _ := Open(filepath.Join(dir, "asks.json"))
	Import(st, src)
	b, _ := os.ReadFile(src)
	after, _ := os.Stat(src)
	if string(b) != floattermAsks || !after.ModTime().Equal(info.ModTime()) {
		t.Fatal("the floatterm's file was written")
	}
}

func TestImportMissingFile(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(filepath.Join(dir, "asks.json"))
	for _, src := range []string{filepath.Join(dir, "none.json"), writeFile(t, dir, "bad.json", "{not json")} {
		if err := Import(st, src); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
	}
	if len(st.Earlier()) != 0 {
		t.Fatal("imported something from nothing")
	}
	// Nothing was there to read, so a later start still reads it once.
	src := writeFile(t, dir, "later.json", `[{"asked_at":5,"session_id":"s5","title":"Later","cwd":"/w"}]`)
	Import(st, src)
	if len(st.Earlier()) != 1 {
		t.Fatal("a file there later wasn't read")
	}
}

func writeFile(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPromptListsTabs(t *testing.T) {
	home := os.Getenv("HOME")
	tabs := []Tab{
		{ID: "a1", Number: 1, Name: "deploy\nwork", Cwd: home + "/w/deploy", Title: "Fix the deploy", Summary: "Deploys\n fail", Transcript: "/t/s1.jsonl"},
		{ID: "a2", Number: 2, Name: "shell", Cwd: "/srv"},
		{ID: "a3", Number: 3, Name: "Where's the spec?", Cwd: home + "/w", Ask: true, Title: "Spec"},
		{ID: "a4", Number: 4, Name: "Did it merge?", Cwd: home + "/w", Ask: true},
	}
	got := Prompt("Where is it?", &tabs[0], tabs, home+"/.claude/projects", home+"/.claude/decisions")
	want := strings.Join([]string{
		"You're running in a tab of InOut, A's terminal app. A opened you to help them find their way around their Claude sessions and their work: which session did what, where something is, whether something got done. Their question is your first prompt.",
		"A asked from tab 1 (deploy\nwork), in ~/w/deploy, which is the folder you're running in.",
		"The tabs open now, one per line: its number (Asks like you are A1, A2...), id, name, folder, and for a Claude tab the title and summary its notes give and its transcript.\n" +
			"1 | id: a1 | name: deploy work | folder: ~/w/deploy | title: Fix the deploy | summary: Deploys fail | transcript: /t/s1.jsonl\n" +
			"2 | id: a2 | name: shell | folder: /srv\n" +
			"A1 | id: a3 | name: Where's the spec? | folder: ~/w | title: Spec\n" +
			"A2 | id: a4 | name: Did it merge? | folder: ~/w",
		"Sessions that aren't open any more are the .jsonl transcripts under " + home + "/.claude/projects/, one folder per project folder.",
		"Decisions A has made or been asked for are under " + home + `/.claude/decisions/<repo>/d<n>.json, one JSON file each, with its title, group, scenario, options, answer (the option chosen, and any text A gave) and the session it came from (` + "`session`" + `, the id of a transcript above). When A asks something vague like "I made a decision about the size budget, what was it?", search them (rg over that folder) before anything else, and say which session it came from. Ignore folders whose name contains "replay": they're from test runs, not A's work.`,
		"Read transcripts, and use gh and git to check pull requests and branches, but change nothing: no edits, commits, pushes, comments or merges.",
		"When A asks to go to a tab, use InOut's `goto_tab` tool with the tab's id from the list above. Use the id, not the number: numbers change as tabs come and go.",
	}, "\n\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}

	// Asked from an Ask, with no decisions folder: its label is its A
	// number, and decisions aren't mentioned.
	got = Prompt("q", &tabs[3], tabs, "/p", "")
	if !strings.Contains(got, "A asked from tab A2 (Did it merge?), in ~/w,") || strings.Contains(got, "Decisions A has made") {
		t.Fatalf("got:\n%s", got)
	}
	if strings.Contains(got, "floatterm") || strings.Contains(got, "uid") {
		t.Fatalf("the floatterm's tools are still named:\n%s", got)
	}
	// Asked from nowhere known: no line about where from.
	if got = Prompt("q", nil, nil, "/p", ""); strings.Contains(got, "A asked from") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestTimeLeft(t *testing.T) {
	now := time.Unix(10_000, 0)
	answered := Ask{AnsweredAt: now.Unix() - 3600, Open: true}
	if left, ok := TimeLeft(answered, true, 4, now); !ok || left != 3*time.Hour {
		t.Fatalf("left %v %v", left, ok)
	}
	kept := answered
	kept.Kept = true
	if _, ok := TimeLeft(kept, true, 4, now); ok {
		t.Fatal("a kept Ask is counting down")
	}
	if _, ok := TimeLeft(answered, false, 4, now); ok {
		t.Fatal("an Ask that isn't done is counting down")
	}
	if _, ok := TimeLeft(Ask{Open: true}, true, 4, now); ok {
		t.Fatal("an Ask with no answer is counting down")
	}
	// Exactly at the limit its time is up.
	if left, ok := TimeLeft(answered, true, 1, now); !ok || left != 0 {
		t.Fatalf("at the limit: %v %v", left, ok)
	}
	if left, _ := TimeLeft(answered, true, 1, now.Add(time.Minute)); left != -time.Minute {
		t.Fatalf("past the limit: %v", left)
	}
}

func TestFormatLeft(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                               "under a minute",
		59 * time.Second:                "under a minute",
		time.Minute:                     "1m",
		44*time.Minute + time.Second:    "45m",
		45 * time.Minute:                "45m",
		time.Hour:                       "1h",
		time.Hour + 9*time.Minute + 1:   "1h 10m",
		4 * time.Hour:                   "4h",
		59*time.Minute + 30*time.Second: "1h",
	} {
		if got := FormatLeft(d); got != want {
			t.Errorf("FormatLeft(%v) = %q, want %q", d, got, want)
		}
	}
}

// A tab the window shows no number for is listed without one, and asked from
// without one.
func TestPromptLeavesOutNumberZero(t *testing.T) {
	h := Tab{ID: "h1", Name: "main Alpha", Cwd: "/srv"}
	got := Prompt("where?", &h, []Tab{h, {ID: "a1", Number: 1, Name: "api", Cwd: "/srv"}}, "/p", "")
	for _, want := range []string{"\nid: h1 | name: main Alpha", "\n1 | id: a1", "from tab (main Alpha)"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
