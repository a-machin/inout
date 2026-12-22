package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func tabNamed(id, name string) TabRecord {
	return TabRecord{ID: id, Name: name, Renamed: true, Kind: "shell", Cwd: "/tmp"}
}

func events(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for line := range strings.Lines(string(b)) {
		if line == "\n" {
			continue
		}
		_, rest, _ := strings.Cut(line, `"event":"`)
		ev, _, _ := strings.Cut(rest, `"`)
		_, rest, _ = strings.Cut(line, `"id":"`)
		id, _, _ := strings.Cut(rest, `"`)
		out = append(out, ev+" "+id)
	}
	return out
}

// A line goes in when a tab opens, changes in what reopening it needs, closes
// and is reopened; not for a program's name, its place or its Claude's notes.
func TestTabLogSaysWhatHappened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "tabs.jsonl")
	l := OpenTabLog(path)
	a, b := tabNamed("a", "one"), TabRecord{ID: "b", Name: "zsh", Kind: "shell", Cwd: "/tmp"}
	l.Saw([]TabRecord{a, b})
	a.Order, a.AgentNotes, b.Name = 4, &AgentNotes{Notes: []string{"x"}}, "git"
	l.Saw([]TabRecord{a, b})
	a.Name = "two"
	l.Saw([]TabRecord{a, b})
	for _, change := range []func(*TabRecord){
		func(r *TabRecord) { r.ProjectID = "p" }, func(r *TabRecord) { r.Role = "builder" },
		func(r *TabRecord) { r.Key = "1B" }, func(r *TabRecord) { r.Parent = "a" },
		func(r *TabRecord) { r.ClaudeSession = "s" }, func(r *TabRecord) { r.Cwd = "/" },
	} {
		change(&b)
		l.Saw([]TabRecord{a, b})
	}
	l.Closed(TabEntry{Record: b, Reason: "its program exited with status 1", After: "a"})
	l.Saw([]TabRecord{a, b}) // made before it closed
	l.Reopened(b, "c")
	l.Closed(TabEntry{Record: b}) // told late
	want := []string{"opened a", "opened b", "changed a", "changed b", "changed b", "changed b", "changed b", "changed b", "changed b",
		"closed b", "reopened b"}
	if got := events(t, path); !slices.Equal(got, want) {
		t.Fatalf("lines %v, want %v", got, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v", info.Mode(), err)
	}
	again := OpenTabLog(path)
	if e, ok := again.Get("b"); !ok || e.As != "c" || e.Record.Role != "builder" || e.After != "a" || again.Now("b") != "c" {
		t.Fatalf("read back %+v", e)
	}
}

// A broken line, and one half-written as the power went, are passed over, and
// what is added next is on a line of its own.
func TestTabLogReadsPastBrokenLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.jsonl")
	l := OpenTabLog(path)
	l.Closed(TabEntry{Record: tabNamed("a", "one")}, TabEntry{Record: tabNamed("b", "two")})
	b, _ := os.ReadFile(path)
	lines := strings.SplitAfter(string(b), "\n")
	broken := lines[0] + "not json\n\x00\x00\n{}\n" + lines[1] + lines[0][:40]
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	l = OpenTabLog(path)
	if got := len(l.List()); got != 2 {
		t.Fatalf("%d tabs read, want 2", got)
	}
	l.Closed(TabEntry{Record: tabNamed("c", "three")})
	if _, ok := OpenTabLog(path).Get("c"); !ok {
		t.Fatal("the line after the half-written one was lost")
	}
}

// Begin squares the record with tabs.json: a tab it never had is added, one
// it has open that isn't there is closed, and one it has closed that is there
// is open.
func TestTabLogBegin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.jsonl")
	l := OpenTabLog(path)
	l.Saw([]TabRecord{tabNamed("lost", "x")})
	l.Closed(TabEntry{Record: tabNamed("back", "y")})
	l.Begin([]TabRecord{tabNamed("back", "y"), tabNamed("new", "z")}, "missing")
	list := l.List()
	if len(list) != 1 || list[0].Record.ID != "lost" || list[0].Reason != "missing" {
		t.Fatalf("closed %+v", list)
	}
	for _, id := range []string{"back", "new"} {
		if e, _ := l.Get(id); e.Event != TabOpened {
			t.Fatalf("%s is %q", id, e.Event)
		}
	}
}

// Past its size the file is rewritten: the last line of every open tab and of
// every tab closed in the last 90 days stays, and older closed ones go.
func TestTabLogIsBounded(t *testing.T) {
	old := tabLogMax
	tabLogMax = 20_000
	t.Cleanup(func() { tabLogMax = old })
	path := filepath.Join(t.TempDir(), "tabs.jsonl")
	l := OpenTabLog(path)
	now := time.Now()
	day := func(n int) int64 { return now.AddDate(0, 0, -n).UnixMilli() }
	l.now = func() time.Time { return now.AddDate(0, 0, -200) }
	l.Saw([]TabRecord{tabNamed("open", "long open")})
	l.now = func() time.Time { return now }
	l.Closed(TabEntry{Record: tabNamed("ancient", "x"), At: day(91)}, TabEntry{Record: tabNamed("kept", "x"), At: day(89)})
	r := tabNamed("busy", "")
	for i := range 2000 {
		r.Name = fmt.Sprint("name ", i)
		l.Saw([]TabRecord{r})
	}
	if info, err := os.Stat(path); err != nil || info.Size() > 2*tabLogMax {
		t.Fatalf("%d bytes, %v", info.Size(), err)
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	l = OpenTabLog(path)
	if _, ok := l.Get("ancient"); ok {
		t.Error("a tab closed 91 days ago is still there")
	}
	for id, name := range map[string]string{"open": "long open", "kept": "x", "busy": "name 1999"} {
		if e, ok := l.Get(id); !ok || e.Record.Name != name {
			t.Errorf("%s: %+v, %v", id, e, ok)
		}
	}
}

// A write that fails is tried again with the next change, losing nothing.
func TestTabLogTriesAFailedWriteAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	l := OpenTabLog(filepath.Join(dir, "tabs.jsonl"))
	l.Closed(TabEntry{Record: tabNamed("a", "one")})
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	l.Closed(TabEntry{Record: tabNamed("b", "two")})
	if got := events(t, l.path); !slices.Equal(got, []string{"closed a", "closed b"}) {
		t.Fatalf("lines %v", got)
	}
}

// tabs.json is copied at each start and once a day; 14 days are kept, and the
// newest copy whatever its age.
func TestDatedCopies(t *testing.T) {
	dir := t.TempDir()
	path, copies := filepath.Join(dir, "tabs.json"), filepath.Join(dir, "copies")
	names := func() []string {
		var out []string
		files, _ := os.ReadDir(copies)
		for _, f := range files {
			out = append(out, f.Name())
		}
		return out
	}
	check := func(err error, want ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := names(); !slices.Equal(got, want) {
			t.Fatalf("copies %v, want %v", got, want)
		}
	}
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 22, 13, 40, 41, 0, time.Local)
	check(CopyAtStart(path, copies, at)) // no tabs.json yet
	write("one")
	const start, daily, second = "tabs-2026-12-22T134041.000.json", "tabs-2026-12-22.json", "tabs-2026-12-22T150000.000.json"
	check(CopyAtStart(path, copies, at), start)
	check(CopyAtStart(path, copies, at.Add(time.Minute)), start) // nothing changed
	write("two")
	check(CopyDaily(path, copies, at), daily, start)
	write("three")
	check(CopyDaily(path, copies, at.Add(time.Hour)), daily, start)
	check(CopyAtStart(path, copies, time.Date(2026, 12, 22, 15, 0, 0, 0, time.Local)), daily, start, second)
	if b, _ := os.ReadFile(filepath.Join(copies, daily)); string(b) != "two" {
		t.Fatalf("the day's copy is %q", b)
	}
	if info, _ := os.Stat(filepath.Join(copies, start)); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	for i, n := range []string{start, daily, second} {
		when := at.AddDate(0, 0, -20+i)
		if err := os.Chtimes(filepath.Join(copies, n), when, when); err != nil {
			t.Fatal(err)
		}
	}
	check(CopyAtStart(path, copies, at), daily, second) // the same as the newest: that and the one before stay
}

// A flush that fails is tried again, and a partial write is written again
// whole on a line of its own.
func TestTabLogFlushAndPartialWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.jsonl")
	was := syncFile
	t.Cleanup(func() { syncFile = was })
	syncs := 0
	syncFile = func(*os.File) error { syncs++; return os.ErrInvalid }
	l := OpenTabLog(path)
	a := tabNamed("a", "one")
	l.Saw([]TabRecord{a})
	syncFile = func(*os.File) error { syncs++; return nil }
	l.Saw([]TabRecord{a}) // nothing new, but not on disk yet
	l.Saw([]TabRecord{a})
	if syncs != 2 {
		t.Fatalf("%d flushes, want the failed one and one more", syncs)
	}
	// As a write that got part-way leaves it.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"at":1,"ev`)
	f.Close()
	l.torn = true
	l.Closed(TabEntry{Record: a})
	if e, _ := OpenTabLog(path).Get("a"); e.Event != TabClosed {
		t.Fatalf("read back %+v", e)
	}
}

// A tab whose Claude starts another conversation (/clear) or ends keeps the
// ones before it, through a restart and a rewrite of the file.
func TestTabLogKeepsEarlierConversations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tab-record.jsonl")
	l := OpenTabLog(path)
	at := time.UnixMilli(1_000)
	l.now = func() time.Time { at = at.Add(time.Second); return at }
	r := TabRecord{ID: "a", Kind: "claude", ClaudeSession: "s1", Title: "Certs"}
	l.Saw([]TabRecord{r})
	r.ClaudeSession = "s2"
	l.Saw([]TabRecord{r})
	r.Kind, r.ClaudeSession = "shell", ""
	l.Saw([]TabRecord{r})
	l.Closed(TabEntry{Record: r})
	check := func(when string, l *TabLog) {
		t.Helper()
		got := map[string]string{}
		for _, e := range l.Conversations() {
			got[e.Record.Conversation()] = e.Record.ID + " " + e.Event
		}
		if len(got) != 2 || got["s1"] != "a opened" || got["s2"] != "a changed" {
			t.Fatalf("%s: %v", when, got)
		}
		if e, _ := l.Get("a"); e.Event != TabClosed {
			t.Fatalf("%s: the tab's last entry is %+v", when, e)
		}
	}
	check("as it goes", l)
	l = OpenTabLog(path)
	check("read again", l)
	l.now = func() time.Time { return at }
	if err := l.compactLocked(); err != nil {
		t.Fatal(err)
	}
	check("shortened", l)
	check("shortened and read again", OpenTabLog(path))
}

// A conversation carried on in the tab it was reopened as is that tab's.
func TestTabLogConversationIsTheNewestTabs(t *testing.T) {
	l := OpenTabLog(filepath.Join(t.TempDir(), "tab-record.jsonl"))
	at := time.UnixMilli(1_000)
	l.now = func() time.Time { at = at.Add(time.Second); return at }
	a := TabRecord{ID: "a", Kind: "shell", Resume: "s1"}
	l.Closed(TabEntry{Record: a})
	b := TabRecord{ID: "b", Kind: "claude", ClaudeSession: "s1"}
	l.Reopened(a, "b", b)
	got := l.Conversations()
	if len(got) != 1 || got[0].Record.ID != "b" {
		t.Fatalf("%+v", got)
	}
}
