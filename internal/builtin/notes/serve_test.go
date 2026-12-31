package notes

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// testNow is the time lines and blocks are stamped with in these tests.
var testNow = time.Date(2026, 12, 5, 9, 7, 0, 0, time.Local)

// fakeTab is a tab as the fake host keeps it and tells Main of it.
type fakeTab struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Cwd     string   `json:"cwd"`
	Project string   `json:"project"`
	Session string   `json:"session"`
	Note    string   `json:"note"`
	Look    string   `json:"look"`
	Asked   string   `json:"asked"`
	Spaces  []string `json:"spaces"`
	Kind    string   `json:"kind"`
	Number  int      `json:"number"`
	State   string   `json:"state"`
	Group   string   `json:"group"`
	Shown   bool     `json:"shown"`
	Mine    bool     `json:"mine"`
}

// fakeCall is a request Main made of the host.
type fakeCall struct {
	Method string
	Params map[string]any
}

// fakeHost is InOut's end of Main's pipes: it answers Main's calls from
// its tabs and keeps every call, for a test to wait on.
type fakeHost struct {
	t  *testing.T
	in io.WriteCloser

	mu    sync.Mutex
	tabs  []fakeTab
	calls []fakeCall
	next  int
	logs  strings.Builder // what Main logged
	data  string          // the data folder Main was given

	sendFails bool     // tab/send answers with an error
	openFails bool     // tab/open answers with an error
	inputs    []string // the text fields' ids, in order

	shutdown func() // shuts Main down, once
}

// logged is what Main has logged so far.
func (h *fakeHost) logged() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.logs.String()
}

// logWriter is Main's stderr, kept in h.logs.
type logWriter struct{ h *fakeHost }

func (w logWriter) Write(b []byte) (int, error) {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	return w.h.logs.Write(b)
}

// startHost starts Main with tabs, and initializes it.
func startHost(t *testing.T, tabs ...fakeTab) *fakeHost {
	t.Helper()
	return startHostWith(t, map[string]any{}, tabs...)
}

// startHostWith starts Main with tabs, and initializes it with settings
// and a data folder of its own.
func startHostWith(t *testing.T, settings map[string]any, tabs ...fakeTab) *fakeHost {
	t.Helper()
	return startHostIn(t, dataDir(t), settings, tabs...)
}

// dataDir is a data folder for Main, short enough for the Ask's socket
// (macOS keeps a socket's path under 104 bytes).
func dataDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "nd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// startHostIn starts Main with tabs, and initializes it with settings and
// the data folder data. Without a claude setting, Claude's record runs a
// program that isn't there: never the real claude. Without floattermAsks,
// the floatterm's Asks are read from a file that isn't there: never A's.
func startHostIn(t *testing.T, data string, settings map[string]any, tabs ...fakeTab) *fakeHost {
	t.Helper()
	if _, ok := settings["claude"]; !ok {
		settings["claude"] = filepath.Join(t.TempDir(), "no-claude")
	}
	if _, ok := settings["floattermAsks"]; !ok {
		settings["floattermAsks"] = filepath.Join(t.TempDir(), "no-asks.json")
	}
	testDirs(t)
	old := clock
	clock = func() time.Time { return testNow }
	t.Cleanup(func() { clock = old })
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &fakeHost{t: t, in: inW, tabs: tabs, data: data}
	done := make(chan struct{})
	go func() {
		Main(inR, outW, logWriter{h})
		outW.Close()
		close(done)
	}()
	go h.serve(outR)
	var once sync.Once
	h.shutdown = func() {
		once.Do(func() {
			h.send(map[string]any{"jsonrpc": "2.0", "id": 999, "method": "shutdown"})
			inW.Close()
			<-done
		})
	}
	t.Cleanup(h.shutdown)
	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"api": 1, "plugin": "notes", "settings": settings, "dataDir": data}})
	return h
}

func (h *fakeHost) send(v any) {
	b, _ := json.Marshal(v)
	h.in.Write(append(b, '\n'))
}

// notify sends Main a notification.
func (h *fakeHost) notify(method string, params map[string]any) {
	h.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// serve answers Main's requests until its output ends.
func (h *fakeHost) serve(out io.Reader) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" {
			continue
		}
		result, err := h.answer(m.Method, m.Params)
		if len(m.ID) == 0 {
			continue
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result}
		if err != "" {
			code := -32002
			if m.Method == "tab/send" {
				code = codeRefused
			}
			reply = map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": code, "message": err}}
		}
		// From a goroutine of its own, so this loop keeps reading while
		// Main waits to take it.
		go h.send(reply)
	}
}

func (h *fakeHost) answer(method string, params map[string]any) (any, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, fakeCall{method, params})
	tab, _ := params["tab"].(string)
	find := func() int {
		return slices.IndexFunc(h.tabs, func(x fakeTab) bool { return x.ID == tab })
	}
	switch method {
	case "tabs/list":
		return slices.Clone(h.tabs), "" // encoded after the lock is let go
	case "tab/get":
		if i := find(); i >= 0 {
			return h.tabs[i], ""
		}
		return nil, "no tab " + tab
	case "tab/notes":
		i := find()
		if i < 0 {
			return nil, "no tab " + tab
		}
		if h.tabs[i].Note == "" {
			h.next++
			h.tabs[i].Note = fmt.Sprintf("20261205-n%03d", h.next)
		}
		path := notePath(h.tabs[i].Project, h.tabs[i].Note)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if _, err := os.Stat(path); err != nil {
			os.WriteFile(path, []byte("# "+h.tabs[i].Name+"\n"), 0o644)
		}
		return map[string]string{"path": path}, ""
	case "tab/update":
		if note, ok := params["note"].(string); ok {
			for j := range h.tabs {
				if h.tabs[j].ID != tab && note != "" && h.tabs[j].Note == note {
					h.tabs[j].Note = ""
				}
			}
			if i := find(); i >= 0 {
				h.tabs[i].Note = note
			}
		}
		return nil, ""
	case "tab/open":
		if h.openFails {
			return nil, "can't start claude"
		}
		h.next++
		id := fmt.Sprintf("new%d", h.next)
		after, _ := params["after"].(string)
		nt := fakeTab{ID: id, Kind: "claude", Mine: true, Session: fmt.Sprintf("session-%d", h.next)}
		nt.Name, _ = params["name"].(string)
		nt.Cwd, _ = params["cwd"].(string)
		nt.Group, _ = params["group"].(string)
		if resume, ok := params["resume"].(string); ok {
			nt.Session = resume
		}
		at := len(h.tabs)
		if i := slices.IndexFunc(h.tabs, func(x fakeTab) bool { return x.ID == after }); i >= 0 {
			nt.Project, at = h.tabs[i].Project, i+1
		}
		h.tabs = slices.Insert(h.tabs, at, nt)
		return map[string]string{"tab": id}, ""
	case "tab/close":
		i := find()
		if i < 0 {
			return nil, "no tab " + tab
		}
		h.tabs = slices.Delete(h.tabs, i, i+1)
		go h.notify("tab/closed", map[string]any{"id": tab})
		return nil, ""
	case "tab/send":
		if h.sendFails {
			return nil, "tab 3 has something typed and not sent"
		}
		return nil, ""
	case "input/show", "popup/show":
		h.next++
		key := strings.TrimSuffix(method, "/show")
		id := fmt.Sprintf("%s%d", key, h.next)
		if key == "input" {
			h.inputs = append(h.inputs, id)
		}
		return map[string]string{key: id}, ""
	}
	return nil, ""
}

// setTabs changes the host's tabs.
func (h *fakeHost) setTabs(fn func(tabs []fakeTab)) {
	h.mu.Lock()
	fn(h.tabs)
	h.mu.Unlock()
}

// addTab adds a tab the host didn't have when Main started.
func (h *fakeHost) addTab(t fakeTab) {
	h.mu.Lock()
	h.tabs = append(h.tabs, t)
	h.mu.Unlock()
}

// wait waits for a call of method that ok accepts, and returns it.
func (h *fakeHost) wait(what, method string, ok func(p map[string]any) bool) map[string]any {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		for _, c := range h.calls {
			if c.Method == method && (ok == nil || ok(c.Params)) {
				h.mu.Unlock()
				return c.Params
			}
		}
		h.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no %s (%s)", what, method)
	return nil
}

// count is how many calls of method ok accepts.
func (h *fakeHost) count(method string, ok func(p map[string]any) bool) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		if c.Method == method && (ok == nil || ok(c.Params)) {
			n++
		}
	}
	return n
}

// lastRows are the picker's rows in the latest list/set.
func (h *fakeHost) lastRows() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if c := h.calls[i]; c.Method == "list/set" && c.Params["list"] == "notes.picker" {
			var rows []map[string]any
			for _, r := range c.Params["rows"].([]any) {
				rows = append(rows, r.(map[string]any))
			}
			return rows
		}
	}
	return nil
}

// decorated says whether tab's slot was last set to text.
func (h *fakeHost) decorated(tab, slot string) (text, style string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		c := h.calls[i]
		if c.Method == "tab/decorate" && c.Params["tab"] == tab && c.Params["slot"] == slot {
			text, _ := c.Params["text"].(string)
			style, _ := c.Params["style"].(string)
			return text, style, true
		}
	}
	return "", "", false
}

// eventually waits for ok.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// notesDir is where Main looks for project's notes with a data folder that
// isn't in a state folder: in the project.
func notesDir(project string) string { return filepath.Join(project, ".nvim", "fterm", "notes") }

func notePath(project, id string) string {
	return filepath.Join(notesDir(project), id+".md")
}

// writeNote writes a note in project, changed at when.
func writeNote(t *testing.T, project, id, text string, when time.Time) string {
	t.Helper()
	path := notePath(project, id)
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(path, when, when)
	return path
}

func rowID(r map[string]any) string { s, _ := r["id"].(string); return s }

func TestPickerRows(t *testing.T) {
	one, two := t.TempDir(), t.TempDir()
	now := time.Now().Truncate(time.Second)
	writeNote(t, one, "20261201-aaaa", "# Older\n\nsomething\n", now.Add(-time.Hour))
	path := writeNote(t, one, "20261203-bbbb", "# Deploys\n\n- 09:00 a line\n", now)
	os.WriteFile(strings.TrimSuffix(path, ".md")+".claude.json", []byte(`{"title":"Fix the deploy","summary":"S"}`), 0o644)
	writeNote(t, one, "20261204-cccc", "# Only a heading\n", now)
	writeNote(t, two, "20261202-dddd", "# Elsewhere\n\ntext\n", now)

	h := startHost(t,
		fakeTab{ID: "t1", Name: "deploy work", Project: one, Note: "20261203-bbbb"},
		fakeTab{ID: "t2", Name: "other", Project: two},
		fakeTab{ID: "t3", Name: "same project", Project: one})
	h.wait("the picker's rows", "list/set", func(p map[string]any) bool { return p["list"] == "notes.picker" })
	rows := h.lastRows()
	if len(rows) != 3 {
		t.Fatalf("rows %v", rows)
	}
	byID := map[string]map[string]any{}
	var order []string
	for _, r := range rows {
		byID[rowID(r)] = r
		if r["project"] == one {
			order = append(order, r["text"].(string))
		}
	}
	if !slices.Equal(order, []string{"Deploys", "Older"}) {
		t.Fatalf("project one's rows, newest first: %v", order)
	}
	deploys := rows[slices.IndexFunc(rows, func(r map[string]any) bool { return r["text"] == "Deploys" })]
	if deploys["detail"] != "Fix the deploy · ● deploy work" || deploys["when"] != float64(now.Unix()) || deploys["project"] != one {
		t.Errorf("the attached note's row %v", deploys)
	}
	older := rows[slices.IndexFunc(rows, func(r map[string]any) bool { return r["text"] == "Older" })]
	if d, _ := older["detail"].(string); d != "" {
		t.Errorf("a note nobody has, with no record, has detail %q", d)
	}
	if i := slices.IndexFunc(rows, func(r map[string]any) bool { return r["text"] == "Elsewhere" }); i < 0 || rows[i]["project"] != two {
		t.Errorf("the other project's note %v", rows)
	}

	// A tab changing (here, t3 taking the note) refreshes the rows.
	h.setTabs(func(tabs []fakeTab) { tabs[0].Note, tabs[2].Note = "", "20261203-bbbb" })
	h.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t3"}})
	eventually(t, "the rows to follow the note", func() bool {
		for _, r := range h.lastRows() {
			if r["text"] == "Deploys" {
				return r["detail"] == "Fix the deploy · ● same project"
			}
		}
		return false
	})
}

func TestPickerAttachRefusedWhileOpen(t *testing.T) {
	one := t.TempDir()
	now := time.Now()
	writeNote(t, one, "20261201-aaaa", "# Mine\n\ntext\n", now)
	gone := writeNote(t, one, "20261202-bbbb", "# To delete\n\ntext\n", now.Add(-time.Minute))
	os.WriteFile(strings.TrimSuffix(gone, ".md")+".claude.json", []byte(`{}`), 0o644)
	h := startHost(t,
		fakeTab{ID: "t1", Name: "here", Project: one, Note: "20261201-aaaa", Spaces: []string{"notes.notes"}},
		fakeTab{ID: "t2", Name: "holder", Project: one, Note: "20261202-bbbb"})
	h.wait("the picker's rows", "list/set", nil)
	row := func(title string) string {
		for _, r := range h.lastRows() {
			if r["text"] == title {
				return rowID(r)
			}
		}
		t.Fatalf("no row %q", title)
		return ""
	}
	chosen := func(title, key string) {
		h.notify("list/chosen", map[string]any{"list": "notes.picker", "row": row(title), "key": key, "tab": "t1", "window": "w1"})
	}

	// t1's Notes tab from before is open: its note isn't swapped under nvim.
	chosen("To delete", "enter")
	h.wait("the refusal", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["text"] == "This session's note is still open in the old editor. It closes with the session."
	})
	if n := h.count("tab/update", nil); n != 0 {
		t.Fatalf("the note was swapped while open")
	}
	// Nor is its note deleted.
	chosen("Mine", "d")
	time.Sleep(50 * time.Millisecond)
	if n := h.count("strip/say", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["text"] == "That note is still open in the old editor. It closes with its session."
	}); n != 1 {
		t.Fatalf("deleting an open note wasn't refused (%d refusals)", n)
	}
	if h.count("popup/show", nil) != 0 {
		t.Fatal("asked to delete an open note")
	}

	// A row from another project (the list was open when the tab's
	// folder changed) attaches nothing.
	h.setTabs(func(tabs []fakeTab) { tabs[0].Spaces, tabs[0].Project = nil, t.TempDir() })
	chosen("To delete", "enter")
	time.Sleep(50 * time.Millisecond)
	if n := h.count("tab/update", nil); n != 0 {
		t.Fatal("a note from another project was attached")
	}
	h.setTabs(func(tabs []fakeTab) { tabs[0].Project = one })

	// Closed, Enter attaches it, off the tab that had it. Another of its
	// spaces being open doesn't stop it.
	h.setTabs(func(tabs []fakeTab) { tabs[0].Spaces = []string{"notes.other"} })
	chosen("To delete", "enter")
	h.wait("the note to move", "tab/update", func(p map[string]any) bool { return p["tab"] == "t1" && p["note"] == "20261202-bbbb" })

	// d asks first; n keeps it.
	chosen("To delete", "d")
	pop := h.wait("the question", "popup/show", nil)
	if pop["tab"] != "t1" || pop["title"] != "Delete the notes To delete?" {
		t.Fatalf("popup %v", pop)
	}
	choices, _ := json.Marshal(pop["choices"])
	if string(choices) != `[{"key":"y","label":"Delete them"},{"key":"n","label":"Keep them"}]` {
		t.Fatalf("choices %s", choices)
	}
	h.notify("popup/answered", map[string]any{"popup": "popup1", "choice": "n", "tab": "t1"})
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(gone); err != nil {
		t.Fatal("n deleted the note")
	}
	// y deletes it, and the tab that had it has none.
	chosen("To delete", "d")
	eventually(t, "the second question", func() bool { return h.count("popup/show", nil) == 2 })
	h.notify("popup/answered", map[string]any{"popup": "popup2", "choice": "y", "tab": "t1"})
	h.wait("the tab to lose its note", "tab/update", func(p map[string]any) bool { return p["tab"] == "t1" && p["note"] == "" })
	eventually(t, "the files to go", func() bool {
		_, err1 := os.Stat(gone)
		_, err2 := os.Stat(strings.TrimSuffix(gone, ".md") + ".claude.json")
		return os.IsNotExist(err1) && os.IsNotExist(err2)
	})
	eventually(t, "its row to go", func() bool {
		return !slices.ContainsFunc(h.lastRows(), func(r map[string]any) bool { return r["text"] == "To delete" })
	})
}

func TestSelectionAddsBlock(t *testing.T) {
	one := t.TempDir()
	path := writeNote(t, one, "20261201-aaaa", "# Build\n", time.Now())
	h := startHost(t, fakeTab{ID: "t1", Name: "build", Project: one, Note: "20261201-aaaa"})
	h.wait("the picker's rows", "list/set", nil)
	if text, _, _ := h.decorated("t1", "tab.badge"); text != "" {
		t.Fatal("a note with only its heading has a badge")
	}
	h.notify("command/run", map[string]any{"command": "notes.selection", "tab": "t1", "window": "w1", "text": "ok ```` done\n", "source": "go test"})
	h.wait("the strip", "strip/say", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["text"] == "Added to notes for build"
	})
	b, _ := os.ReadFile(path)
	if want := "# Build\n\n### 09:07 · go test\n`````\nok ```` done\n`````\n"; string(b) != want {
		t.Fatalf("got %q, want %q", b, want)
	}
	if h.count("tab/decorate", func(p map[string]any) bool { return p["slot"] == "strip" }) != 0 {
		t.Fatal("the line went in the strip's lasting slot")
	}
	// The note has something in it now: the badge, and a picker row.
	eventually(t, "the badge", func() bool {
		text, style, _ := h.decorated("t1", "tab.badge")
		return text == "✎" && style == "muted"
	})
	eventually(t, "the row", func() bool { return len(h.lastRows()) == 1 })
}

func TestBadgeWhenContent(t *testing.T) {
	one := t.TempDir()
	writeNote(t, one, "20261201-aaaa", "# Full\n\ntext\n", time.Now())
	writeNote(t, one, "20261201-bbbb", "# Empty\n", time.Now())
	h := startHost(t,
		fakeTab{ID: "t1", Name: "full", Project: one, Note: "20261201-aaaa"},
		fakeTab{ID: "t2", Name: "empty", Project: one, Note: "20261201-bbbb"},
		fakeTab{ID: "t3", Name: "none", Project: one})
	h.wait("t1's badge", "tab/decorate", func(p map[string]any) bool {
		return p["tab"] == "t1" && p["slot"] == "tab.badge" && p["text"] == "✎" && p["style"] == "muted"
	})
	if h.count("tab/decorate", func(p map[string]any) bool { return p["tab"] != "t1" }) != 0 {
		t.Fatal("a tab without notes in it has a badge")
	}

	// A line added to t3, which had no notes: its notes are made, and it
	// gets the badge.
	h.notify("command/run", map[string]any{"command": "notes.line", "tab": "t3", "window": "w1"})
	in := h.wait("the text field", "input/show", nil)
	if in["tab"] != "t3" || in["title"] != "Note for none" || in["text"] != "" || in["command"] != "notes.line" {
		t.Fatalf("input %v", in)
	}
	// Cancelled, nothing is written.
	h.notify("input/answered", map[string]any{"input": "input1", "text": "", "cancelled": true, "tab": "t3"})
	time.Sleep(50 * time.Millisecond)
	if h.count("tab/notes", nil) != 0 {
		t.Fatal("a cancelled line made notes")
	}
	h.notify("command/run", map[string]any{"command": "notes.line", "tab": "t3", "window": "w1"})
	eventually(t, "the second text field", func() bool { return h.count("input/show", nil) == 2 })
	h.notify("input/answered", map[string]any{"input": "input2", "text": "remember the flag", "cancelled": false, "tab": "t3"})
	eventually(t, "t3's badge", func() bool { text, _, _ := h.decorated("t3", "tab.badge"); return text == "✎" })
	var note string
	h.setTabs(func(tabs []fakeTab) { note = tabs[2].Note })
	b, _ := os.ReadFile(notePath(one, note))
	if want := "# none\n\n- 09:07 remember the flag\n"; string(b) != want {
		t.Fatalf("got %q, want %q", b, want)
	}

	// With the line given, as an agent gives it, no text field opens.
	h.notify("command/run", map[string]any{"command": "notes.line", "tab": "t3", "window": "", "text": "from an\nagent"})
	eventually(t, "the agent's line", func() bool {
		b, _ := os.ReadFile(notePath(one, note))
		return strings.HasSuffix(string(b), "- 09:07 from an agent\n")
	})
	if n := h.count("input/show", nil); n != 2 {
		t.Fatalf("%d text fields, want the 2 from before", n)
	}

	// Emptied by hand, the badge goes at the next refresh.
	os.WriteFile(notePath(one, "20261201-aaaa"), []byte("# Full\n"), 0o644)
	h.notify("tab/changed", map[string]any{"tab": map[string]any{"id": "t1"}})
	eventually(t, "t1's badge to clear", func() bool { text, _, _ := h.decorated("t1", "tab.badge"); return text == "" })
}
