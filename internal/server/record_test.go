package server

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

func TestReadRecord(t *testing.T) {
	long := "first line\n" + strings.Repeat("é", 300)
	body := `{"version":1,"session":"s1","title":"Text box","summary":` + jsonString(long) + `,
"now":{"text":"wiring vim keys","waitsOn":["d4"]},
"plan":[{"text":"a","status":"done","steps":[{"text":"x","status":"todo"}]},{"text":"b","status":"done"},
{"text":"c","status":"done","steps":[{"text":"y","status":"done"}]},{"text":"d","status":"active"},{"text":"e","status":"todo"}],
"links":[{"url":"https://github.com/o/r/pull/1","label":"PR 1","kind":"pr","state":"open","addedBy":"claude"},
{"url":"https://example.com/T-1","label":"T-1","kind":"ticket"}],
"updatedAt":"2026-12-15T10:42:00Z","updatedBy":"claude"}`
	path := filepath.Join(t.TempDir(), "session-s1.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := readRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Summary, "\n") || len([]rune(rec.Summary)) != 200 || !strings.HasSuffix(rec.Summary, "…") {
		t.Errorf("summary %q (%d runes)", rec.Summary, len([]rune(rec.Summary)))
	}
	want := time.Date(2026, 12, 15, 10, 42, 0, 0, time.UTC).Unix()
	links := []protocol.SessionLink{{URL: "https://github.com/o/r/pull/1", Label: "PR 1", Kind: "pr", State: "open"},
		{URL: "https://example.com/T-1", Label: "T-1", Kind: "ticket"}}
	if rec.Title != "Text box" || rec.Now != "wiring vim keys" || rec.PlanDone != 3 || rec.PlanTotal != 5 ||
		rec.UpdatedAt != want || !reflect.DeepEqual(rec.Links, links) {
		t.Errorf("record %+v", rec)
	}
}

// A record's plan gives its first 12 top-level items, in order, each cut to
// one line of 80 characters with its status kept; the counts cover them all.
func TestReadRecordPlanSteps(t *testing.T) {
	var items []string
	for i := 0; i < 14; i++ {
		status := []string{"done", "active", "todo"}[i%3]
		text := fmt.Sprintf("step %d", i)
		if i == 1 {
			text = "long\n" + strings.Repeat("x", 200)
		}
		items = append(items, fmt.Sprintf(`{"text":%s,"status":%q,"steps":[{"text":"sub","status":"todo"}]}`, jsonString(text), status))
	}
	path := filepath.Join(t.TempDir(), "session-s1.json")
	if err := os.WriteFile(path, []byte(`{"plan":[`+strings.Join(items, ",")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := readRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Plan) != 12 || rec.PlanTotal != 14 || rec.PlanDone != 5 {
		t.Fatalf("%d steps, total %d, done %d", len(rec.Plan), rec.PlanTotal, rec.PlanDone)
	}
	if got := rec.Plan[0]; got != (protocol.PlanStep{Text: "step 0", Status: "done"}) {
		t.Errorf("first step %+v", got)
	}
	if got := rec.Plan[1]; len([]rune(got.Text)) != 80 || strings.Contains(got.Text, "\n") || !strings.HasSuffix(got.Text, "…") || got.Status != "active" {
		t.Errorf("long step %+v (%d runes)", got, len([]rune(got.Text)))
	}
	if got := rec.Plan[11]; got != (protocol.PlanStep{Text: "step 11", Status: "todo"}) {
		t.Errorf("last step %+v", got)
	}
}

// jsonString quotes s for JSON.
func jsonString(s string) string {
	return `"` + strings.ReplaceAll(s, "\n", `\n`) + `"`
}

func TestReadRecordBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-s1.json")
	os.WriteFile(path, []byte(`{"title":"Text`), 0o600)
	if rec, err := readRecord(path); err == nil || rec != nil {
		t.Fatalf("truncated JSON gave %+v, %v", rec, err)
	}
}

func TestFindRecordUsesEnvDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", tmp)
	dir := filepath.Join(tmp, "repo-1234abcd")
	os.MkdirAll(dir, 0o700)
	file := filepath.Join(dir, "session-s1.json")
	os.WriteFile(file, []byte(`{}`), 0o600)
	if got := findRecord(decisionsDir(), "s1"); got != file {
		t.Errorf("found %q, want %q", got, file)
	}
	if got := findRecord(decisionsDir(), "s/../x"); got != "" {
		t.Errorf("a path in the id found %q", got)
	}
}

// A Claude tab's branch and session record reach the tabs message once
// refreshFacts has read them, and a record that can't be read leaves the
// last good one.
func TestFactsArriveOnTheTab(t *testing.T) {
	setup(t)
	decisions := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", decisions)
	repo := gitRepo(t, "b1")
	ts := newTabs(t)
	srv := newServer(ts, "")
	tab, err := ts.New("command", repo, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: repo})

	facts := func() protocol.TabInfo {
		for _, info := range srv.tabsMessage(ts.List()).Tabs {
			if info.ID == id {
				return info
			}
		}
		t.Fatal("tab missing")
		return protocol.TabInfo{}
	}
	file := filepath.Join(decisions, "repo-1234abcd", "session-s1.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"title":"Text box","now":{"text":"wiring vim keys"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ts.refreshFacts(id, true)
	info := facts()
	if info.Branch != "b1" || info.Record == nil || info.Record.Now != "wiring vim keys" {
		t.Fatalf("facts %q %+v", info.Branch, info.Record)
	}

	// A body that can't be read, with a newer mod time, leaves the last record.
	if err := os.WriteFile(file, []byte(`{"title":"Te`), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	os.Chtimes(file, later, later)
	ts.refreshFacts(id, true)
	if got := facts().Record; got == nil || got.Now != "wiring vim keys" {
		t.Fatalf("after a bad body %+v", got)
	}

	// A good rewrite is picked up.
	os.WriteFile(file, []byte(`{"now":{"text":"done"}}`), 0o600)
	later = later.Add(time.Minute)
	os.Chtimes(file, later, later)
	ts.refreshFacts(id, false)
	if got := facts().Record; got == nil || got.Now != "done" {
		t.Fatalf("after a rewrite %+v", got)
	}
}

// The decisions plugin's own tool call makes the tab look for its record
// at once, without waiting for the next refresh.
func TestDecisionsSessionHookReadsTheRecord(t *testing.T) {
	setup(t)
	decisions := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", decisions)
	ts := newTabs(t)
	tab, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	file := filepath.Join(decisions, "r-1", "session-s1.json")
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(`{"now":{"text":"on it"}}`), 0o600)
	mustTake(t, ts, id, pid, claude.Event{Name: "PostToolUse", SessionID: "s1", ToolName: "mcp__inout__decisions_session"})
	eventually(t, 5*time.Second, "the record to arrive", func() bool {
		s := ts.Get(id).Session
		return s != nil && s.Now == "on it"
	})
}

// A forced refresh asked for while another read is going is not lost: it
// is run again when that read ends.
func TestForcedFactsRefreshIsNotDropped(t *testing.T) {
	setup(t)
	decisions := t.TempDir()
	t.Setenv("INOUT_DECISIONS_DIR", decisions)
	ts := newTabs(t)
	tab, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1"})
	ts.refreshFacts(id, false) // searches now, finds nothing: the next search is 10 s away
	file := filepath.Join(decisions, "r-1", "session-s1.json")
	os.MkdirAll(filepath.Dir(file), 0o700)
	os.WriteFile(file, []byte(`{"now":{"text":"on it"}}`), 0o600)

	ts.mu.Lock()
	ts.tabs[id].factsBusy = true
	ts.mu.Unlock()
	ts.refreshFacts(id, true) // dropped, but remembered
	ts.mu.Lock()
	ts.tabs[id].factsBusy = false
	remembered := ts.tabs[id].factsForce
	ts.mu.Unlock()
	if !remembered {
		t.Fatal("the forced refresh wasn't remembered")
	}
	ts.refreshFacts(id, false) // ends, then runs the remembered one
	if s := ts.Get(id).Session; s == nil || s.Now != "on it" {
		t.Fatalf("record %+v", s)
	}
}

// A tab closed while its facts are being read doesn't crash the refresh,
// and the refresh puts nothing back for it.
func TestFactsRefreshSurvivesTheTabClosing(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	ts := newTabs(t)
	tab, err := ts.New("command", t.TempDir(), "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id := tab.Record.ID
	entered, release := make(chan struct{}), make(chan struct{})
	// The first read of the branch (the only tab's) is held.
	var held atomic.Bool
	factsPlace = func(cwd string) gitPlace {
		if held.CompareAndSwap(false, true) {
			close(entered)
			<-release
		}
		return gitPlaceOf(cwd)
	}
	t.Cleanup(func() { factsPlace = gitPlaceOf })

	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		ts.refreshFacts(id, true)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh never read the branch")
	}
	ts.Close(id)
	gone := func() bool {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		return ts.tabs[id] == nil
	}
	eventually(t, 5*time.Second, "the tab to close", gone)
	close(release)
	select {
	case p := <-done:
		if p != nil {
			// It may have panicked holding ts.mu, which cleaning up
			// takes: leave it unlocked either way.
			ts.mu.TryLock()
			ts.mu.Unlock()
			t.Fatalf("the refresh panicked when its tab closed: %v", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh never finished")
	}
	if !gone() || ts.Get(id) != nil {
		t.Fatal("the closed tab is back")
	}
}

// A tab's last prompt and when it was given reach the tabs message.
func TestTabsCarryTheLastPrompt(t *testing.T) {
	srv, ts, _, id, _ := notifyServer(t, false)
	pid := pidOf(ts, id)
	info := func() protocol.TabInfo {
		for _, i := range srv.tabsMessage(ts.List()).Tabs {
			if i.ID == id {
				return i
			}
		}
		t.Fatal("tab missing")
		return protocol.TabInfo{}
	}
	if got := info(); got.PromptAt != 0 || got.LastPrompt != "" {
		t.Fatalf("before a prompt: %+v", got)
	}
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: os.TempDir()})
	before := time.Now().Unix()
	mustTake(t, ts, id, pid, claude.Event{Name: "UserPromptSubmit", SessionID: "s1", Prompt: "ship it\nplease"})
	got := info()
	if got.ClaudeSession != "s1" {
		t.Errorf("session = %q", got.ClaudeSession)
	}
	if got.LastPrompt != "ship it" || got.PromptAt < before || got.PromptAt > time.Now().Unix() {
		t.Fatalf("after a prompt: %q at %d (from %d)", got.LastPrompt, got.PromptAt, before)
	}
}

func TestReadAuto(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := write("a.claude.json", `{"title":"T","summary":"S","now":"N","tasks":[{"name":"a","state":"done"},{"name":"b","state":"pending"}],"session":"s1","at":1797390000}`)
	rec, session, err := readAuto(p)
	if err != nil {
		t.Fatal(err)
	}
	want := &protocol.SessionRecord{Title: "T", Summary: "S", Now: "N", PlanDone: 1, PlanTotal: 2, UpdatedAt: 1797390000}
	if !reflect.DeepEqual(rec, want) || session != "s1" {
		t.Errorf("got %+v session %q, want %+v session s1", rec, session, want)
	}

	// With no at, the file's mod time says when.
	p = write("b.claude.json", `{"summary":"S"}`)
	mod := time.Unix(1797000000, 0)
	os.Chtimes(p, mod, mod)
	rec, session, err = readAuto(p)
	if err != nil || rec.UpdatedAt != 1797000000 || session != "" {
		t.Errorf("no at: %+v %q %v", rec, session, err)
	}

	// An Ask's card has its answer where a dossier has a summary.
	rec, _, err = readAuto(write("c.claude.json", `{"question":"q","answer":"Yes: done"}`))
	if err != nil || rec.Summary != "Yes: done" {
		t.Errorf("card: %+v %v", rec, err)
	}

	// Text is made safe, and a long summary is not cut.
	long := strings.Repeat("word ", 100)
	rec, _, err = readAuto(write("d.claude.json", `{"summary":"\u001b[31mred\u001b[0m\n`+long+`","now":"a\nb"}`))
	if err != nil || !strings.HasPrefix(rec.Summary, "red word") || strings.ContainsAny(rec.Summary, "\x1b\n") || len(rec.Summary) < 400 || rec.Now != "a b" {
		t.Errorf("clean: %+v %v", rec, err)
	}

	if _, _, err := readAuto(write("e.claude.json", `{`)); err == nil {
		t.Error("a broken file gave no error")
	}
	if _, _, err := readAuto(filepath.Join(dir, "missing.claude.json")); err == nil {
		t.Error("a missing file gave no error")
	}
}

// The tab shows the account InOut wrote for its note, for the session it is in
// now: a rewrite replaces it, a broken file leaves it, and one from another
// session, or a tab that has changed session, shows none.
func TestAutoFollowsTheTab(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	repo := gitRepo(t, "b1")
	ts := newTabs(t)
	srv := newServer(ts, "")
	tab, err := ts.New("command", repo, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: repo})
	ts.update(id, func(r *store.TabRecord) bool { r.NoteID, r.Repo = "20261215-ab12", repo; return true })

	auto := func() *protocol.SessionRecord {
		for _, info := range srv.tabsMessage(ts.List()).Tabs {
			if info.ID == id {
				return info.Auto
			}
		}
		t.Fatal("tab missing")
		return nil
	}
	file := filepath.Join(repo, ".nvim", "fterm", "notes", "20261215-ab12.claude.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now()
	put := func(body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		mtime = mtime.Add(time.Minute)
		os.Chtimes(file, mtime, mtime)
		ts.refreshFacts(id, false)
	}

	ts.refreshFacts(id, false)
	if got := auto(); got != nil {
		t.Fatalf("with no file %+v", got)
	}
	put(`{"summary":"first","session":"s1","at":5}`)
	if got := auto(); got == nil || got.Summary != "first" || got.UpdatedAt != 5 {
		t.Fatalf("after a write %+v", got)
	}
	put(`{"summary":"second","session":"s1","at":6}`)
	if got := auto(); got == nil || got.Summary != "second" {
		t.Fatalf("after a rewrite %+v", got)
	}
	put(`{"summ`)
	if got := auto(); got == nil || got.Summary != "second" {
		t.Fatalf("after a broken file %+v", got)
	}
	put(`{"summary":"old","session":"s0"}`)
	if got := auto(); got != nil {
		t.Fatalf("a file from another session %+v", got)
	}
	put(`{"summary":"third","session":"s1"}`)
	if got := auto(); got == nil || got.Summary != "third" {
		t.Fatalf("after a rewrite %+v", got)
	}

	// The tab starts a new session: the file is the same, and no longer its.
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s2", Cwd: repo})
	ts.refreshFacts(id, false)
	if got := auto(); got != nil {
		t.Fatalf("after a new session %+v", got)
	}

	// A file that doesn't say its session shows for any.
	put(`{"summary":"no session"}`)
	if got := auto(); got == nil || got.Summary != "no session" {
		t.Fatalf("with no session in the file %+v", got)
	}

	// Without its note the tab has none.
	ts.update(id, func(r *store.TabRecord) bool { r.NoteID = ""; return true })
	ts.refreshFacts(id, false)
	if got := auto(); got != nil {
		t.Fatalf("with no note %+v", got)
	}
}

// The file is read again only when its path or mod time changes.
func TestAutoIsReadOnlyWhenItChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "n.claude.json")
	os.WriteFile(file, []byte(`{"summary":"S"}`), 0o600)
	a := autoState{}.refresh(file)
	if a.rec == nil || a.rec.Summary != "S" {
		t.Fatalf("not read: %+v", a.rec)
	}
	// New content under the same mod time is not looked at.
	os.WriteFile(file, []byte(`{"summary":"other"}`), 0o600)
	os.Chtimes(file, a.mod, a.mod)
	if b := a.refresh(file); b.rec != a.rec {
		t.Errorf("read again with the same mod time: %+v", b.rec)
	}
	// A new mod time is.
	later := a.mod.Add(time.Minute)
	os.Chtimes(file, later, later)
	if b := a.refresh(file); b.rec == a.rec || b.rec.Summary != "other" {
		t.Errorf("not read after a change: %+v", b.rec)
	}
	// No path, or no file, is nothing.
	if b := a.refresh(""); b.rec != nil {
		t.Errorf("with no path: %+v", b.rec)
	}
	if b := a.refresh(file + "x"); b.rec != nil {
		t.Errorf("with no file: %+v", b.rec)
	}
}

func TestReadDetail(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := write("a.claude.json", `{"session":"s1",
	"tasks":[{"name":"one","state":"done","detail":"shipped"},{"name":"two","state":"in_progress","detail":"wiring"},
	{"name":"three","state":"pending"},{"name":"four","state":"blocked","detail":"waiting on review"}],
	"links":[{"title":"PR 9","url":"https://example.test/pull/9","note":"open"},
	{"title":"bad","url":"javascript:alert(1)","note":"x"},{"title":"file","url":"file:///etc/passwd"},
	{"title":"plain","url":"http://example.test/a"}],
	"decisions":["use A","use B"],"details":["a detail"]}`)
	got, err := readDetail(p, "s1")
	if err != nil {
		t.Fatal(err)
	}
	want := &protocol.RecordDetail{
		Plan: []protocol.PlanStep{
			{Text: "one", Status: "done", Note: "shipped"}, {Text: "two", Status: "active", Note: "wiring"},
			{Text: "three", Status: "todo"}, {Text: "four", Status: "blocked", Note: "waiting on review"},
		},
		Links: []protocol.SessionLink{
			{Label: "PR 9", URL: "https://example.test/pull/9", State: "open"},
			{Label: "plain", URL: "http://example.test/a"},
		},
		Decided: []string{"use A", "use B"},
		Details: []string{"a detail"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}

	// An Ask's card has a question.
	got, err = readDetail(write("b.claude.json", `{"question":"why?","answer":"because","follow_ups":["and\nthen?",""]}`), "s1")
	if err != nil || got == nil || got.Question != "why?" || !slices.Equal(got.FollowUps, []string{"and then?"}) {
		t.Errorf("card: %+v %v", got, err)
	}

	// Another session's file is nobody's here, and one that doesn't say is.
	if got, err := readDetail(p, "s2"); got != nil || err != nil {
		t.Errorf("another session's: %+v %v", got, err)
	}
	if got, _ := readDetail(write("c.claude.json", `{"decisions":["x"]}`), "s2"); got == nil || len(got.Decided) != 1 {
		t.Errorf("a file with no session: %+v", got)
	}

	// Every string is safe on one line.
	got, _ = readDetail(write("d.claude.json", `{"tasks":[{"name":"a\nb\u001b[31m!","state":"done","detail":"c\nd"}],
	"decisions":["\u001b[1mbold\u001b[0m\nx"],"details":["p\nq"],"question":"q\nr"}`), "s1")
	if got == nil || got.Plan[0].Text != "a b!" || got.Plan[0].Note != "c d" || got.Decided[0] != "bold x" || got.Details[0] != "p q" || got.Question != "q r" {
		t.Errorf("unsafe text: %+v", got)
	}

	// At most 30 of each list and 400 characters of each text.
	var tasks, decisions []string
	for i := range 40 {
		tasks = append(tasks, fmt.Sprintf(`{"name":"t%d","state":"pending"}`, i))
		decisions = append(decisions, fmt.Sprintf("%q", fmt.Sprint("d", i)))
	}
	long := strings.Repeat("w", 900)
	got, _ = readDetail(write("e.claude.json", `{"tasks":[`+strings.Join(tasks, ",")+`],"decisions":[`+strings.Join(decisions, ",")+`],"details":["`+long+`"],"question":"`+long+`"}`), "s1")
	if len(got.Plan) != 30 || len(got.Decided) != 30 || got.Plan[29].Text != "t29" {
		t.Errorf("lists of %d and %d", len(got.Plan), len(got.Decided))
	}
	if n := len([]rune(got.Details[0])); n != 400 || len([]rune(got.Question)) != 400 {
		t.Errorf("texts of %d and %d characters", n, len([]rune(got.Question)))
	}

	if _, err := readDetail(write("f.claude.json", `{`), "s1"); err == nil {
		t.Error("a broken file gave no error")
	}
	if _, err := readDetail(filepath.Join(dir, "missing.claude.json"), "s1"); err == nil {
		t.Error("a missing file gave no error")
	}
}

// A window that asks for a tab's record gets the answer with its ID and
// tab, no other window gets it, and a tab with no summary, or one that is
// broken, gets an answer with no detail.
func TestRecordAnswer(t *testing.T) {
	setup(t)
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	repo := gitRepo(t, "b2")
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	tab, err := ts.New("command", repo, "", []string{"sleep", "60"})
	if err != nil {
		t.Fatal(err)
	}
	id, pid := tab.Record.ID, tab.Term.ProgramPID()
	mustTake(t, ts, id, pid, claude.Event{Name: "SessionStart", SessionID: "s1", Cwd: repo})
	ts.update(id, func(r *store.TabRecord) bool { r.NoteID, r.Repo = "20261215-cd34", repo; return true })

	asker, other := pipeClient(t, srv), pipeClient(t, srv)
	asker.hello()
	other.hello()
	isRecord := func(m protocol.Message) bool { return m.Type == protocol.TypeRecord }

	// No file yet.
	asker.send(protocol.Message{Type: protocol.TypeRecord, ID: "r1", Tab: id})
	got := asker.next("an answer", isRecord)
	if got.ID != "r1" || got.Tab != id || got.Detail != nil {
		t.Fatalf("with no file %+v", got)
	}

	file := filepath.Join(repo, ".nvim", "fterm", "notes", "20261215-cd34.claude.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"session":"s1","decisions":["use A"],"tasks":[{"name":"x","state":"blocked","detail":"why"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	asker.send(protocol.Message{Type: protocol.TypeRecord, ID: "r2", Tab: id})
	got = asker.next("an answer", isRecord)
	if got.ID != "r2" || got.Tab != id || got.Detail == nil || len(got.Detail.Decided) != 1 || got.Detail.Plan[0].Note != "why" {
		t.Fatalf("with a file %+v", got)
	}
	other.none("another window's answer", 300*time.Millisecond, isRecord)

	// A file from another session, a broken one and an unknown tab have no detail.
	for _, body := range []string{`{"session":"s0","decisions":["x"]}`, `{`} {
		os.WriteFile(file, []byte(body), 0o600)
		asker.send(protocol.Message{Type: protocol.TypeRecord, ID: "r3", Tab: id})
		if got := asker.next("an answer", isRecord); got.ID != "r3" || got.Detail != nil {
			t.Errorf("for %s: %+v", body, got)
		}
	}
	asker.send(protocol.Message{Type: protocol.TypeRecord, ID: "r4", Tab: "nope"})
	if got := asker.next("an answer", isRecord); got.ID != "r4" || got.Tab != "nope" || got.Detail != nil {
		t.Errorf("for no tab: %+v", got)
	}
}

// A field of an odd type is left out, and the rest is still read.
func TestReadDetailOddFields(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.claude.json")
	body := `{"decisions":"not a list","tasks":[{"name":5,"state":"done"},{"name":"ok","state":"pending","detail":["x"]}],
	"links":{"a":1},"details":["kept",7],"question":42,"session":"s1"}`
	os.WriteFile(p, []byte(body), 0o600)
	got, err := readDetail(p, "s1")
	if err != nil || got == nil || len(got.Details) != 1 || got.Details[0] != "kept" || len(got.Decided) != 0 {
		t.Fatalf("odd fields: %+v %v", got, err)
	}
	found := false
	for _, s := range got.Plan {
		found = found || s.Text == "ok"
	}
	if !found {
		t.Errorf("the good task was lost: %+v", got.Plan)
	}
	// readAuto has the same tolerance.
	os.WriteFile(p, []byte(`{"summary":"S","now":["x"],"tasks":"no","at":"soon"}`), 0o600)
	rec, _, err := readAuto(p)
	if err != nil || rec == nil || rec.Summary != "S" || rec.Now != "" {
		t.Errorf("readAuto with odd fields: %+v %v", rec, err)
	}
}

// A window that asks again while a read runs starts no more reads: its
// newest ask waits, and replaces any older one waiting.
func TestRecordAsksOneAtATime(t *testing.T) {
	c := &client{recBusy: true}
	for i := range 20 {
		c.record(protocol.Message{Type: protocol.TypeRecord, ID: fmt.Sprint("r", i), Tab: "t"})
	}
	if c.recNext == nil || c.recNext.ID != "r19" || !c.recBusy {
		t.Fatalf("waiting: %+v", c.recNext)
	}
}

// Every text of a record is made safe, escape codes included.
func TestReadRecordStripsCodes(t *testing.T) {
	const red = `\u001b[31mred\u001b[0m text`
	body := `{"title":"` + red + `","summary":"` + red + `","now":{"text":"` + red + `"},
"plan":[{"text":"` + red + `","status":"todo"}],"links":[{"url":"https://example.com/a","label":"` + red + `","state":"` + red + `"}]}`
	path := filepath.Join(t.TempDir(), "session-s1.json")
	os.WriteFile(path, []byte(body), 0o600)
	rec, err := readRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	const want = "red text"
	if rec.Title != want || rec.Summary != want || rec.Now != want || rec.Plan[0].Text != want || rec.Links[0].Label != want || rec.Links[0].State != want {
		t.Errorf("not stripped: %+v %+v", rec, rec.Links)
	}
}
