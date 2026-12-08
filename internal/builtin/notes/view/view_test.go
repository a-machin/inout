package view

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/theme"
)

// update rewrites the golden views: go test ./internal/builtin/notes/view -update
var update = flag.Bool("update", false, "rewrite the golden views in testdata")

// fakeSource is InOut as the view reaches it, held in memory.
type fakeSource struct {
	mu     sync.Mutex
	path   string
	tabs   []Tab
	gone   []string // the tabs Goto was asked for
	asked  []string // the follow-ups Ask sent
	askErr error
}

func (f *fakeSource) NotesPath() (string, error) { return f.path, nil }

func (f *fakeSource) Tabs() ([]Tab, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Tab(nil), f.tabs...), nil
}

func (f *fakeSource) Goto(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gone = append(f.gone, id)
	return nil
}

func (f *fakeSource) Ask(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, text)
	return f.askErr
}

// noteIn makes an empty note in a temp notes folder and returns its path.
func noteIn(t *testing.T, id string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".nvim", "fterm", "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".md")
	if err := os.WriteFile(path, []byte("# A tab\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixedNow is the time every view in these tests is drawn at.
var fixedNow = time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)

// open is a view of src, w by h, in InOut's colours as a space tab gets
// them, that has read its record once.
func open(t *testing.T, src *fakeSource, w, h int, o Options) *Model {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	env := map[string]string{}
	for _, kv := range theme.Env(theme.Default()) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if o.Owner == "" {
		o.Owner = "tab-1"
	}
	if o.Now == nil {
		o.Now = func() time.Time { return fixedNow }
	}
	m := New(src, ColoursFrom(func(k string) string { return env[k] }), o)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	reload(m)
	return m
}

// reload reads the record again, as the 1.5 s check does.
func reload(m *Model) {
	msg := m.load()()
	m.Update(msg)
}

// run runs cmd and feeds what it gives back to m, leaving timers alone.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case doneMsg:
		m.Update(msg)
	}
}

// press sends keys to m, running what they give back.
func press(m *Model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "shift+tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		default:
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		_, cmd := m.Update(msg)
		run(m, cmd)
	}
}

// plain is m's view with its colours taken out.
func plain(m *Model) string { return ansi.Strip(m.View().Content) }

// footer is the view's last line.
func footer(m *Model) string {
	lines := strings.Split(plain(m), "\n")
	return lines[len(lines)-1]
}

func golden(t *testing.T, m *Model, name string) {
	t.Helper()
	got := plain(m)
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("view differs from %s:\n%s\nwant:\n%s", path, got, want)
	}
}

// fullRecord is a record with every section.
var fullRecord = map[string]any{
	"title":    "SD-494 · Console sign-in for partners",
	"summary":  "Adding federated sign-in to the Cloud Console so partner staff sign in with their own identity provider rather than a console password.",
	"now":      "Writing the callback handler's tests",
	"hashtags": []string{"#auth", "#console", "oidc"},
	"tasks": []map[string]string{
		{"name": "Read the IdP spec", "state": "done"},
		{"name": "Add the provider table", "state": "done", "detail": "migration in PR #41"},
		{"name": "Callback handler", "state": "in_progress", "detail": "state check left"},
		{"name": "Partner admin screen", "state": "pending"},
		{"name": "Terraform scope", "state": "blocked", "detail": "waiting on SD-501"},
	},
	"links": []map[string]string{
		{"title": "PR #41 provider table", "url": "https://github.com/totara/console/pull/41", "note": "merged"},
		{"title": "SD-494", "url": "https://totara.atlassian.net/browse/SD-494", "note": "in development"},
		{"title": "OIDC core spec", "url": "https://openid.net/specs/openid-connect-core-1_0.html", "note": ""},
	},
	"decisions": []string{"One provider per partner for now", "Tokens kept in the session, not the database"},
	"details":   []string{"Callback lives at /auth/callback", "The state cookie is SameSite=Lax"},
	"for_you":   "",
	"mark":      "review",
}

// The full record: the ticket key's badge and the title, the tab it's
// part of, the summary between rules, the state with what Claude is doing
// and the plan's bar, the hashtags, then Links, Plan and the folded
// Decisions and Details.
func TestDossierView(t *testing.T) {
	path := noteIn(t, "20261208-abcd")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	src := &fakeSource{path: path, tabs: []Tab{
		{ID: "tab-0", Name: "Cloud console"},
		{ID: "tab-1", Name: "Sign-in", Parent: "tab-0", State: "working"},
	}}
	m := open(t, src, 80, 34, Options{})
	golden(t, m, "dossier")
}

// More than 6 tasks: the done ones fold into "✓ N done", and past 6 rows
// the last ones become a count.
func TestDossierFoldsManyTasks(t *testing.T) {
	path := noteIn(t, "20261208-many")
	var tasks []map[string]string
	for i, state := range []string{"done", "done", "done", "in_progress", "pending", "pending", "pending", "pending", "pending", "pending"} {
		tasks = append(tasks, map[string]string{"name": "Step " + string(rune('A'+i)), "state": state})
	}
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{"title": "Moving the build to Go 1.26", "now": "Step D", "tasks": tasks})
	src := &fakeSource{path: path, tabs: []Tab{{ID: "tab-1", Name: "Build", State: "needs_you", NeedsYou: "Shall I bump the linter too?"}}}
	m := open(t, src, 80, 16, Options{})
	golden(t, m, "dossier-many-tasks")
}

// No record yet: it says when one appears, as the floatterm did.
func TestDossierEmpty(t *testing.T) {
	path := noteIn(t, "20261208-none")
	m := open(t, &fakeSource{path: path}, 80, 6, Options{})
	golden(t, m, "dossier-empty")
}

// A record that can't be read as JSON shows its plain text instead, never
// an error, cleaned as any record is.
func TestDossierPlainText(t *testing.T) {
	path := noteIn(t, "20261208-text")
	os.WriteFile(notesfile.ClaudeJSON(path), []byte("{not json"), 0o644)
	os.WriteFile(notesfile.ClaudeMD(path), []byte("Old title\a\x1b[2J\nNow: some\rthing\b\n"), 0o644)
	m := open(t, &fakeSource{path: path}, 80, 6, Options{})
	got := plain(m)
	if !strings.Contains(got, "Old title") || !strings.Contains(got, "Now: something") {
		t.Fatalf("the plain text isn't shown:\n%q", got)
	}
	// Control characters are taken out, as everywhere else a record is
	// drawn.
	if strings.ContainsAny(got, "\a\r\b") {
		t.Fatalf("control characters drawn: %q", got)
	}
}

// The floatterm's older records, with fields of other types and fields
// since dropped, show what can be read rather than nothing.
func TestDossierOldShapes(t *testing.T) {
	path := noteIn(t, "20261208-oldy")
	os.WriteFile(notesfile.ClaudeJSON(path), []byte(`{"title":"Old shape","summary":7,"hashtags":"auth",
		"tasks":[{"name":"Kept task","state":"done"},"junk",{"name":3}],"prs":[{"url":"https://x"}],
		"links":{"a":1},"decisions":["Kept decision",4]}`), 0o644)
	m := open(t, &fakeSource{path: path}, 80, 20, Options{})
	got := plain(m)
	for _, want := range []string{"Old shape", "Kept task", "Decisions 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q isn't shown:\n%s", want, got)
		}
	}
}

// A tab with tabs under it shows them: each with its state, name, what
// it's doing or asking and a bar from its own record, under a bar over
// all of them. Enter on one goes to it.
func TestWorkstreams(t *testing.T) {
	path := noteIn(t, "20261208-root")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{"title": "SD-616 · Session policy", "now": "Waiting on the workstreams"})
	childA := noteIn(t, "20261208-chla")
	writeJSON(t, notesfile.ClaudeJSON(childA), map[string]any{"title": "API", "now": "Adding the 409",
		"tasks": []map[string]string{{"name": "a", "state": "done"}, {"name": "b", "state": "in_progress"}}})
	childB := noteIn(t, "20261208-chlb")
	writeJSON(t, notesfile.ClaudeJSON(childB), map[string]any{"title": "UI", "now": "Sign-in page",
		"tasks": []map[string]string{{"name": "a", "state": "done"}, {"name": "b", "state": "done"}, {"name": "c", "state": "blocked"}}})
	src := &fakeSource{path: path, tabs: []Tab{
		{ID: "tab-1", Name: "Session policy", State: "done"},
		{ID: "tab-2", Name: "Policy API", Parent: "tab-1", State: "working", Notes: childA},
		{ID: "tab-3", Name: "Sign-in page", Parent: "tab-1", State: "needs_you", NeedsYou: "Which copy for the expiry message?", Notes: childB},
		{ID: "tab-4", Name: "Docs", Parent: "tab-1"},
		{ID: "tab-5", Name: "Elsewhere"},
	}}
	m := open(t, src, 80, 14, Options{})
	golden(t, m, "workstreams")

	press(m, "tab", "tab")
	if f := footer(m); !strings.Contains(f, "Sign-in page") {
		t.Fatalf("the footer with the second workstream picked: %q", f)
	}
	press(m, "enter")
	if len(src.gone) != 1 || src.gone[0] != "tab-3" {
		t.Fatalf("Enter went to %v, want tab-3", src.gone)
	}
}

// An Ask's tab draws its answer card: the question, the answer, the
// follow-ups and when it closes.
func TestAskCard(t *testing.T) {
	path := noteIn(t, "20261208-askk")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{
		"title": "Region", "question": "Can a site's region change after it's made?",
		"answer":     "No: the region is fixed when the site is made; a move is a new site and a migration.",
		"follow_ups": []string{"How does a migration work?", "Which regions are there?"},
		"now":        "", "for_you": "", "mark": "done",
	})
	data := t.TempDir()
	answered := fixedNow.Add(-110 * time.Minute).Unix()
	os.WriteFile(filepath.Join(data, "asks.json"), []byte(`{"asks":[{"tab":"tab-9","answeredAt":1},{"tab":"tab-1","question":"Can a region change?","answeredAt":`+
		jsonInt(answered)+`,"kept":false,"open":true}]}`), 0o644)
	src := &fakeSource{path: path, tabs: []Tab{{ID: "tab-1", Name: "Can a site's region", State: "done"}}}
	m := open(t, src, 80, 14, Options{DataDir: data, AskHours: 4})
	golden(t, m, "ask-card")

	os.WriteFile(filepath.Join(data, "asks.json"), []byte(`{"asks":[{"tab":"tab-1","answeredAt":1,"kept":true}]}`), 0o644)
	reload(m)
	if !strings.Contains(plain(m), "✓ done · kept") {
		t.Fatalf("a kept Ask:\n%s", plain(m))
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

// Tab and Shift+Tab go round the things Enter acts on, in order down the
// record: the tab it's part of, the links, then the fold buttons. A
// link's URL shows in the footer.
func TestTabCyclesTargets(t *testing.T) {
	path := noteIn(t, "20261208-tabs")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	src := &fakeSource{path: path, tabs: []Tab{{ID: "tab-0", Name: "Cloud console"}, {ID: "tab-1", Name: "Sign-in", Parent: "tab-0"}}}
	m := open(t, src, 80, 34, Options{})
	if f := footer(m); f != " tab move   enter open   d decisions   t details   y copy" {
		t.Fatalf("footer %q", f)
	}
	press(m, "tab")
	if f := footer(m); !strings.Contains(f, "Cloud console") {
		t.Fatalf("first stop: footer %q", f)
	}
	press(m, "tab")
	if f := footer(m); !strings.Contains(f, "https://github.com/totara/console/pull/41") {
		t.Fatalf("second stop: footer %q", f)
	}
	press(m, "tab", "tab", "tab", "tab")
	if got := m.targets()[m.sel]; got.kind != targetFold || got.fold != "details" {
		t.Fatalf("sixth stop is %+v, want the Details button", got)
	}
	press(m, "tab")
	if m.sel != 0 {
		t.Fatalf("Tab past the last went to %d, want round to 0", m.sel)
	}
	press(m, "shift+tab")
	if got := m.targets()[m.sel]; got.fold != "details" {
		t.Fatalf("Shift+Tab from the first is %+v, want the last", got)
	}
}

// Enter on a link opens it in the browser; only http and https open.
func TestEnterOpensLink(t *testing.T) {
	var opened []string
	was := openURL
	openURL = func(url string) error { opened = append(opened, url); return nil }
	t.Cleanup(func() { openURL = was })

	path := noteIn(t, "20261208-link")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	m := open(t, &fakeSource{path: path}, 80, 34, Options{})
	press(m, "tab", "enter")
	if len(opened) != 1 || opened[0] != "https://github.com/totara/console/pull/41" {
		t.Fatalf("opened %v", opened)
	}
	run(m, m.openLink("javascript:alert(1)"))
	run(m, m.openLink("file:///etc/passwd"))
	if len(opened) != 1 {
		t.Fatalf("opened %v, want nothing but http and https", opened)
	}
	if got := opener("darwin"); got != "open" {
		t.Errorf("macOS opens with %q", got)
	}
	if got := opener("linux"); got != "xdg-open" {
		t.Errorf("Linux opens with %q", got)
	}
}

// d and t open and fold Decisions and Details, and which are open is kept
// beside the note: {} with none open.
func TestFoldSaved(t *testing.T) {
	path := noteIn(t, "20261208-fold")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	m := open(t, &fakeSource{path: path}, 80, 60, Options{})
	if strings.Contains(plain(m), "One provider per partner") {
		t.Fatal("Decisions is open before d")
	}
	press(m, "d")
	if !strings.Contains(plain(m), "One provider per partner") {
		t.Fatalf("d didn't open Decisions:\n%s", plain(m))
	}
	if b, _ := os.ReadFile(notesfile.Folds(path)); strings.TrimSpace(string(b)) != `{"decisions":true}` {
		t.Fatalf("folds file %q", b)
	}
	press(m, "t", "d")
	if b, _ := os.ReadFile(notesfile.Folds(path)); strings.TrimSpace(string(b)) != `{"details":true}` {
		t.Fatalf("folds file %q", b)
	}
	press(m, "t")
	if b, _ := os.ReadFile(notesfile.Folds(path)); strings.TrimSpace(string(b)) != `{}` {
		t.Fatalf("folds file %q, want {}", b)
	}

	// Another view opening one shows here at the next check.
	os.WriteFile(notesfile.Folds(path), []byte(`{"details":true,"decisions":"yes"}`), 0o644)
	reload(m)
	if got := plain(m); !strings.Contains(got, "SameSite=Lax") || strings.Contains(got, "One provider per partner") {
		t.Fatalf("after another view opened Details:\n%s", got)
	}
}

// y copies the record as text.
func TestCopyRecord(t *testing.T) {
	var copied []string
	was := copyText
	copyText = func(text string) error { copied = append(copied, text); return nil }
	t.Cleanup(func() { copyText = was })

	path := noteIn(t, "20261208-copy")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	m := open(t, &fakeSource{path: path}, 80, 34, Options{})
	press(m, "y")
	if len(copied) != 1 || !strings.HasPrefix(copied[0], "SD-494 · Console sign-in for partners\n") ||
		!strings.Contains(copied[0], "- PR #41 provider table (merged): https://github.com/totara/console/pull/41") {
		t.Fatalf("copied %q", copied)
	}
	if f := footer(m); !strings.Contains(f, "Copied") {
		t.Fatalf("footer after copying %q", f)
	}
}

// j and the other moves scroll the record.
func TestMovesScroll(t *testing.T) {
	path := noteIn(t, "20261208-move")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	m := open(t, &fakeSource{path: path}, 80, 8, Options{Vim: true})
	first := strings.Split(plain(m), "\n")[0]
	press(m, "j", "j")
	if m.top != 2 {
		t.Fatalf("jj scrolled to %d", m.top)
	}
	press(m, "G")
	if m.top == 2 || strings.Split(plain(m), "\n")[0] == first {
		t.Fatalf("G left the top at %d", m.top)
	}
	press(m, "g", "g")
	if m.top != 0 {
		t.Fatalf("gg left the top at %d", m.top)
	}
	press(m, "3", "j")
	if m.top != 3 {
		t.Fatalf("3j scrolled to %d", m.top)
	}
}

// Enter on a follow-up sends it to the Ask through the main process's
// socket in the data folder, as {"tab","text"}.
func TestFollowUpSent(t *testing.T) {
	// Under /tmp: a unix socket's path can't be as long as t.TempDir's.
	data, err := os.MkdirTemp("/tmp", "nv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(data) })
	ln, err := net.Listen("unix", filepath.Join(data, askSocket))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadString('\n')
		got <- line
		c.Write([]byte(`{"ok":true}` + "\n"))
	}()

	path := noteIn(t, "20261208-fols")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{"question": "Q?", "answer": "Here: there.",
		"follow_ups": []string{"What next?"}})
	src := &socketAsk{fakeSource: &fakeSource{path: path, tabs: []Tab{{ID: "tab-1", State: "done"}}}, data: data, owner: "tab-1"}
	m := New(src, Colours{}, Options{Owner: "tab-1", DataDir: data, Now: func() time.Time { return fixedNow }})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m.Update(m.load()())
	press(m, "tab", "enter")
	select {
	case line := <-got:
		var sent struct{ Tab, Text string }
		if err := json.Unmarshal([]byte(line), &sent); err != nil || sent.Tab != "tab-1" || sent.Text != "What next?" {
			t.Fatalf("sent %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing was sent")
	}

	// With nothing listening it says so rather than failing quietly.
	ln.Close()
	if err := SendFollowUp(data, "tab-1", "Again?"); err == nil {
		t.Fatal("sending with nothing listening gave no error")
	}
}

// socketAsk is fakeSource sending follow-ups as the real program does.
type socketAsk struct {
	*fakeSource
	data, owner string
}

func (s *socketAsk) Ask(text string) error { return SendFollowUp(s.data, s.owner, text) }

// An error from going to a tab or asking shows in the footer.
func TestErrorsShowInFooter(t *testing.T) {
	path := noteIn(t, "20261208-errs")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{"question": "Q?", "answer": "Here: there.",
		"follow_ups": []string{"What next?"}})
	src := &fakeSource{path: path, askErr: errors.New("Claude hasn't finished answering this Ask yet")}
	m := open(t, src, 80, 10, Options{})
	press(m, "tab", "enter")
	if f := footer(m); !strings.Contains(f, "Claude hasn't finished answering this Ask yet") {
		t.Fatalf("footer %q", f)
	}
}

// TestMain keeps every test away from A's InOut: its folders are temp
// ones, and there's no socket or tab to reach.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "inout-view")
	if err != nil {
		panic(err)
	}
	os.Setenv("INOUT_CONFIG_DIR", filepath.Join(dir, "config"))
	os.Setenv("INOUT_STATE_DIR", filepath.Join(dir, "state"))
	os.Setenv("INOUT_SOCKET", "")
	os.Setenv("INOUT_TAB_ID", "")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// When the tab's note changes (the notes picker attached another, or moved
// this one off), the view follows it at the next check: the new note's
// record, with nothing picked.
func TestNoteFollowsTab(t *testing.T) {
	first := noteIn(t, "20261208-frst")
	writeJSON(t, notesfile.ClaudeJSON(first), map[string]any{"title": "First note", "links": []map[string]string{{"title": "A link", "url": "https://a.example"}}})
	second := noteIn(t, "20261208-scnd")
	writeJSON(t, notesfile.ClaudeJSON(second), map[string]any{"title": "Second note"})
	src := &fakeSource{path: first, tabs: []Tab{{ID: "tab-1", Notes: first}}}
	m := open(t, src, 80, 10, Options{})
	press(m, "tab")
	if !strings.Contains(plain(m), "First note") || m.sel != 0 {
		t.Fatalf("before the move:\n%s", plain(m))
	}
	src.mu.Lock()
	src.tabs = []Tab{{ID: "tab-1", Notes: second}}
	src.mu.Unlock()
	reload(m)
	if got := plain(m); !strings.Contains(got, "Second note") || strings.Contains(got, "First note") || m.sel != -1 {
		t.Fatalf("after the tab's note changed (sel %d):\n%s", m.sel, got)
	}
	press(m, "y")
	if m.snap.path != second {
		t.Fatalf("still on %s", m.snap.path)
	}

	// Moved off with no note left: InOut gives it a new one.
	third := noteIn(t, "20261208-thrd")
	src.mu.Lock()
	src.tabs, src.path = []Tab{{ID: "tab-1"}}, third
	src.mu.Unlock()
	reload(m)
	if got := plain(m); m.snap.path != third || !strings.Contains(got, "appears after its next turn") {
		t.Fatalf("after the note was moved off (path %s):\n%s", m.snap.path, got)
	}
}

// Escape sequences and control characters in what Claude wrote, or in what
// a tab asked, never reach the terminal.
func TestControlSequencesRemoved(t *testing.T) {
	path := noteIn(t, "20261208-escs")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{
		"title": "Safe \x1b]52;c;aGk=\x07title\x1b[31m",
		"links": []map[string]string{{"title": "Li\x1b[2Jnk\x07", "url": "https://x.example/\x1b[0m", "note": "ok\x1b]0;t\x07"}},
	})
	src := &fakeSource{path: path, tabs: []Tab{{ID: "tab-1", State: "needs_you", NeedsYou: "Which\x1b]52;c;eA==\x07 one?"}}}
	m := open(t, src, 80, 14, Options{})
	content := m.View().Content
	for _, bad := range []string{"]52;", "[2J", "]0;", "\x07"} {
		if strings.Contains(content, bad) {
			t.Fatalf("%q reached the screen:\n%q", bad, content)
		}
	}
	if got := plain(m); !strings.Contains(got, "Safe title") || !strings.Contains(got, "Link") || !strings.Contains(got, "Which one?") {
		t.Fatalf("the text itself is lost:\n%s", got)
	}
}

// A blocked plan draws its bar in the red InOut gives a space tab.
func TestBlockedBarIsRed(t *testing.T) {
	path := noteIn(t, "20261208-redd")
	writeJSON(t, notesfile.ClaudeJSON(path), map[string]any{"title": "Blocked",
		"tasks": []map[string]string{{"name": "a", "state": "done"}, {"name": "b", "state": "blocked"}}})
	m := open(t, &fakeSource{path: path}, 80, 10, Options{})
	if !strings.Contains(m.View().Content, "38;2;247;118;142m█") {
		t.Fatalf("the bar isn't red:\n%q", m.View().Content)
	}
}

// The vim and "Asks close after" settings apply straight away, as the
// settings page says: each 1.5 s check reads them again.
func TestSettingsApplyStraightAway(t *testing.T) {
	path := noteIn(t, "20261208-sets")
	writeJSON(t, notesfile.ClaudeJSON(path), fullRecord)
	vim, hours := false, 4
	m := open(t, &fakeSource{path: path}, 80, 8, Options{Settings: func() (bool, int) { return vim, hours }})
	press(m, "j")
	if m.top != 0 {
		t.Fatalf("j scrolled with vim off (%d)", m.top)
	}
	vim, hours = true, 9
	m.Update(tickMsg{})
	press(m, "j")
	if m.top != 1 || m.o.AskHours != 9 {
		t.Fatalf("after the check: top %d, hours %d", m.top, m.o.AskHours)
	}
}
