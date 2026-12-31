package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
)

var saidAt = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

// saidIn writes session's transcript, with one message from Claude in it.
func saidIn(t *testing.T, ts *Tabs, session, text string) {
	t.Helper()
	home := transcripts(t, ts, session)
	line := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"content":[{"type":"text","text":%q}]}}`+"\n", saidAt.Format(time.RFC3339), text)
	if err := os.WriteFile(filepath.Join(home, ".claude", "projects", "-work", session+".jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

func foundNames(m protocol.Message) []string {
	var out []string
	for _, f := range m.Found {
		out = append(out, f.Name)
	}
	return out
}

func TestFindOldSessions(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	at := saidAt.UnixMilli()
	closed := func(id, name, session string, at int64) {
		r := store.TabRecord{ID: id, Name: name, Renamed: true, Kind: "shell", Cwd: dir, Resume: session}
		ts.record.Closed(store.TabEntry{At: at, Record: r})
	}
	closed("c1", "Docs site", "s1", at+1)
	closed("c2", "Prices", "s2", at+2)
	closed("c3", "Certificate shell", "", at+3)
	saidIn(t, ts, "s1", "The CloudFront certificate has to be in us-east-1.")
	saidIn(t, ts, "s2", "Nothing about it.")
	saidIn(t, ts, "s9", "A CloudFront certificate, but not in InOut.")
	open := mustNew(t, ts, "claude", dir, "Open one")
	session := ts.Get(open).Record.ClaudeSession
	saidIn(t, ts, session, "Which certificate does CloudFront use?")

	w, other := pipeClient(t, srv), pipeClient(t, srv)
	w.hello()
	other.hello()
	isFind := func(m protocol.Message) bool { return m.Type == protocol.TypeFind }
	ask := func(id, kind, text string) protocol.Message {
		t.Helper()
		w.send(protocol.Message{Type: protocol.TypeFind, ID: id, Kind: kind, Text: text})
		return w.next("an answer to "+id, func(m protocol.Message) bool { return isFind(m) && m.ID == id })
	}

	// Opening the palette reads what's new, and the last ask is answered
	// again once that's done.
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "open", Open: true})
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "f1", Text: "cloudfront certificate"})
	got := w.next("what was said", func(m protocol.Message) bool { return isFind(m) && m.ID == "f1" && len(m.Found) == 2 && !m.Reading })
	if names := foundNames(got); !slices.Equal(names, []string{"Docs site", "Open one"}) {
		t.Fatalf("the words as typed come first: %v", names)
	}
	f := got.Found[0]
	if f.Closed != "c1" || f.Tab != "" || f.Session != "s1" || f.At != saidAt.UnixMilli() || !f.Claude || !strings.Contains(f.Line, "us-east-1") {
		t.Errorf("closed: %+v", f)
	}
	if f = got.Found[1]; f.Tab != open || f.Closed != "" || f.Session != session {
		t.Errorf("open: %+v", f)
	}
	other.none("another window's answer", 200*time.Millisecond, isFind)

	for _, c := range []struct {
		kind, text string
		want       []string
	}{
		{"closed", "certificate", []string{"Certificate shell", "Docs site"}},
		{"open", "certificate", []string{"Open one"}},
		{"closed", "", []string{"Certificate shell", "Prices", "Docs site"}},
		{"", "", nil},
		{"", "prices", []string{"Prices"}},
		{"", "zebra", nil},
	} {
		if names := foundNames(ask("f-"+c.kind+c.text, c.kind, c.text)); !slices.Equal(names, c.want) {
			t.Errorf("%q %q: %v, want %v", c.kind, c.text, names, c.want)
		}
	}

	// Enter on a closed one resumes that conversation.
	w.send(protocol.Message{Type: protocol.TypeReopen, ID: "r1", Tab: "c1", Session: "s1"})
	made := w.next("the tab", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "r1" })
	if r := ts.Get(made.Tab).Record; r.ClaudeSession != "s1" || r.Name != "Docs site" || !slices.Contains(r.Argv, "--resume") {
		t.Errorf("resumed %+v", r)
	}
}

// A conversation a tab has left (/clear) opens beside it, as itself, and only
// once.
func TestReopenAnEarlierConversation(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	id := mustNew(t, ts, "claude", dir, "Certs")
	was := ts.Get(id).Record.ClaudeSession
	ts.update(id, func(r *store.TabRecord) bool { r.NoteID, r.Key = "note", "1B1"; return true })
	ts.record.Saw(forRecord([]store.TabRecord{ts.Get(id).Record}))
	ts.update(id, func(r *store.TabRecord) bool { r.ClaudeSession = "later"; return true })
	ts.record.Saw(forRecord([]store.TabRecord{ts.Get(id).Record}))
	if _, err := ts.ReopenConversation(was, id); err == nil || len(barIDs(ts)) != 1 {
		t.Fatalf("with no transcript it can't be resumed, so nothing opens: %v", err)
	}
	transcripts(t, ts, was)
	got, err := ts.ReopenConversation(was, id)
	if err != nil {
		t.Fatal(err)
	}
	r := got.Tab.Record
	if got.Existing || r.ID == id || r.ClaudeSession != was || r.Name != "Certs" || !slices.Contains(r.Argv, was) || realPath(t, r.Cwd) != realPath(t, dir) {
		t.Fatalf("opened %+v", r)
	}
	if r.Key != "" || r.NoteID != "" {
		t.Errorf("the key and notes are the first tab's: %+v", r)
	}
	if again, err := ts.ReopenConversation(was, id); err != nil || !again.Existing || again.Tab.Record.ID != r.ID {
		t.Errorf("again: %+v %v", again, err)
	}
	if _, err := ts.ReopenConversation("unknown", id); err == nil {
		t.Error("one InOut never had is refused")
	}
}

// The main harness's old conversation comes back as plain Claude at the top
// level: only InOut opens a harness.
func TestReopenAHarnessConversation(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	transcripts(t, ts, "s1")
	ts.record.Closed(store.TabEntry{Record: store.TabRecord{ID: "h", Kind: "claude", ClaudeSession: "s1", Cwd: dir, Role: roles.Harness, ProjectID: "p"}})
	got, err := ts.ReopenConversation("s1", "")
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Tab.Record; r.Role != "" || r.ProjectID != "" || r.ClaudeSession != "s1" {
		t.Fatalf("opened %+v", r)
	}
}

func TestRecentSessions(t *testing.T) {
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	closed := func(id, session string, at int64, change func(*store.TabRecord)) {
		r := store.TabRecord{ID: id, Name: id, Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: session, ProjectID: "p1"}
		change(&r)
		ts.record.Closed(store.TabEntry{At: at, Record: r})
	}
	as := func(*store.TabRecord) {}
	now := time.Now().UnixMilli()
	closed("old", "s1", now-5000, as)
	closed("new", "s2", now-1000, as)
	closed("ask", "s3", now-900, func(r *store.TabRecord) { r.OpenedBy = &store.Opener{Plugin: "notes"} })
	closed("harness", "s4", now-800, func(r *store.TabRecord) { r.Role = roles.Harness })
	closed("shell", "", now-700, func(r *store.TabRecord) { r.Kind = "shell" })
	open := mustNew(t, ts, "claude", dir, "Open one")
	closed("again", ts.Get(open).Record.ClaudeSession, now-600, as)

	names := func() []string { return foundNames(protocol.Message{Found: srv.findSessions("", "recent")}) }
	if got := names(); !slices.Equal(got, []string{"new", "old"}) {
		t.Fatalf("recent: %v", got)
	}
	if f := srv.findSessions("", "recent")[0]; f.Closed != "new" || f.Session != "s2" || f.ProjectID != "p1" || f.At != now-1000 || f.Tab != "" {
		t.Errorf("%+v", f)
	}
	// One A ended with /exit closed in no conversation. An older one the tab
	// had left with /clear isn't listed.
	saw := func(session string) store.TabRecord {
		return store.TabRecord{ID: "exited", Name: "exited", Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: session}
	}
	ts.record.Saw([]store.TabRecord{saw("e1")})
	ts.record.Saw([]store.TabRecord{saw("e2")})
	time.Sleep(2 * time.Millisecond)
	ts.record.Closed(store.TabEntry{At: now - 500, Record: store.TabRecord{ID: "exited", Name: "zsh", Kind: "shell", Cwd: dir}})
	if got := srv.findSessions("", "recent"); len(got) != 3 || got[0].Name != "exited" || got[0].Session != "e2" || got[0].Closed != "" || got[0].At != now-500 {
		t.Errorf("after /exit: %+v", got)
	}
	// Those that closed together keep one order: the bar's.
	for i := range 4 {
		closed(fmt.Sprintf("j%d", i), fmt.Sprintf("u%d", i), now-400, func(r *store.TabRecord) { r.Order = 9 - i })
	}
	for range 5 {
		if got := names()[:4]; !slices.Equal(got, []string{"j3", "j2", "j1", "j0"}) {
			t.Fatalf("closed together: %v", got)
		}
	}
	for i := range recentMax + 3 {
		closed(fmt.Sprintf("m%d", i), fmt.Sprintf("t%d", i), now+int64(i), as)
	}
	if got := names(); len(got) != recentMax || got[0] != fmt.Sprintf("m%d", recentMax+2) {
		t.Errorf("the newest %d: %v", recentMax, got)
	}
}

const pullLink = "https://github.com/example/shelf/pull/51"

// pullServer has a window on closed sessions, by name, with the transcripts
// given: the later in the list, the later it was written to.
func pullServer(t *testing.T, names []string, lines map[string]string) (*Server, *Tabs, *testClient, string) {
	t.Helper()
	dir := setup(t)
	fakeClaude(t, dir)
	ts := newTabs(t)
	srv := newServer(ts, "")
	t.Cleanup(srv.close)
	for i, name := range names {
		home := transcripts(t, ts, name)
		path := filepath.Join(home, ".claude", "projects", "-work", name+".jsonl")
		if err := os.WriteFile(path, []byte(lines[name]+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := saidAt.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		r := store.TabRecord{ID: "c-" + name, Name: name, Renamed: true, Kind: "shell", Cwd: dir, Resume: name}
		ts.record.Closed(store.TabEntry{At: at.UnixMilli(), Record: r})
	}
	w := pipeClient(t, srv)
	w.hello()
	return srv, ts, w, dir
}

func printedLine(text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"c9","content":%q}]}}`, text)
}

// pullsSaid is what each session found has to do with the pull request.
func pullsSaid(m protocol.Message) []string {
	out := []string{}
	for _, f := range m.Found {
		out = append(out, f.Name+": "+f.Pull)
	}
	return out
}

func isAnswer(id string) func(protocol.Message) bool {
	return func(m protocol.Message) bool { return m.Type == protocol.TypeFind && m.ID == id }
}

// A link that no session has to hand is looked for in the conversations, newest
// first and only as far as the first that has it.
func TestFindAPullRequestInTheConversations(t *testing.T) {
	_, _, w, _ := pullServer(t, []string{"oldest", "older", "newer", "newest"}, map[string]string{
		"oldest": printedLine(pullLink), "older": printedLine("see " + pullLink), "newer": printedLine(pullLink + "2"), "newest": printedLine("nothing"),
	})
	for i, text := range []string{pullLink, pullLink + "/files"} {
		id := fmt.Sprint("f", i)
		w.send(protocol.Message{Type: protocol.TypeFind, ID: id, Text: text})
		if i == 0 {
			if got := w.next("that it's looking", isAnswer(id)); !got.Looking || got.Looked || len(got.Found) != 0 {
				t.Errorf("first: looking %v, %q", got.Looking, pullsSaid(got))
			}
		}
		// The second time it knows, without reading any.
		if got := w.next("the session", isAnswer(id)); got.Looking || !slices.Equal(pullsSaid(got), []string{"older: came across example/shelf #51"}) {
			t.Errorf("%s: looking %v, %q", text, got.Looking, pullsSaid(got))
		}
	}
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "none", Text: "https://github.com/example/bowls/pull/9"})
	w.next("that it's looking", isAnswer("none"))
	if got := w.next("that there's none", isAnswer("none")); got.Looking || !got.Looked || len(got.Found) != 0 {
		t.Errorf("one nobody has: looking %v, looked %v, %q", got.Looking, got.Looked, pullsSaid(got))
	}
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "again", Text: "https://github.com/example/bowls/pull/9"})
	if got := w.next("that there's still none", isAnswer("again")); got.Looking || !got.Looked {
		t.Errorf("asked again: looking %v, looked %v", got.Looking, got.Looked)
	}
	// A number alone doesn't have them read.
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "number", Text: "#52"})
	if got := w.next("the number", isAnswer("number")); got.Looking || got.Looked || len(got.Found) != 0 {
		t.Errorf("a number: looking %v, %q", got.Looking, pullsSaid(got))
	}
	if entries, _ := filepath.Glob(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "search", "*pull*")); len(entries) != 0 {
		t.Errorf("it kept %v", entries)
	}
}

// What a session has on its screen or in its links is enough, so no
// conversation is read.
func TestFindAPullRequestByWhatIsToHand(t *testing.T) {
	srv, ts, w, dir := pullServer(t, []string{"closed"}, map[string]string{"closed": printedLine(pullLink)})
	id := mustNew(t, ts, "claude", dir, "Shelf")
	ts.Get(id).Term.Paste(pullLink)
	eventually(t, 5*time.Second, "the link on the screen", func() bool { return onScreen(ts.Get(id), mustPull(t, pullLink)) != "" })
	for _, text := range []string{pullLink, "#51", "shelf#51"} {
		w.send(protocol.Message{Type: protocol.TypeFind, ID: text, Text: text})
		if got := w.next("the session", isAnswer(text)); got.Looking || !slices.Equal(pullsSaid(got), []string{"Shelf: example/shelf #51 is on its screen"}) {
			t.Errorf("%s: looking %v, %q", text, got.Looking, pullsSaid(got))
		}
	}
	ts.mu.Lock()
	ts.tabs[id].tab.Session = &protocol.SessionRecord{Links: []protocol.SessionLink{{URL: pullLink}}}
	ts.mu.Unlock()
	if got := srv.findSessions(pullLink, ""); len(got) != 1 || got[0].Pull != "example/shelf #51 is one of its links" {
		t.Errorf("in its links: %+v", got)
	}
}

// Asking for something else, closing the palette or the window stops the reading
// for a link, and answering the last ask again doesn't start one.
func TestLookingForAPullRequestStops(t *testing.T) {
	srv, _, w, _ := pullServer(t, []string{"one"}, map[string]string{"one": printedLine(pullLink)})
	started, stopped := make(chan struct{}, 9), make(chan bool, 9)
	was := startsLooking
	startsLooking = func(ctx context.Context) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			stopped <- true
		case <-time.After(10 * time.Second):
			stopped <- false
		}
	}
	t.Cleanup(func() { startsLooking = was })
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "f1", Text: pullLink})
	<-started
	w.send(protocol.Message{Type: protocol.TypeFind}) // as closing the palette does
	if !<-stopped {
		t.Fatal("closing the palette didn't stop it")
	}
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "f2", Text: pullLink})
	<-started
	w.send(protocol.Message{Type: protocol.TypeFind, ID: "f3", Text: "shelf"})
	if !<-stopped {
		t.Fatal("another ask didn't stop it")
	}
	w.next("the other ask's answer", isAnswer("f3"))

	w.send(protocol.Message{Type: protocol.TypeFind, ID: "f4", Text: pullLink})
	<-started
	w.conn.Close()
	if !<-stopped {
		t.Fatal("the window going didn't stop it")
	}

	other := pipeClient(t, srv)
	other.hello()
	startsLooking = func(context.Context) { started <- struct{}{} }
	other.send(protocol.Message{Type: protocol.TypeFind, ID: "g1", Text: pullLink})
	other.next("the session", func(m protocol.Message) bool { return isAnswer("g1")(m) && len(m.Found) == 1 })
	<-started
	other.send(protocol.Message{Type: protocol.TypeFind, Open: true}) // it reads what was said, and answers g1 again
	other.next("g1 again", func(m protocol.Message) bool { return isAnswer("g1")(m) && !m.Looking })
	select {
	case <-started:
		t.Error("answering the last ask again read the conversations")
	default:
	}
}

func TestLookForAPullRequestAmongSome(t *testing.T) {
	srv, _, _, _ := pullServer(t, []string{"one"}, map[string]string{"one": printedLine(pullLink)})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := srv.lookForPull(ctx, mustPull(t, pullLink), ""); got != nil {
		t.Errorf("stopped, it gives %+v", got)
	}
	for kind, want := range map[string]string{"open": "", "closed": "one", "": "one"} {
		if got := srv.lookForPull(context.Background(), mustPull(t, pullLink), kind); got == nil || got.session != want {
			t.Errorf("among %q it finds %+v", kind, got)
		}
	}
}

// What was said last is about another whose number starts the same, and an
// agent's search for the link is of what was said, as for any words.
func TestFindAPullRequestThatWasSpokenOf(t *testing.T) {
	line := func(text string) string {
		return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-09T10:00:00Z","message":{"role":"user","content":%q}}`, text)
	}
	srv, ts, _, _ := pullServer(t, []string{"both", "longer"}, map[string]string{
		"both": line("look at "+pullLink) + "\n" + line("then "+pullLink+"2"), "longer": line("look at " + pullLink + "2"),
	})
	if _, err := srv.saidIndex().Update(context.Background(), ts.everConversation()); err != nil {
		t.Fatal(err)
	}
	if got := srv.findSessions(pullLink+"/files", ""); len(got) != 1 || got[0].Name != "both" || !strings.Contains(got[0].Line, "look at") {
		t.Errorf("found %+v", got)
	}
	all := func(store.TabRecord) bool { return true }
	if got := srv.findSessionsIn(pullLink, "", nil, true, all); len(got) != 2 {
		t.Errorf("an agent finds %+v", got)
	}
}

func mustPull(t *testing.T, text string) linkscan.AskedPull {
	t.Helper()
	asked, ok := linkscan.AsksPull(text)
	if !ok {
		t.Fatalf("%q isn't a pull request", text)
	}
	return asked
}
