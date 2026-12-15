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
	ID      string `json:"id"`
	Cwd     string `json:"cwd"`
	Session string `json:"session"`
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

	mu     sync.Mutex
	tabs   []fakeTab
	links  map[string][]fakeLink // tab/links' answer, by tab
	calls  []fakeCall
	opened [][]string // commands the plugin ran
	logs   strings.Builder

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
	h := &fakeHost{t: t, in: inW, tabs: tabs, links: links}
	p := newPlugin(logWriter{h})
	h.claude = t.TempDir()
	p.transcripts.root = h.claude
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
		return nil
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
	for i, r := range rows {
		if r["tab"] != "t1" || r["mark"] != "📌" || r["markStyle"] != "muted" || r["detail"] != details[i] || r["style"] != "" {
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

func TestPKeyPinsToTop(t *testing.T) {
	h := startHost(t, t.TempDir(), map[string][]fakeLink{"t1": threeLinks()}, fakeTab{ID: "t1"})
	rows := h.open("t1")
	oldest := rows[len(rows)-1]
	rows = h.choose("t1", oldest["id"].(string), "p")
	if rows[0]["id"] != oldest["id"] || rows[0]["style"] != "accent" || rows[0]["markStyle"] != "" {
		t.Fatalf("first row after pinning %v", rows[0])
	}
	// p again unpins it, back to its place.
	rows = h.choose("t1", oldest["id"].(string), "p")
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
	h.choose("t1", pr["id"].(string), "p")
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
	if !slices.Equal(m.Permissions, []string{"tabs.read", "tabs.read-screen"}) {
		t.Errorf("permissions %v", m.Permissions)
	}
	found := false
	for _, k := range m.Keys {
		if k.Key == "prefix l" && k.Command == "links.show" {
			found = true
		}
	}
	if !found {
		t.Errorf("no prefix l key: %+v", m.Keys)
	}
	if len(m.Lists) != 1 || m.Lists[0].ID != listID || m.Lists[0].MarkKey != "p" {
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
