package links

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/linkscan"
	pluginapi "github.com/AaronMachin/inout/internal/plugin"
)

// testNow is the time the plugin thinks it is in these tests.
var testNow = time.Date(2026, 12, 15, 9, 0, 0, 0, time.Local)

// testDirs keeps a test off A's live InOut: its own config and state
// folders, and no socket or tab to reach.
func testDirs(t *testing.T) {
	t.Helper()
	t.Setenv("INOUT_CONFIG_DIR", t.TempDir())
	t.Setenv("INOUT_STATE_DIR", t.TempDir())
	t.Setenv("INOUT_SOCKET", "")
	t.Setenv("INOUT_TAB_ID", "")
}

// fakeTab is a tab record as the fake host gives it.
type fakeTab struct {
	ID      string   `json:"id"`
	Cwd     string   `json:"cwd"`
	Session string   `json:"session"`
	Spaces  []string `json:"spaces"`
}

// fakeLink is one entry of tab/links.
type fakeLink struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
	Line int    `json:"line"`
	Row  int    `json:"row"`
}

// fakeCall is a request Main made of the host.
type fakeCall struct {
	Method string
	Params map[string]any
}

// fakeHost is InOut's end of Main's pipes: it answers tabs/list and
// tab/links from its fixtures and keeps every call.
type fakeHost struct {
	t      *testing.T
	in     io.WriteCloser
	claude string // the plugin's Claude projects folder, a temp dir
	data   string // the plugin's data folder

	mu        sync.Mutex
	tabs      []fakeTab
	links     map[string][]fakeLink // tab/links' answer, by tab
	calls     []fakeCall
	opened    [][]string // commands the plugin ran
	failStart error      // what starting a command returns, nil for it starting
	logs      strings.Builder

	shutdown func()
}

type logWriter struct{ h *fakeHost }

func (w logWriter) Write(b []byte) (int, error) {
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	return w.h.logs.Write(b)
}

// startHost starts the plugin on data, with tabs, and initializes it.
func startHost(t *testing.T, data string, links map[string][]fakeLink, tabs ...fakeTab) *fakeHost {
	t.Helper()
	testDirs(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	// Files are listed only when they exist: a tab given no folder gets
	// one holding threeLinks' file.
	tabs = slices.Clone(tabs)
	for i := range tabs {
		if tabs[i].Cwd == "" {
			tabs[i].Cwd = folderWith(t, "internal/app/app.go")
		}
	}
	h := &fakeHost{t: t, in: inW, tabs: tabs, links: links, data: data}
	p := newPlugin(logWriter{h})
	h.claude = t.TempDir()
	p.transcripts.reader = claude.NewReader(h.claude)
	// Each reading of the clock is a second on from the last, so links
	// seen in different refreshes have different times.
	var clockMu sync.Mutex
	tick := testNow
	p.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		tick = tick.Add(time.Second)
		return tick
	}
	p.start = func(name string, args ...string) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.opened = append(h.opened, append([]string{name}, args...))
		return h.failStart
	}
	done := make(chan struct{})
	go func() {
		p.serve(inR, outW)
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
	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"api": 1, "plugin": "links", "settings": map[string]any{}, "dataDir": data}})
	return h
}

func (h *fakeHost) send(v any) {
	b, _ := json.Marshal(v)
	h.in.Write(append(b, '\n'))
}

func (h *fakeHost) notify(method string, params map[string]any) {
	h.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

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
		result := h.answer(m.Method, m.Params)
		if len(m.ID) == 0 {
			continue
		}
		go h.send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}
}

func (h *fakeHost) answer(method string, params map[string]any) any {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, fakeCall{method, params})
	switch method {
	case "tabs/list":
		return slices.Clone(h.tabs)
	case "tab/links":
		tab, _ := params["tab"].(string)
		return map[string]any{"links": slices.Clone(h.links[tab])}
	}
	return nil
}

// setLinks changes tab/links' answer for tab.
func (h *fakeHost) setLinks(tab string, links []fakeLink) {
	h.mu.Lock()
	h.links[tab] = links
	h.mu.Unlock()
}

// sets is how many list/set calls there have been.
func (h *fakeHost) sets() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		if c.Method == "list/set" {
			n++
		}
	}
	return n
}

// rowsAfter waits for a list/set after the first n and returns its rows.
func (h *fakeHost) rowsAfter(n int) []map[string]any {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		seen := 0
		for _, c := range h.calls {
			if c.Method != "list/set" {
				continue
			}
			if seen++; seen > n {
				if c.Params["list"] != listID {
					h.t.Errorf("list/set on %v", c.Params["list"])
				}
				var rows []map[string]any
				for _, r := range c.Params["rows"].([]any) {
					rows = append(rows, r.(map[string]any))
				}
				h.mu.Unlock()
				return rows
			}
		}
		h.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no list/set after %d", n)
	return nil
}

// open drops the list on tab and waits for the rows it sends.
func (h *fakeHost) open(tab string) []map[string]any {
	h.t.Helper()
	n := h.sets()
	h.notify("list/opened", map[string]any{"list": listID, "tab": tab, "window": "w1"})
	return h.rowsAfter(n)
}

// choose picks row with key on tab and waits for the rows it sends.
func (h *fakeHost) choose(tab, row, key string) []map[string]any {
	h.t.Helper()
	n := h.sets()
	h.notify("list/chosen", map[string]any{"list": listID, "row": row, "key": key, "tab": tab, "window": "w1"})
	return h.rowsAfter(n)
}

func texts(rows []map[string]any) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r["text"].(string))
	}
	return out
}

// folderWith is a new folder holding empty files at the paths given.
func folderWith(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		path := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// waitCalls waits until the host has been called with method n times, and
// returns those calls.
func (h *fakeHost) waitCalls(method string, n int) []fakeCall {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		var got []fakeCall
		for _, c := range h.calls {
			if c.Method == method {
				got = append(got, c)
			}
		}
		h.mu.Unlock()
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("%d %s calls, want %d", len(got), method, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func threeLinks() []fakeLink {
	return []fakeLink{
		{Text: "https://github.com/o/r/pull/41", Kind: "pull request", Row: 3},
		{Text: "https://example.com/docs/page", Kind: "web", Row: 10},
		{Text: "internal/app/app.go", Kind: "file", Line: 12, Row: 20},
	}
}

func TestListOpenedSetsRows(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	rows := h.open("t1")
	want := []string{"internal/app/app.go:12", "example.com/docs/page", "o/r #41"}
	if got := texts(rows); !slices.Equal(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	details := []string{"file", "web", "pull request"}
	groups := []string{"files", "urls", "urls"}
	for i, r := range rows {
		if r["tab"] != "t1" || r["mark"] != "📌" || r["markStyle"] != "muted" || r["detail"] != details[i] || r["style"] != "" || r["group"] != groups[i] {
			t.Errorf("row %d %v", i, r)
		}
	}
	// Newer rows were seen later.
	if !(rows[0]["when"].(float64) >= rows[2]["when"].(float64)) {
		t.Errorf("when %v then %v", rows[0]["when"], rows[2]["when"])
	}
}

func TestRowsAreTabScoped(t *testing.T) {
	links := map[string][]fakeLink{
		"t1": threeLinks(),
		"t2": {{Text: "https://example.com/docs/page", Kind: "web", Row: 1}, {Text: "https://two.example/x", Kind: "web", Row: 2}},
	}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1"}, fakeTab{ID: "t2"})
	h.open("t1")
	rows := h.open("t2")
	if len(rows) != 5 {
		t.Fatalf("%d rows %v, want both tabs' 5", len(rows), texts(rows))
	}
	// The latest tab's rows come first.
	tabs := []string{"t2", "t2", "t1", "t1", "t1"}
	ids := map[string]bool{}
	for i, r := range rows {
		if r["tab"] != tabs[i] {
			t.Errorf("row %d (%s) on tab %v, want %s", i, r["text"], r["tab"], tabs[i])
		}
		id := r["id"].(string)
		if ids[id] {
			t.Errorf("row id %q twice", id)
		}
		ids[id] = true
	}
}

func TestPinKeyPinsToTop(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	rows := h.open("t1")
	oldest := rows[len(rows)-1]
	rows = h.choose("t1", oldest["id"].(string), "ctrl+p")
	if rows[0]["id"] != oldest["id"] || rows[0]["style"] != "accent" || rows[0]["markStyle"] != "" {
		t.Fatalf("first row after pinning %v", rows[0])
	}
	// p again unpins it, back to its place.
	rows = h.choose("t1", oldest["id"].(string), "ctrl+p")
	if last := rows[len(rows)-1]; last["id"] != oldest["id"] || last["style"] != "" || last["markStyle"] != "muted" {
		t.Fatalf("rows after unpinning %v", texts(rows))
	}
}

func TestEnterOpensWebLink(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	rows := h.open("t1")
	var web, file string
	for _, r := range rows {
		switch r["detail"] {
		case "pull request":
			web = r["id"].(string)
		case "file":
			file = r["id"].(string)
		}
	}
	h.notify("list/chosen", map[string]any{"list": listID, "row": file, "key": "enter", "tab": "t1", "window": "w1"})
	h.notify("list/chosen", map[string]any{"list": listID, "row": web, "key": "enter", "tab": "t1", "window": "w1"})
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		got := slices.Clone(h.opened)
		h.mu.Unlock()
		if len(got) > 0 {
			if len(got) != 1 || !slices.Equal(got[0], []string{opener, "https://github.com/o/r/pull/41"}) {
				t.Fatalf("ran %v", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("nothing opened")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOpenURLOnlyWeb(t *testing.T) {
	var ran []string
	p := newPlugin(io.Discard)
	p.c, _ = offlineClient()
	p.start = func(name string, args ...string) error { ran = append(ran, name); return nil }
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "-a Calculator", ""} {
		p.openURL(u)
	}
	if len(ran) != 0 {
		t.Fatalf("ran %v for links that aren't http(s)", ran)
	}
}

func TestPinSurvivesRestartAndScrollOut(t *testing.T) {
	data := t.TempDir()
	tab := fakeTab{ID: "t1", Session: "s1"}
	h := startHost(t, data, map[string][]fakeLink{"t1": threeLinks()}, tab)
	rows := h.open("t1")
	pr := rows[len(rows)-1]
	h.choose("t1", pr["id"].(string), "ctrl+p")
	h.shutdown()

	// After a restart the tab has a new id but the same session, and the
	// pull request has scrolled out.
	h = startHost(t, data, map[string][]fakeLink{"t9": {{Text: "https://new.example/a", Kind: "web", Row: 1}}}, fakeTab{ID: "t9", Session: "s1"})
	rows = h.open("t9")
	if got := texts(rows); !slices.Equal(got, []string{"o/r #41", "new.example/a"}) {
		t.Fatalf("rows %v", got)
	}
	if rows[0]["style"] != "accent" || rows[0]["markStyle"] != "" || rows[0]["detail"] != "pull request" || rows[0]["tab"] != "t9" {
		t.Fatalf("pinned row %v", rows[0])
	}
}

func TestClosedTabDropsRows(t *testing.T) {
	links := map[string][]fakeLink{"t1": threeLinks(), "t2": {{Text: "https://two.example/x", Kind: "web", Row: 2}}}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1"}, fakeTab{ID: "t2"})
	h.open("t1")
	h.open("t2")
	n := h.sets()
	h.notify("tab/closed", map[string]any{"id": "t1"})
	rows := h.rowsAfter(n)
	if got := texts(rows); !slices.Equal(got, []string{"two.example/x"}) {
		t.Fatalf("rows after closing t1 %v", got)
	}
}

func TestSeenKeptAcrossRefreshes(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	h.open("t1")
	// The pull request appears again at the bottom: it's still known, so
	// it keeps its place rather than jumping to the top.
	h.setLinks("t1", append(threeLinks()[1:], fakeLink{Text: "https://github.com/o/r/pull/41", Kind: "pull request", Row: 30}, fakeLink{Text: "https://fresh.example/", Kind: "web", Row: 31}))
	rows := h.open("t1")
	if got := texts(rows); got[0] != "fresh.example" || got[len(got)-1] != "o/r #41" {
		t.Fatalf("rows %v", got)
	}
}

func TestPrefixLKeyDeclared(t *testing.T) {
	testDirs(t)
	t.Setenv("INOUT_BIN", "/opt/inout")
	b, ok := pluginapi.FindBuiltin("links")
	if !ok || b.Main == nil {
		t.Fatalf("links isn't registered: %+v", b)
	}
	m, err := pluginapi.BuiltinManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "links" || m.Name != "Links" || !slices.Equal(m.Activation, []string{"startup"}) {
		t.Fatalf("manifest %s %q activation %v", m.ID, m.Name, m.Activation)
	}
	if !slices.Equal(m.Permissions, []string{"tabs.read", "tabs.read-screen", "ui.notify"}) {
		t.Errorf("permissions %v", m.Permissions)
	}
	found := false
	for _, k := range m.Keys {
		if k.Key == "prefix l" && k.Command == "links.show" && k.Group == "Session" && k.Label == "links" {
			found = true
		}
	}
	if !found {
		t.Errorf("no prefix l key, links under Session: %+v", m.Keys)
	}
	if len(m.Lists) != 1 || m.Lists[0].ID != listID || m.Lists[0].MarkKey != "ctrl+p" || !m.Lists[0].Filter ||
		len(m.Lists[0].Groups) != 2 || m.Lists[0].Groups[0] != (pluginapi.ListGroup{ID: "urls", Label: "URLs"}) || m.Lists[0].Groups[1] != (pluginapi.ListGroup{ID: "files", Label: "Files"}) {
		t.Errorf("lists %+v", m.Lists)
	}
}

// transcript gives session a Claude transcript in the host's Claude
// projects folder, each link in text said at its time.
func (h *fakeHost) transcript(session string, said map[string]time.Time) {
	h.t.Helper()
	dir := filepath.Join(h.claude, "-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	var body string
	for text, at := range said {
		body += fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`+"\n", at.UTC().Format(time.RFC3339Nano), text)
	}
	if err := os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(body), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func TestRefreshMergesTranscript(t *testing.T) {
	links := map[string][]fakeLink{"t1": {
		{Text: "https://later.example/", Kind: "web", Row: 1},
		{Text: "https://github.com/o/r/pull/41", Kind: "pull request", Row: 2},
		{Text: "https://both.example/", Kind: "web", Row: 3},
	}}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1", Session: "s1"})
	h.transcript("s1", map[string]time.Time{
		"https://old.example/a":   testNow.Add(-2 * time.Hour),
		"https://newer.example/b": testNow.Add(-time.Hour),
		// On screen too, but the transcript says when it was first seen.
		"https://both.example/": testNow.Add(-3 * time.Hour),
		// Said later than the scrollback's now, so this time wins.
		"https://later.example/": testNow.Add(time.Hour),
	})
	rows := h.open("t1")
	want := []string{"later.example", "o/r #41", "newer.example/b", "old.example/a", "both.example"}
	if got := texts(rows); !slices.Equal(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	if rows[0]["when"].(float64) != float64(testNow.Add(time.Hour).Unix()) || rows[2]["when"].(float64) != float64(testNow.Add(-time.Hour).Unix()) {
		t.Errorf("when %v and %v", rows[0]["when"], rows[2]["when"])
	}
	if rows[2]["id"] != "t1 https://newer.example/b" || rows[2]["tab"] != "t1" {
		t.Errorf("transcript row %v", rows[2])
	}
}

func TestNewPRInToolResultAboveOlderScreenLinks(t *testing.T) {
	// Older links are on screen and in the transcript; the pull request
	// gh pr create printed a minute ago is only in a collapsed tool result.
	links := map[string][]fakeLink{"t1": {
		{Text: "https://docs.example/a", Kind: "web", Row: 1},
		{Text: "https://docs.example/b", Kind: "web", Row: 2},
	}}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1", Session: "s1"})
	dir := filepath.Join(h.claude, "-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	at := func(d time.Duration) string { return testNow.Add(d).UTC().Format(time.RFC3339) }
	body := `{"type":"assistant","timestamp":"` + at(-time.Hour) + `","message":{"role":"assistant","content":[{"type":"text","text":"See https://docs.example/a"}]}}` + "\n" +
		`{"type":"assistant","timestamp":"` + at(-30*time.Minute) + `","message":{"role":"assistant","content":[{"type":"text","text":"and https://docs.example/b"}]}}` + "\n" +
		`{"type":"assistant","timestamp":"` + at(-time.Minute-time.Second) + `","message":{"role":"assistant","content":[{"type":"tool_use","id":"x","name":"Bash","input":{"command":"gh pr create --fill"}}]}}` + "\n" +
		`{"type":"user","timestamp":"` + at(-time.Minute) + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"https://github.com/o/r/pull/7\n"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{"o/r #7", "docs.example/b", "docs.example/a"}
	if got := texts(h.open("t1")); !slices.Equal(got, want) {
		t.Fatalf("rows on first open %v, want %v", got, want)
	}
}

func TestMissingLinkKeepsSeen(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	h.open("t1")
	// The screen is cleared and redrawn: for a moment only one link shows.
	h.setLinks("t1", threeLinks()[1:2])
	if got := texts(h.open("t1")); !slices.Equal(got, []string{"example.com/docs/page"}) {
		t.Fatalf("rows while cleared %v", got)
	}
	// Redrawn with a new link: the old ones come back in their places
	// rather than as new, so only the new one is at the top.
	h.setLinks("t1", append(threeLinks(), fakeLink{Text: "https://fresh.example/", Kind: "web", Row: 31}))
	want := []string{"fresh.example", "internal/app/app.go:12", "example.com/docs/page", "o/r #41"}
	if got := texts(h.open("t1")); !slices.Equal(got, want) {
		t.Fatalf("rows after the redraw %v, want %v", got, want)
	}
}

func TestUndatedTranscriptLinkKeepsOtherTimes(t *testing.T) {
	now := testNow.Add(time.Hour)
	old := map[string]entry{"https://known.example/": {Text: "https://known.example/", Kind: "web", Seen: testNow}}
	said := []entry{
		{Text: "https://known.example/", Kind: "web"},
		{Text: "https://screen.example/", Kind: "web"},
		{Text: "https://only.example/", Kind: "web"},
	}
	found := []linkscan.Link{{Text: "https://screen.example/", Kind: "web"}, {Text: "https://other.example/", Kind: "web"}}
	present, _ := seenNow(old, found, said, now)
	want := map[string]time.Time{
		"https://known.example/":  testNow,                    // known before: keeps its time
		"https://screen.example/": now.Add(-time.Millisecond), // on screen: the scrollback's time
		"https://other.example/":  now,
		"https://only.example/":   now, // only in the transcript: seen now
	}
	if len(present) != len(want) {
		t.Fatalf("present %+v", present)
	}
	for _, e := range present {
		if !e.Seen.Equal(want[e.id()]) {
			t.Errorf("%s seen %s, want %s", e.id(), e.Seen, want[e.id()])
		}
	}
}

func TestRememberedBounded(t *testing.T) {
	old := map[string]entry{}
	for i := range maxRemembered + 10 {
		e := entry{Text: fmt.Sprintf("https://x.example/%d", i), Kind: "web", Seen: testNow.Add(time.Duration(i) * time.Second)}
		old[e.id()] = e
	}
	// The oldest link is still on screen, so it's kept even though it's oldest.
	present, remembered := seenNow(old, []linkscan.Link{{Text: "https://x.example/0", Kind: "web"}}, nil, testNow.Add(time.Hour))
	if len(present) != 1 || !present[0].Seen.Equal(testNow) {
		t.Fatalf("present %+v", present)
	}
	if len(remembered) != maxRemembered {
		t.Fatalf("%d remembered, want %d", len(remembered), maxRemembered)
	}
	for i := 1; i <= 10; i++ {
		if _, ok := remembered[fmt.Sprintf("https://x.example/%d", i)]; ok {
			t.Errorf("kept the old link %d", i)
		}
	}
	if _, ok := remembered["https://x.example/0"]; !ok {
		t.Error("dropped the link on screen")
	}
}

// Only files that exist are listed: a relative path is looked for in the
// tab's folder.
func TestFilesMustExist(t *testing.T) {
	dir := folderWith(t, "a/b.go")
	links := map[string][]fakeLink{"t1": {
		{Text: "a/b.go", Kind: "file", Row: 1},
		{Text: "a/missing.go", Kind: "file", Row: 2},
		{Text: "a", Kind: "file", Row: 3}, // a folder, not a file
		{Text: "https://example.com/", Kind: "web", Row: 4},
	}}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1", Cwd: dir})
	if got := texts(h.open("t1")); !slices.Equal(got, []string{"example.com", "a/b.go"}) {
		t.Fatalf("rows %v", got)
	}
}

// A file is shown relative to the tab's folder when it's inside it, with ~
// for the home folder when it's there, else absolute. Two ways of writing
// one file are one row.
func TestFileShownRelative(t *testing.T) {
	dir := folderWith(t, "a/b.go")
	home := folderWith(t, "notes/todo.md")
	t.Setenv("HOME", home)
	other := folderWith(t, "x.txt")
	links := map[string][]fakeLink{"t1": {
		{Text: "./a/b.go", Kind: "file", Row: 1},
		{Text: filepath.Join(dir, "a/b.go"), Kind: "file", Line: 3, Row: 2},
		{Text: filepath.Join(home, "notes/todo.md"), Kind: "file", Row: 3},
		{Text: "~/notes/todo.md", Kind: "file", Line: 9, Row: 4},
		{Text: filepath.Join(other, "x.txt"), Kind: "file", Row: 5},
		{Text: "a/b.go", Kind: "file", Row: 6},
	}}
	h := startHost(t, t.TempDir(), links, fakeTab{ID: "t1", Cwd: dir})
	rows := h.open("t1")
	want := []string{"a/b.go", filepath.Join(other, "x.txt"), "~/notes/todo.md:9", "~/notes/todo.md", "a/b.go:3"}
	if got := texts(rows); !slices.Equal(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	if id := rows[0]["id"]; id != "t1 "+filepath.Join(dir, "a/b.go") {
		t.Fatalf("a/b.go's row id %v, want the tab then its absolute path", id)
	}
}

// A pinned file stays listed when it's gone: pins are A's choice.
func TestPinnedFileKeptWhenGone(t *testing.T) {
	dir := folderWith(t, "a/b.go")
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": {{Text: "a/b.go", Kind: "file", Line: 7, Row: 1}}}, fakeTab{ID: "t1", Cwd: dir})
	rows := h.open("t1")
	h.choose("t1", rows[0]["id"].(string), "ctrl+p")
	if err := os.Remove(filepath.Join(dir, "a/b.go")); err != nil {
		t.Fatal(err)
	}
	rows = h.open("t1")
	if got := texts(rows); !slices.Equal(got, []string{"a/b.go:7"}) || rows[0]["style"] != "accent" {
		t.Fatalf("rows %v, first %v", got, rows)
	}
	// p on it unpins it, and then it's gone.
	if rows = h.choose("t1", rows[0]["id"].(string), "ctrl+p"); len(rows) != 0 {
		t.Fatalf("rows after unpinning %v", texts(rows))
	}
}

// Enter on a file writes it to open/<tab>.json and opens the tab's file
// space, closing it first so its program starts on the new file.
func TestEnterOnFileOpensSpace(t *testing.T) {
	dir := folderWith(t, "a/b.go")
	data := t.TempDir()
	h := startHost(t, data, map[string][]fakeLink{"t1": {{Text: "a/b.go", Kind: "file", Line: 42, Row: 1}}}, fakeTab{ID: "t1", Cwd: dir})
	rows := h.open("t1")
	h.notify("list/chosen", map[string]any{"list": listID, "row": rows[0]["id"], "key": "enter", "tab": "t1", "window": "w1"})
	opens := h.waitCalls("space/open", 1)
	want := map[string]any{"tab": "t1", "space": "links.file"}
	if !mapsEqual(opens[0].Params, want) {
		t.Fatalf("space/open %v", opens[0].Params)
	}
	h.mu.Lock()
	var order []string
	for _, c := range h.calls {
		if strings.HasPrefix(c.Method, "space/") {
			order = append(order, c.Method)
			if !mapsEqual(c.Params, want) {
				t.Errorf("%s %v", c.Method, c.Params)
			}
		}
	}
	h.mu.Unlock()
	if !slices.Equal(order, []string{"space/close", "space/open"}) {
		t.Fatalf("calls %v", order)
	}
	b, err := os.ReadFile(filepath.Join(data, "open", "t1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Path string `json:"path"`
		Line int    `json:"line"`
	}
	if err := json.Unmarshal(b, &req); err != nil || req.Path != filepath.Join(dir, "a/b.go") || req.Line != 42 {
		t.Fatalf("open file %s (%v)", b, err)
	}
}

// Enter on a file while the tab's file space is open on that same file
// (any line) only shows it, so the editor keeps its unsaved edits. Another
// file replaces it.
func TestEnterOnOpenFileOnlyShows(t *testing.T) {
	for _, tc := range []struct {
		name, last string
		spaces     []string
		want       []string
	}{
		{"same file open", "a/b.go", []string{"links.file"}, []string{"space/open"}},
		{"another file open", "a/c.go", []string{"links.file"}, []string{"space/close", "space/open"}},
		{"same file, space closed", "a/b.go", nil, []string{"space/close", "space/open"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := folderWith(t, "a/b.go", "a/c.go")
			data := t.TempDir()
			last := filepath.Join(dir, tc.last)
			if err := os.MkdirAll(filepath.Join(data, "open"), 0o700); err != nil {
				t.Fatal(err)
			}
			before := fmt.Sprintf(`{"path":%q,"line":5}`, last)
			if err := os.WriteFile(filepath.Join(data, "open", "t1.json"), []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
			h := startHost(t, data, map[string][]fakeLink{"t1": {{Text: "a/b.go", Kind: "file", Line: 42, Row: 1}}},
				fakeTab{ID: "t1", Cwd: dir, Spaces: tc.spaces})
			rows := h.open("t1")
			h.notify("list/chosen", map[string]any{"list": listID, "row": rows[0]["id"], "key": "enter", "tab": "t1", "window": "w1"})
			h.waitCalls("space/open", 1)
			h.mu.Lock()
			var order []string
			for _, c := range h.calls {
				if strings.HasPrefix(c.Method, "space/") {
					order = append(order, c.Method)
				}
			}
			h.mu.Unlock()
			if !slices.Equal(order, tc.want) {
				t.Fatalf("calls %v, want %v", order, tc.want)
			}
			b, _ := os.ReadFile(filepath.Join(data, "open", "t1.json"))
			var req openRequest
			json.Unmarshal(b, &req)
			if tc.want[0] == "space/open" {
				if string(b) != before {
					t.Fatalf("open file rewritten to %s", b)
				}
			} else if req.Path != filepath.Join(dir, "a/b.go") || req.Line != 42 {
				t.Fatalf("open file %s", b)
			}
		})
	}
}

func mapsEqual(a map[string]any, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}

// offlineClient is a client whose host has gone: every call fails straight
// away, and what was sent is in the buffer. Its queue isn't worked, so a
// test can put notifications in it and call handle itself.
func offlineClient() (*client, *strings.Builder) {
	var out strings.Builder
	c := &client{out: &out, jobs: newQueue(), closed: make(chan struct{}), pending: map[int64]chan message{}}
	close(c.closed)
	return c, &out
}

// A window going to a tab refreshes that tab's rows.
func TestWindowFocusRefreshes(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	n := h.sets()
	h.notify("window/focus", map[string]any{"window": "w1", "tab": "t1"})
	if got := texts(h.rowsAfter(n)); len(got) != 3 {
		t.Fatalf("rows %v", got)
	}
}

// Quick tab switching refreshes only the tab each window ends up on: a
// window/focus with a later one for the same window waiting is skipped.
// Another window's, and list/opened, are always refreshed.
func TestWindowFocusCoalesced(t *testing.T) {
	p := newPlugin(io.Discard)
	c, out := offlineClient()
	p.c = c
	p.pins = loadPins(t.TempDir(), p.log)
	focus := func(window, tab string) json.RawMessage {
		b, _ := json.Marshal(map[string]string{"window": window, "tab": tab})
		return b
	}
	c.jobs.push(job{"window/focus", focus("w1", "t2")})
	read := func() string { s := out.String(); out.Reset(); return s }

	p.handle("window/focus", focus("w1", "t1"))
	if got := read(); strings.Contains(got, "tab/links") {
		t.Fatalf("refreshed t1 with a later focus waiting: %s", got)
	}
	p.handle("window/focus", focus("w2", "t3"))
	if got := read(); !strings.Contains(got, `"tab":"t3"`) {
		t.Fatalf("another window's focus wasn't refreshed: %s", got)
	}
	b, _ := json.Marshal(map[string]string{"list": listID, "tab": "t1", "window": "w1"})
	p.handle("list/opened", b)
	if got := read(); !strings.Contains(got, `"tab":"t1"`) {
		t.Fatalf("list/opened wasn't refreshed: %s", got)
	}
}

// toasts waits for n toast/show calls and returns their texts.
func (h *fakeHost) toasts(n int) []string {
	h.t.Helper()
	var out []string
	for _, c := range h.waitCalls("toast/show", n) {
		if _, ok := c.Params["tab"]; ok {
			h.t.Errorf("toast with a tab %v: it wouldn't show in the window on that tab", c.Params)
		}
		out = append(out, fmt.Sprint(c.Params["text"]))
	}
	return out
}

// A web link that won't open says so in a toast.
func TestFailedWebOpenToasts(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	h.mu.Lock()
	h.failStart = fmt.Errorf("no browser")
	h.mu.Unlock()
	rows := h.open("t1")
	var web string
	for _, r := range rows {
		if r["detail"] == "pull request" {
			web = r["id"].(string)
		}
	}
	h.notify("list/chosen", map[string]any{"list": listID, "row": web, "key": "enter", "tab": "t1", "window": "w1"})
	if got := h.toasts(1); got[0] != "Couldn't open o/r #41: no browser" {
		t.Fatalf("toast %q", got)
	}
}

// A file that won't open says so in a toast.
func TestFailedFileOpenToasts(t *testing.T) {
	dir := folderWith(t, "a/b.go")
	// The data folder is a file, so open/<tab>.json can't be written.
	data := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(data, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := startHost(t, data, map[string][]fakeLink{"t1": {{Text: "a/b.go", Kind: "file", Line: 42, Row: 1}}}, fakeTab{ID: "t1", Cwd: dir})
	rows := h.open("t1")
	h.notify("list/chosen", map[string]any{"list": listID, "row": rows[0]["id"], "key": "enter", "tab": "t1", "window": "w1"})
	if got := h.toasts(1); !strings.HasPrefix(got[0], "Couldn't open a/b.go:42: ") {
		t.Fatalf("toast %q", got)
	}
}

// Closing a tab also removes the file its file space was to open.
func TestClosedTabRemovesOpenFile(t *testing.T) {
	data := t.TempDir()
	if err := os.MkdirAll(filepath.Join(data, "open"), 0o700); err != nil {
		t.Fatal(err)
	}
	req := filepath.Join(data, "open", "t1.json")
	if err := os.WriteFile(req, []byte(`{"path":"/x/b.go"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := startHost(t, data, map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	h.open("t1")
	n := h.sets()
	h.notify("tab/closed", map[string]any{"id": "t1"})
	h.rowsAfter(n)
	if _, err := os.Stat(req); !os.IsNotExist(err) {
		t.Fatalf("open/t1.json still there (%v)", err)
	}
}
