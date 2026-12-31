package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/away"
	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const awayDay = 24 * 60 * 60

func TestAwayIsKeptOverARestart(t *testing.T) {
	setup(t)
	left := time.Date(2026, 12, 9, 18, 0, 0, 0, time.Local).Unix()
	var a awayState
	if a.used(left) {
		t.Fatal("the first use ever ends no time away")
	}
	a.save()
	var b awayState
	b.load()
	if o := b.offer(left + 2*awayDay); o != nil {
		t.Fatalf("two days is offered: %+v", o)
	}
	back := left + 15*awayDay
	if o := b.offer(back); o == nil || o.From != left || o.To != back {
		t.Fatalf("before a key, the offer is %+v", o)
	}
	if !b.used(back) || b.used(back+1) {
		t.Fatal("only the first key ends the time away")
	}
	b.save()
	var c awayState
	c.load()
	if o := c.offer(back + 60); o == nil || o.From != left || o.To != back {
		t.Fatalf("not looked at yet, the offer is %+v", o)
	}
	if from, to, none := c.open(back + 60); from != left || to != back || none {
		t.Fatalf("the page is about %d to %d, none %v", from, to, none)
	}
	if o := c.offer(back + 120); o != nil {
		t.Fatalf("once looked at it's offered again: %+v", o)
	}
	if from, _, none := c.open(back + 120); from != left || none {
		t.Fatal("opened again, it's about the same time away")
	}
	for at := back; at < back+20*awayDay; at += awayDay {
		c.used(at)
	}
	if from, to, none := c.open(back + 20*awayDay); !none || to-from != 7*awayDay {
		t.Fatalf("long after, it's about %d days, none %v", (to-from)/awayDay, none)
	}
}

func TestAwayWithABrokenFileSaysNothing(t *testing.T) {
	setup(t)
	if err := os.WriteFile(awayPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var a awayState
	a.load()
	if o := a.offer(time.Now().Unix()); o != nil {
		t.Fatalf("offered %+v", o)
	}
}

func TestAwayRemembersBranches(t *testing.T) {
	var a awayState
	both := map[string]string{"t1": "login", "t2": "basket"}
	a.sawBranches(1000, both, map[string]bool{"t1": true, "t2": true})
	a.change = false
	a.sawBranches(1060, both, map[string]bool{"t1": true, "t2": true})
	if a.change {
		t.Fatal("a tab that stays on its branch has the file written every minute")
	}
	a.sawBranches(1000+awayBranchEvery, nil, map[string]bool{"t1": true})
	if got := a.now.Branches; len(got) != 1 || got["t1"] != (awayBranch{"login", 1000}) {
		t.Fatalf("%v", got)
	}
	if !shortCommit("abc1234") || shortCommit("login") || shortCommit("feature") {
		t.Fatal("a commit checked out with no branch is told from a branch")
	}
}

func TestAwayRepoReadsMerges(t *testing.T) {
	dir := gitRepo(t, "login")
	gitIn(t, dir, "branch", "-f", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "sign in")
	tip := strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD"))
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "Merge login: sign in", "login")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "a fix")
	r, err := awayRepo(dir, time.Now().Add(-time.Hour).Unix())
	if err != nil {
		t.Fatal(err)
	}
	if r.Main != "main" || r.Tips["login"] != tip {
		t.Fatalf("%+v", r)
	}
	var said []string
	for _, c := range r.Commits {
		said = append(said, c.Subject)
		if (c.Merged != "") != strings.HasPrefix(c.Subject, "Merge") || c.Merged != "" && c.Merged != tip {
			t.Errorf("%+v", c)
		}
	}
	// What the branch brought in isn't listed by itself.
	if got := strings.Join(said, "|"); got != "a fix|Merge login: sign in|first" {
		t.Fatalf("commits %q", got)
	}
}

func TestAwayRepoSaysWhenGitCantAnswer(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	read, silent := awayRepos(away.Input{Projects: []away.Project{{Repo: dir}, {Repo: ""}}}, 0)
	if len(read) != 0 || len(silent) != 1 {
		t.Fatalf("read %v, silent %v", read, silent)
	}
}

// writeDecision writes a made-up record as the decisions plugin does.
func writeDecision(t testing.TB, folder, id string, more map[string]any) {
	t.Helper()
	d := map[string]any{"id": id, "title": "Question " + id, "state": "open", "section": "needs-you",
		"createdAt": "2026-12-10T10:00:00.000Z", "updatedAt": "2026-12-10T10:00:00.000Z"}
	for k, v := range more {
		d[k] = v
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(decisionsDir(), folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAwayReadsDecisions(t *testing.T) {
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	writeDecision(t, "shop", "d1", map[string]any{"session": "s1", "tab": "t1", "state": "sent", "supersedes": "d0",
		"options": []any{map[string]any{"label": "Blue"}, map[string]any{"label": "Red"}},
		"answer":  map[string]any{"option": 2, "text": "but darker", "answeredAt": "2026-12-11T10:00:00.000Z"}})
	writeDecision(t, "shop-replay", "d2", nil)
	if err := os.WriteFile(filepath.Join(decisionsDir(), "shop", "d3.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decisionsDir(), "shop", "session-d4.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, bad := readDecisions(decisionsDir())
	if len(got) != 1 || bad != 1 {
		t.Fatalf("%d read, %d bad", len(got), bad)
	}
	d := got[0]
	if d.Answer != "Red. but darker" || d.Conversation != "s1" || d.Tab != "t1" || d.Supersedes != "d0" ||
		d.AnsweredAt != time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("%+v", d)
	}
}

// An answer that's a whole draft or list says in a few words what was done.
func TestAwayReadsWhatADecisionsAnswerSays(t *testing.T) {
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	for id, answer := range map[string]map[string]any{
		"d1": {"text": "1. Flour\n2. Shelf", "order": []int{2, 1}, "says": "reordered, 1 item moved"},
		"d2": {"text": "Mend the shelf"},
		"d3": {"text": "Mend the shelf", "says": " "},
	} {
		writeDecision(t, "shop", id, map[string]any{"session": "s1", "tab": "t1", "state": "sent", "answer": answer})
	}
	got, bad := readDecisions(decisionsDir())
	if len(got) != 3 || bad != 0 {
		t.Fatalf("%d read, %d bad", len(got), bad)
	}
	for i, want := range []string{"reordered, 1 item moved", "Mend the shelf", "Mend the shelf"} {
		if got[i].Answer != want {
			t.Errorf("%s says %q, want %q", got[i].ID, got[i].Answer, want)
		}
	}
}

func TestAwayClosedOnPurpose(t *testing.T) {
	for reason, want := range map[string]bool{whyWindow: true, whyArchived: true, whyFinished: true, "close_tab": true,
		"close_tab, by tab Main (t1)": true, whyLost: false, whyQuit: false, whyInOut: false, whyUnseen: false, "": false,
		"its program exited with status 1": false, claudeGone + ", its program exited": false} {
		if got := onPurpose(reason); got != want {
			t.Errorf("%q: %v", reason, got)
		}
	}
}

// From the records on disk to what a window is sent.
func TestAwayPage(t *testing.T) {
	srv, ts, ids, _, at, p := lifeServer(t, "w")
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	id := ids["w"]
	left, back := lifeBase, lifeBase.Add(15*24*time.Hour)
	during := lifeBase.Add(5 * 24 * time.Hour)
	at.Store(0)
	srv.away.used(left.Unix())
	at.Store(int64(back.Sub(lifeBase) / time.Minute))

	inProject(ts, id, p.ID, "builder", "1B1", "Login page")
	ts.update(id, func(r *store.TabRecord) bool {
		r.Claude = &claude.Session{ID: "s1", State: claude.Done, Since: during}
		return true
	})
	if _, err := srv.postToForum(p.ID, work.Post{Kind: "status", Text: "Sign-in is done", From: work.From{Key: "1B1"}}); err != nil {
		t.Fatal(err)
	}
	b, err := srv.boardFor(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(board.Card{Title: "Add a way out", Column: "todo"}, during); err != nil {
		t.Fatal(err)
	}
	asked := during.UTC().Format(time.RFC3339)
	writeDecision(t, "shop", "d1", map[string]any{"session": "s1", "tab": id, "createdAt": asked, "updatedAt": asked})

	got := srv.awayPage()
	if !got.Read || got.None || got.From != left.Unix() || got.To != back.Unix() {
		t.Fatalf("it's about %+v", got)
	}
	if len(got.Projects) != 2 || got.Projects[1].Name != "Top level" {
		t.Fatalf("projects %+v", got.Projects)
	}
	pr := got.Projects[0]
	if len(pr.Left) != 1 || pr.Left[0].Text != "Add a way out" || len(pr.Questions) != 1 || pr.Questions[0].Why != "" || pr.Finished {
		t.Fatalf("%+v", pr)
	}
	if len(pr.Facts) == 0 || pr.Facts[0].Kind != away.Finished || !strings.HasPrefix(pr.Facts[0].Text, "Login page: ") {
		t.Fatalf("facts %+v", pr.Facts)
	}
}

// A window opened as the server starts asks before its sessions are back.
func TestAwayPageHasTheSessionsStillComingBack(t *testing.T) {
	srv, ts, _, _, _, p := lifeServer(t)
	t.Setenv("INOUT_DECISIONS_DIR", t.TempDir())
	ts.mu.Lock()
	for id, state := range map[string]claude.State{"t1": claude.Working, "t2": claude.NeedsYou, "t3": claude.Done} {
		ts.pending[id] = store.TabRecord{ID: id, Name: id, Kind: "claude", ProjectID: p.ID, Claude: &claude.Session{ID: "s" + id, State: state}}
		ts.returning[id] = true
	}
	ts.mu.Unlock()
	t.Cleanup(func() {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		clear(ts.pending)
		clear(ts.returning)
		clear(ts.heldAside)
	})
	// Their programs have gone: one saved as working isn't, and what one asked
	// is only what InOut last heard.
	first := srv.awayPage()
	if !strings.Contains(strings.Join(first.Missing, "\n"), "still coming back after InOut started, so what they're doing isn't here: 3.") {
		t.Fatalf("missing: %q", first.Missing)
	}
	for _, pr := range first.Projects {
		if pr.ID != p.ID {
			continue
		}
		if len(pr.Left) != 0 || len(pr.Questions) != 1 || pr.Finished {
			t.Fatalf("%+v", pr)
		}
		if !strings.Contains(pr.Questions[0].Source, "last heard from it") {
			t.Fatalf("said as if it's so now: %q", pr.Questions[0].Source)
		}
	}
	ts.mu.Lock()
	delete(ts.pending, "t1")
	delete(ts.pending, "t2")
	delete(ts.returning, "t1")
	delete(ts.returning, "t2")
	ts.heldAside["t5"] = store.TabRecord{ID: "t5", Name: "t5", Kind: "claude", ProjectID: p.ID, Claude: &claude.Session{ID: "st5", State: claude.NeedsYou, NeedsYou: "Which font"}}
	ts.heldAside["t4"] = store.TabRecord{ID: "t4", Name: "t4", Kind: "claude", ProjectID: p.ID, Claude: &claude.Session{ID: "st4", State: claude.Working}}
	ts.mu.Unlock()
	if err := os.MkdirAll(filepath.Join(decisionsDir(), "shop"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decisionsDir(), "shop", "session-st5.json"), []byte(`{"summary":"The font is half done"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	list, _, unheard, _ := srv.awayTabs()
	for _, s := range srv.awaySessions(list, unheard, nil) {
		if s.ID == "t5" && s.Summary != "The font is half done" {
			t.Fatalf("its agent's summary isn't there: %+v", s)
		}
	}
	page := srv.awayPage()
	if !strings.Contains(strings.Join(page.Missing, "\n"), "can't reach until it next starts, so what they're doing isn't here: 2.") {
		t.Fatalf("missing: %q", page.Missing)
	}
	for _, pr := range page.Projects {
		// One is still on its way, and two are held aside: one that was
		// working, which it may not be now, and one waiting on the user.
		if pr.ID == p.ID && (pr.Finished || len(pr.Left) != 0 || len(pr.Questions) != 1) {
			t.Fatalf("%+v", pr)
		}
	}
}

func TestAwayIsOfferedToAWindowAndNotAgain(t *testing.T) {
	dir := setup(t)
	left := time.Now().Add(-15 * 24 * time.Hour).Unix()
	if err := os.WriteFile(awayPath(), fmt.Appendf(nil, `{"last":%d}`, left), 0o600); err != nil {
		t.Fatal(err)
	}
	runServer(t, dir)
	c, other := dial(t), dial(t)
	c.hello()
	offer := c.next("the offer", isType(protocol.TypeAway))
	if offer.Away == nil || offer.Away.Read || offer.Away.From != left {
		t.Fatalf("offered %+v", offer.Away)
	}
	other.hello()
	other.next("its offer", isType(protocol.TypeAway))
	// A page that opened by itself is read without that being the user back.
	c.send(protocol.Message{Type: protocol.TypeAway, Away: offer.Away})
	if page := c.next("the page, read by itself", isType(protocol.TypeAway)); page.Away == nil || !page.Away.Read || page.Away.From != left {
		t.Fatalf("the page is %+v", page.Away)
	}
	late := dial(t)
	late.hello()
	if o := late.next("still offered", isType(protocol.TypeAway)); o.Away == nil || o.Away.From != left {
		t.Fatalf("offered %+v", o.Away)
	}
	// Nor is a window asking for the main harness it opens on.
	c.send(protocol.Message{Type: protocol.TypeHarness, ID: "harness-1"})
	c.next("the harness's answer", func(m protocol.Message) bool { return m.ID == "harness-1" })
	later := dial(t)
	later.hello()
	if o := later.next("the same offer", isType(protocol.TypeAway)); o.Away == nil || o.Away.From != left || o.Away.To < offer.Away.To {
		t.Fatalf("offered %+v", o.Away)
	}
	if f, err := os.ReadFile(awayPath()); err != nil || strings.Contains(string(f), `"from"`) {
		t.Fatalf("away.json says the user is back: %s, %v", f, err)
	}
	c.send(protocol.Message{Type: protocol.TypeAway})
	if page := c.next("the page", isType(protocol.TypeAway)); page.Away == nil || !page.Away.Read || page.Away.From != left {
		t.Fatalf("the page is %+v", page.Away)
	}
	if gone := other.next("that it has been opened", isType(protocol.TypeAway)); gone.Away != nil {
		t.Fatalf("the other window is told %+v", gone.Away)
	}
}

// The spec's limit: 500ms for 12 projects and 2,000 decisions, git aside.
func BenchmarkAwayDigest(b *testing.B) {
	dir := b.TempDir()
	b.Setenv("INOUT_STATE_DIR", dir)
	b.Setenv("INOUT_CONFIG_DIR", dir)
	b.Setenv("INOUT_DECISIONS_DIR", filepath.Join(dir, "decisions"))
	ws, err := work.Open(paths.ProjectsFile())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	in := away.Input{From: now.Add(-15 * 24 * time.Hour).Unix(), To: now.Unix(), Posts: map[string][]work.Post{}, Cards: map[string][]board.Card{}}
	for i := range 12 {
		p, err := ws.Create(fmt.Sprintf("Project %d", i), "", now)
		if err != nil {
			b.Fatal(err)
		}
		if err := os.MkdirAll(paths.ProjectDir(p.ID), 0o700); err != nil {
			b.Fatal(err)
		}
		f, err := work.OpenForum(paths.ProjectDir(p.ID))
		if err != nil {
			b.Fatal(err)
		}
		for j := range 100 {
			if _, err := f.Post(work.Post{Kind: "status", Text: strings.Repeat("a line of a post\n", 40), From: work.From{Key: "1A1"}}, now.Add(-time.Duration(j)*time.Hour)); err != nil {
				b.Fatal(err)
			}
		}
		in.Projects = append(in.Projects, away.Project{ID: p.ID, Name: p.Name})
		in.Sessions = append(in.Sessions, away.Session{ID: fmt.Sprint("t", i), Conversation: fmt.Sprint("s", i), Name: "Login page", Project: p.ID, State: "done", Since: now.Unix(), Open: true})
	}
	for i := range 2000 {
		writeDecision(b, "shop", fmt.Sprint("d", i+1), map[string]any{"session": fmt.Sprint("s", i%12), "scenario": strings.Repeat("what someone sees ", 200)})
	}
	b.ResetTimer()
	for range b.N {
		in.Decisions, _ = readDecisions(decisionsDir())
		for _, p := range in.Projects {
			f, err := work.OpenForum(paths.ProjectDir(p.ID))
			if err != nil {
				b.Fatal(err)
			}
			if in.Posts[p.ID], err = f.Read("", ""); err != nil {
				b.Fatal(err)
			}
		}
		clean(&in)
		if out := away.Build(in); len(out.Projects) != 12 {
			b.Fatalf("%d projects", len(out.Projects))
		}
	}
}
