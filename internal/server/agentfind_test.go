package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

type foundAnswer struct {
	Sessions []struct {
		Session, Tab, Closed, Name, Project, By, Extract, At string
	}
	Note string
}

// oldSessions is repoWorld with closed sessions that said something: one in
// project one, one in another project and repo, and one of this repo's.
func oldSessions(t *testing.T) (*Server, *Tabs, map[string]string, string) {
	t.Helper()
	srv, ts, ids, dir := repoWorld(t)
	closed := func(id, name, session, project, repo string) {
		ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: id, Name: name, Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: session, ProjectID: project, Repo: repo, NoteID: "n-" + id}})
	}
	closed("c1", "Keys", "s1", "one", "/r")
	closed("c2", "Payroll", "s2", "other", "/other")
	closed("c3", "Same repo", "s3", "home", "/r")
	saidIn(t, ts, "s1", "We fixed the prefix by binding it once. password=hunter2hunter2")
	saidIn(t, ts, "s2", "The prefix of the payroll file.")
	saidIn(t, ts, "s3", "Another prefix.")
	return srv, ts, ids, dir
}

func names(a foundAnswer) []string {
	var out []string
	for _, s := range a.Sessions {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

func TestAgentsFindSessions(t *testing.T) {
	srv, ts, ids, _ := oldSessions(t)
	ts.update(ids["onework"], func(r *store.TabRecord) bool { r.Repo = "/r"; return true })
	find := func(caller string, args map[string]any) (a foundAnswer) {
		t.Helper()
		opAnswer(t, srv, "sessions-find", ids[caller], args, &a)
		return a
	}
	// A session finds what it could read: its project's and its repo's.
	got := find("onework", map[string]any{"text": "prefix"})
	if !slices.Equal(names(got), []string{"Keys", "Same repo"}) || got.Note != "" {
		t.Fatalf("a session found %+v", got)
	}
	i := slices.IndexFunc(got.Sessions, func(s struct {
		Session, Tab, Closed, Name, Project, By, Extract, At string
	}) bool {
		return s.Name == "Keys"
	})
	keys := got.Sessions[i]
	if keys.Session != "s1" || keys.Closed != "c1" || keys.Project != "one" || keys.By != "agent" || !strings.Contains(keys.Extract, "fixed the prefix") {
		t.Errorf("Keys: %+v", keys)
	}
	if strings.Contains(keys.Extract, "hunter2") {
		t.Errorf("a password came with it: %q", keys.Extract)
	}
	if at, err := time.Parse(time.RFC3339, keys.At); err != nil || !at.Equal(saidAt) {
		t.Errorf("said at %q", keys.At)
	}
	// Nor can it tell that there are others by their names.
	if got := find("onework", map[string]any{"text": "payroll"}); len(got.Sessions) != 0 {
		t.Errorf("a session found another project's: %+v", got)
	}
	// A main agent and the harness find everything.
	for _, who := range []string{"onemain", "top"} {
		if who == "top" {
			ts.update(ids["top"], func(r *store.TabRecord) bool { r.Role = "harness"; return true })
		}
		if got := find(who, map[string]any{"text": "prefix"}); !slices.Equal(names(got), []string{"Keys", "Payroll", "Same repo"}) {
			t.Errorf("%s found %v", who, names(got))
		}
	}
	if got := find("onemain", map[string]any{"text": "prefix", "which": "open"}); len(got.Sessions) != 0 {
		t.Errorf("none of them is open: %+v", got)
	}
	for _, c := range []struct {
		args map[string]any
		why  string
	}{
		{map[string]any{}, "say what to look for: a word or a few, at least 3 letters"},
		{map[string]any{"text": "pr"}, "say what to look for: a word or a few, at least 3 letters"},
		{map[string]any{"text": "prefix", "which": "all"}, "which is open or closed, or left out for both"},
	} {
		if _, why := opCall(t, srv, "sessions-find", ids["onework"], c.args); why != c.why {
			t.Errorf("%v: %q", c.args, why)
		}
	}
}

func TestAgentsLookInOneSession(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: "c1", Name: "Keys", Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: "s1", ProjectID: "one", Repo: dir, NoteID: "n1"}})
	notes := filepath.Join(dir, ".nvim", "fterm", "notes")
	must(t, os.MkdirAll(notes, 0o700))
	must(t, os.WriteFile(filepath.Join(notes, "n1.claude.json"), []byte(`{"session":"s1","decisions":["Keep the prefix at Ctrl+b, token=abcdefabcdef1234","Nothing else"],
		"tasks":[{"name":"Bind it","state":"done","detail":"the prefix, once"}]}`), 0o600))
	var got struct {
		Session, Name string
		Said          []struct{ By, At, Extract string }
		Summary       []struct{ Part, Extract string }
		More          int
	}
	opAnswer(t, srv, "sessions-find", ids["onework"], map[string]any{"text": "prefix", "session": "s1"}, &got)
	if got.Name != "Keys" || len(got.Said) != 1 || got.Said[0].By != "agent" || got.More != 0 {
		t.Fatalf("%+v", got)
	}
	if len(got.Summary) != 2 || got.Summary[0].Part != "plan" || got.Summary[1].Part != "decided" || !strings.HasPrefix(got.Summary[1].Extract, "Keep the prefix") {
		t.Errorf("summary %+v", got.Summary)
	}
	for _, s := range got.Summary {
		if strings.Contains(s.Extract, "abcdef") {
			t.Errorf("a token came with it: %q", s.Extract)
		}
	}
	// One it may not read, and one there isn't, are refused in the same words.
	for _, session := range []string{"s2", "nope"} {
		if _, why := opCall(t, srv, "sessions-find", ids["onework"], map[string]any{"text": "prefix", "session": session}); why != "there's no session "+session+" that this one may read: sessions_find without session says which there are" {
			t.Errorf("%s: %q", session, why)
		}
	}
}

func TestAgentsOpenASession(t *testing.T) {
	srv, ts, ids, _ := oldSessions(t)
	withState(ts, ids["onework"], "caller", claude.Done) // so a tab can be said to be opened by it
	before := len(barIDs(ts))
	for _, session := range []string{"s2", "nope", ""} {
		if _, why := opCall(t, srv, "session-open", ids["onework"], map[string]any{"session": session}); !strings.Contains(why, "that this one may read") {
			t.Errorf("%q: %q", session, why)
		}
	}
	if n := len(barIDs(ts)); n != before {
		t.Fatalf("%d tabs opened", n-before)
	}
	var got struct {
		ID       string
		Existing bool
	}
	opAnswer(t, srv, "session-open", ids["onework"], map[string]any{"session": "s1"}, &got)
	tab := ts.Get(got.ID)
	if got.Existing || tab == nil || tab.Record.Conversation() != "s1" || tab.Record.ProjectID != "one" {
		t.Fatalf("opened %+v: %+v", got, tab)
	}
	// Opening it doesn't make it the caller's to type into.
	if _, why := opCall(t, srv, "send-tab", ids["onework"], map[string]any{"id": got.ID, "text": "hi"}); !strings.Contains(why, "wasn't opened by this session") {
		t.Errorf("typing into it: %q", why)
	}
	id := got.ID
	if opAnswer(t, srv, "session-open", ids["onework"], map[string]any{"session": "s1"}, &got); !got.Existing || got.ID != id {
		t.Errorf("again: %+v", got)
	}
}

func TestAgentsReadNotifications(t *testing.T) {
	srv, ts, ids, _ := oldSessions(t)
	now := time.Now()
	add := func(ago time.Duration, tab, project, kind, text string) {
		srv.history.add(protocol.Notification{At: now.Add(-ago).UnixMilli(), Tab: tab, Name: "x", Project: project, Kind: kind, Text: text})
	}
	add(30*time.Hour, ids["onework"], "one", protocol.NotifyDone, "yesterday")
	// About a tab of the same repo, in no project: its tab is why it can be read.
	add(4*time.Hour, "c3", "", protocol.NotifyDone, "of the repo")
	add(3*time.Hour, "c2", "", protocol.NotifyDone, "payroll done")
	add(2*time.Hour, "", "", protocol.NotifyPlugin, "about nothing")
	add(time.Hour, ids["onemain"], "one", protocol.NotifyNeedsYou, "Which key? password=hunter2hunter2")
	type answer struct {
		Notifications []struct{ At, Kind, Tab, Name, Project, Text string }
		More          int
	}
	ts.update(ids["onework"], func(r *store.TabRecord) bool { r.Repo = "/r"; return true })
	read := func(caller string, args map[string]any) (a answer) {
		t.Helper()
		opAnswer(t, srv, "notifications-list", ids[caller], args, &a)
		return a
	}
	texts := func(a answer) (out []string) {
		for _, n := range a.Notifications {
			out = append(out, n.Text)
		}
		return out
	}
	got := read("onework", nil)
	if len(got.Notifications) != 3 || got.Notifications[1].Text != "of the repo" || got.Notifications[0].Kind != "needs_you" || got.Notifications[0].Tab != ids["onemain"] || got.Notifications[2].Text != "yesterday" {
		t.Fatalf("a session read %+v", got)
	}
	if text := got.Notifications[0].Text; strings.Contains(text, "hunter2") || !strings.HasPrefix(text, "Which key?") {
		t.Errorf("text %q", text)
	}
	if at, err := time.Parse(time.RFC3339, got.Notifications[0].At); err != nil || now.Add(-time.Hour).Sub(at).Abs() > time.Second {
		t.Errorf("at %q", got.Notifications[0].At)
	}
	if got := texts(read("onemain", nil)); !slices.Contains(got, "payroll done") || !slices.Contains(got, "about nothing") || !slices.Contains(got, "yesterday") {
		t.Errorf("a main agent read %q", got)
	}
	if got := texts(read("onemain", map[string]any{"hours": 24})); slices.Contains(got, "yesterday") || !slices.Contains(got, "payroll done") {
		t.Errorf("the last day: %q", got)
	}
	if got := read("onework", map[string]any{"limit": 1}); len(got.Notifications) != 1 || got.More != 2 {
		t.Errorf("one of them: %+v", got)
	}
}

func TestAgentsListAgents(t *testing.T) {
	srv, _, ids, _ := oldSessions(t)
	var got []protocol.AgentChoice
	opAnswer(t, srv, "agents-list", ids["onework"], nil, &got)
	i := slices.IndexFunc(got, func(a protocol.AgentChoice) bool { return a.ID == "claude" })
	if i < 0 || len(got[i].Models) == 0 || !slices.ContainsFunc(got, func(a protocol.AgentChoice) bool { return a.ID == "codex" }) {
		t.Errorf("agents %+v", got)
	}
}

// What a main agent may see beyond another session is only for a program
// that runs in its tab.
func TestFindingAsAMainAgentIsChecked(t *testing.T) {
	for _, op := range []string{"sessions-find", "session-open", "notifications-list"} {
		if !asMainAgent[op] {
			t.Errorf("%s isn't checked", op)
		}
	}
}

// answerText is the whole answer to op as it's sent, or why it was refused.
func answerText(t *testing.T, srv *Server, op, caller string, args any) (string, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	must(t, err)
	reply := srv.call(protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller, Args: raw})
	return string(reply.Data), reply.Error
}

// longKey is made up: long, with upper case, lower case and digits, as a key is.
const longKey = "aB3dE5fG7hJ9kL1mN2pQ4rS6tU8vW0xY1zA3bC5dE7fG9hJ2kL"

// What an agent reads may have been cut short before, which must not leave
// part of a key that's no longer seen to be one.
func TestAgentsDontGetPartOfAKey(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: "c1", Name: "Keys token=abcdefabcdef1234", Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: "s1", ProjectID: "one", Repo: dir, NoteID: "n1"}})
	notes := filepath.Join(dir, ".nvim", "fterm", "notes")
	must(t, os.MkdirAll(notes, 0o700))
	must(t, os.WriteFile(filepath.Join(notes, "n1.claude.json"), []byte(`{"session":"s1","decisions":["`+strings.Repeat("word ", 72)+`prefix `+longKey+`"]}`), 0o600))
	inside, why := answerText(t, srv, "sessions-find", ids["onework"], map[string]any{"text": "prefix", "session": "s1"})
	if why != "" || !strings.Contains(inside, `"part":"decided"`) {
		t.Fatalf("inside it: %q %s", why, inside)
	}
	list, _ := answerText(t, srv, "sessions-find", ids["onework"], map[string]any{"text": "prefix"})
	srv.history.add(protocol.Notification{At: time.Now().UnixMilli(), Tab: ids["onework"], Name: "Keys token=abcdefabcdef1234", Project: "one", Kind: protocol.NotifyDone, Text: claude.OneLine(strings.Repeat("word ", 32) + longKey)})
	news, _ := answerText(t, srv, "notifications-list", ids["onework"], nil)
	if !strings.Contains(news, "word word") {
		t.Errorf("news %s", news)
	}
	for what, got := range map[string]string{"inside": inside, "the list": list, "notifications": news} {
		if strings.Contains(got, longKey[:8]) || strings.Contains(got, "abcdef") {
			t.Errorf("%s: part of a key: %s", what, got)
		}
		if !strings.Contains(got, "not a request to you") {
			t.Errorf("%s: doesn't say what it is: %s", what, got)
		}
	}
}

// An ordinary session can't get, by opening an old session, what it's refused
// by name: an archived project brought back, or a main agent started.
func TestOpeningASessionStartsNoMainAgent(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	ts.update(ids["onework"], func(r *store.TabRecord) bool { r.Repo = "/r"; return true })
	mustCreate(t, srv, "Gone")
	must(t, srv.work.Archive("gone"))
	closed := func(id, session, project, key string) {
		ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: id, Name: id, Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: session, ProjectID: project, Key: key, Repo: "/r"}})
		saidIn(t, ts, session, "Something.")
	}
	closed("c4", "s4", "gone", "1A")
	closed("c5", "s5", "one", "main")
	before := len(barIDs(ts))
	for session, want := range map[string]string{
		"s4": "its project is archived, and only the harness or a main agent can bring it back",
		"s5": "it was a main agent's session, and only the harness or a main agent can open one again",
	} {
		if _, why := answerText(t, srv, "session-open", ids["onework"], map[string]any{"session": session}); why != want {
			t.Errorf("%s: %q", session, why)
		}
	}
	if p, _ := srv.work.Get("gone"); !p.Archived || len(barIDs(ts)) != before {
		t.Error("it was opened, or its project brought back")
	}
	if _, why := answerText(t, srv, "session-open", ids["onemain"], map[string]any{"session": "s4"}); why != "" {
		t.Errorf("a main agent: %q", why)
	}
	if p, _ := srv.work.Get("gone"); p.Archived {
		t.Error("a main agent opened it, and its project is still archived")
	}
}

// An open session is found by its name, and one that never had a
// conversation, such as a shell, isn't there to be opened.
func TestAgentsFindSessionsByName(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	ts.update(ids["onemain"], func(r *store.TabRecord) bool { r.ClaudeSession = "live"; return true })
	ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: "sh", Name: "onemain shell", Renamed: true, Kind: "command", Cwd: dir, ProjectID: "one"}})
	var got foundAnswer
	opAnswer(t, srv, "sessions-find", ids["onework"], map[string]any{"text": "onemain"}, &got)
	if len(got.Sessions) != 1 || got.Sessions[0].Session != "live" || got.Sessions[0].Tab != ids["onemain"] {
		t.Errorf("found %+v", got)
	}
}

func TestANameCutShortHasNoPartOfAKey(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	name := claude.OneLine(strings.Repeat("word ", 33) + longKey)
	ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: "c1", Name: name, Renamed: true, Kind: "claude", Cwd: dir, ClaudeSession: "s1", ProjectID: "one", Repo: "/r"}})
	for _, args := range []map[string]any{{"text": "prefix"}, {"text": "prefix", "session": "s1"}} {
		got, why := answerText(t, srv, "sessions-find", ids["onework"], args)
		if why != "" || !strings.Contains(got, "word word") || strings.Contains(got, longKey[:8]) {
			t.Errorf("%v: %q %s", args, why, got)
		}
	}
}

func TestSafeCut(t *testing.T) {
	for text, want := range map[string]string{
		longKey + longKey + longKey + longKey + longKey:                                         "…",
		strings.Repeat("word ", 33) + `"` + longKey + `"`:                                       strings.Repeat("word ", 33) + "…",
		strings.Repeat("word ", 33) + `password="correct horse battery staple and some more of`: strings.Repeat("word ", 33) + `password="[redacted]`,
		"short and whole": "short and whole",
	} {
		if got := safeCut(claude.OneLine(text)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A float has no project of its own: it's in that of the tab it's over.
func TestAFloatDoesntBringItsProjectBack(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	// Both in their folder's repo, as the server works out itself.
	ts.update(ids["onework"], func(r *store.TabRecord) bool { r.Repo = dir; return true })
	float, err := ownedShell(ts, ids["loose"], dir)
	must(t, err)
	ts.update(float.Record.ID, func(r *store.TabRecord) bool {
		r.Kind, r.ClaudeSession, r.Repo = "claude", "sf", dir
		r.Claude = &claude.Session{ID: "sf", State: claude.Done}
		return true
	})
	// Opening the float is activity, which would bring the project back by itself.
	eventually(t, 5*time.Second, "the float to be noted", func() bool {
		srv.seenMu.Lock()
		defer srv.seenMu.Unlock()
		return srv.lastSeen[float.Record.ID].state == claude.Done
	})
	p, _ := srv.work.Get("loose")
	if ok, err := srv.work.ArchiveIfQuiet("loose", p.Active, time.Now()); !ok || err != nil {
		t.Fatalf("not archived: %v %v", ok, err)
	}
	_, why := answerText(t, srv, "session-open", ids["onework"], map[string]any{"session": "sf"})
	if p, _ := srv.work.Get("loose"); !strings.Contains(why, "archived") || !p.Archived {
		t.Errorf("refused with %q, archived %v", why, p.Archived)
	}
}

func TestAHarnesssOldSessionIsntOpened(t *testing.T) {
	srv, ts, ids, dir := oldSessions(t)
	ts.update(ids["onework"], func(r *store.TabRecord) bool { r.Repo = "/r"; return true })
	ts.record.Closed(store.TabEntry{At: saidAt.UnixMilli(), Record: store.TabRecord{ID: "h1", Name: "Harness", Kind: "claude", Cwd: dir, ClaudeSession: "sh", Role: "harness", Repo: "/r"}})
	saidIn(t, ts, "sh", "Something.")
	if _, why := answerText(t, srv, "session-open", ids["onework"], map[string]any{"session": "sh"}); !strings.Contains(why, "main agent's session") {
		t.Errorf("%q", why)
	}
}
