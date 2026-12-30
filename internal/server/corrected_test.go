package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// say posts as tab with args, and gives the post's id and what else was said.
func say(t *testing.T, srv *Server, tab string, args map[string]any) (id, more string) {
	t.Helper()
	id, more, err := trySay(srv, tab, args)
	if err != nil {
		t.Fatalf("posting %v: %v", args, err)
	}
	return id, more
}

func trySay(srv *Server, tab string, args map[string]any) (id, more string, err error) {
	if args["kind"] == nil {
		args["kind"] = "status"
	}
	raw, _ := json.Marshal(args)
	got, err := srv.calls["forum-post"](tab, raw)
	if err != nil {
		return "", "", err
	}
	id, more, _ = strings.Cut(got.(string), ", ")
	return id, more, nil
}

// hooked is what tab's next hook tells it: the ids of its posts, and the
// corrections, all then marked as given.
func hooked(t *testing.T, srv *Server, tab string) (posts, told string) {
	t.Helper()
	got, err := srv.calls["forum-pending"](tab, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := got.(forumPending)
	var ids, texts []string
	for _, p := range f.Posts {
		ids = append(ids, p.ID)
	}
	for _, c := range f.Corrected {
		texts = append(texts, c.Text)
	}
	raw, _ := json.Marshal(map[string]any{"ids": ids, "corrected": f.Corrected})
	if _, err := srv.calls["forum-delivered"](tab, raw); err != nil {
		t.Fatal(err)
	}
	return strings.Join(ids, " "), strings.Join(texts, "\n")
}

// forgetOffers is offerFor passing.
func forgetOffers(srv *Server, project string) {
	pf, _ := srv.forumFor(project)
	pf.mu.Lock()
	defer pf.mu.Unlock()
	pf.offered = nil
}

// threeSessions is a forum with 1A1, 1B1 and 1C1, all working.
func threeSessions(t *testing.T) (srv *Server, ts *Tabs, a, b, c string) {
	t.Helper()
	srv, ts, dir := forumServer(t)
	a, _ = sessionTab(t, ts, dir, "1A1", claude.Working)
	b, _ = sessionTab(t, ts, dir, "1B1", claude.Working)
	c, _ = sessionTab(t, ts, dir, "1C1", claude.Working)
	return srv, ts, a, b, c
}

// 1A1 posts, 1B1 reads it and 1A1 corrects it: 1B1 is told once, also after a
// restart, and 1C1, who never read it, isn't.
func TestReadersAreToldOnceOfACorrection(t *testing.T) {
	srv, ts, a, b, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Drawing the map is twice as fast.", "affects": []string{"1B"}})
	if got, _ := hooked(t, srv, b); got != p {
		t.Fatalf("1B1 was given %q", got)
	}
	fix, more := say(t, srv, a, map[string]any{"text": "It's about a fifth faster.", "corrects": p, "wrong": "twice as fast"})
	if !strings.Contains(more, "1B1") || strings.Contains(more, "1C1") {
		t.Errorf("1A1 was told %q", more)
	}
	if got := forumPosts(t)[1]; got.Corrects != p || got.ReplyTo != p || got.Wrong != "twice as fast" || len(got.Affects) != 0 {
		t.Errorf("the correction is kept as %+v", got)
	}
	got, err := srv.calls["forum-pending"](b, nil) // a hook whose print is lost
	if err != nil || len(got.(forumPending).Corrected) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	if posts, told := hooked(t, srv, b); posts+told != "" {
		t.Errorf("a hook at the same moment was given %q and %q too", posts, told)
	}
	forgetOffers(srv, forumProject)
	posts, told := hooked(t, srv, b)
	if want := p + ` by 1A1 Work on 1A1 said "twice as fast". Now (` + fix + `): It's about a fifth faster.`; posts != "" || told != want {
		t.Errorf("1B1 was given %q and told\n%q, want\n%q", posts, told, want)
	}
	for name, tab := range map[string]string{"1A1": a, "1B1": b, "1C1": c} {
		if posts, told := hooked(t, srv, tab); posts+told != "" {
			t.Errorf("%s was then given %q and told %q", name, posts, told)
		}
	}
	restarted := newServer(ts, "")
	t.Cleanup(restarted.close)
	if posts, told := hooked(t, restarted, b); posts+told != "" {
		t.Errorf("after a restart 1B1 was given %q and told %q", posts, told)
	}
}

// Reading a post with forum_read counts, a one-line summary of it too, and a
// post read once it's corrected says so, which is being told.
func TestForumReadIsReading(t *testing.T) {
	srv, _, a, b, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast."})
	forumLines(t, srv, b, `{}`)
	fix, _ := say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p})
	if got := forumLines(t, srv, c, `{"id":"`+p+`"}`)[0]; fmt.Sprint(got["corrected"]) != "["+fix+": A fifth faster.]" || got["text"] != "Twice as fast." {
		t.Errorf("read later, it is %v", got)
	}
	if _, told := hooked(t, srv, c); told != "" {
		t.Errorf("1C1, who read both, was told %q", told)
	}
	if _, told := hooked(t, srv, b); !strings.Contains(told, `said "Twice as fast"`) {
		t.Errorf("1B1 was told %q", told)
	}

	short := shortPost{ID: p}
	pf, _ := srv.forumFor(forumProject)
	fixes, _ := pf.fixes()
	if got := srv.readBy(c, pf, fixes, []any{short})[0].(shortPost); len(got.Corrected) != 1 {
		t.Errorf("a line on it doesn't say it was corrected: %+v", got)
	}
}

// One who was sent the post but hasn't had it gets both at once, and one named
// by the correction is given it as any post, and not told as well.
func TestCorrectedBeforeItWasRead(t *testing.T) {
	srv, _, a, b, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast.", "affects": []string{"1B"}})
	fix, _ := say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p, "affects": []string{"1C"}})
	if posts, told := hooked(t, srv, b); posts != p || !strings.Contains(told, "A fifth faster.") {
		t.Errorf("1B1 was given %q and told %q", posts, told)
	}
	if posts, told := hooked(t, srv, c); posts != fix || told != "" {
		t.Errorf("1C1 was given %q and told %q", posts, told)
	}
	if posts, told := hooked(t, srv, b); posts+told != "" {
		t.Errorf("1B1 was then given %q and told %q", posts, told)
	}
}

// A correction taken back by another is skipped by who hasn't had it: they're
// told once, with the words they read. Who had it is told of the next one.
func TestACorrectionOfACorrection(t *testing.T) {
	srv, _, a, b, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast.", "affects": []string{"1B", "1C"}})
	hooked(t, srv, b)
	hooked(t, srv, c)
	first, _ := say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p})
	hooked(t, srv, b)
	second, _ := say(t, srv, a, map[string]any{"text": "No faster at all.", "corrects": first})
	if _, told := hooked(t, srv, b); told != first+` by 1A1 Work on 1A1 said "A fifth faster". Now (`+second+`): No faster at all.` {
		t.Errorf("1B1 was told %q", told)
	}
	if _, told := hooked(t, srv, c); told != p+` by 1A1 Work on 1A1 said "Twice as fast". Now (`+second+`): No faster at all.` {
		t.Errorf("1C1 was told %q", told)
	}
	if _, told := hooked(t, srv, c); told != "" {
		t.Errorf("1C1 was then told %q", told)
	}
}

// Of several corrections of one post only the ones that hold are told, however
// tab came by what it knows.
func TestAReplacedCorrectionIsntTold(t *testing.T) {
	srv, _, a, b, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast.", "affects": []string{"1B", "1C"}})
	hooked(t, srv, b)
	hooked(t, srv, c)
	say(t, srv, a, map[string]any{"text": "Thrice as fast.", "corrects": p, "wrong": "Twice"})
	say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p})
	last, _ := say(t, srv, a, map[string]any{"text": "No faster.", "corrects": p, "affects": []string{"1C"}})
	if _, told := hooked(t, srv, b); told != p+` by 1A1 Work on 1A1 said "Twice as fast". Now (`+last+`): No faster.` {
		t.Errorf("1B1 was told %q", told)
	}
	if posts, told := hooked(t, srv, c); posts != last || told != "" {
		t.Errorf("1C1, whom the last one names, was given %q and told %q", posts, told)
	}
	for _, tab := range []string{b, c} {
		if _, told := hooked(t, srv, tab); told != "" {
			t.Errorf("then told %q", told)
		}
	}
}

// One who read only a correction is told what took its place, and a correction
// that no longer holds can't be corrected.
func TestWhoReadOnlyTheCorrection(t *testing.T) {
	srv, _, a, _, c := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast."})
	fix, _ := say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p, "affects": []string{"1C"}})
	hooked(t, srv, c)
	last, more := say(t, srv, a, map[string]any{"text": "No faster.", "corrects": p})
	if !strings.Contains(more, "1C1") {
		t.Errorf("the author was told %q", more)
	}
	if _, _, err := trySay(srv, a, map[string]any{"text": "A tenth.", "corrects": fix}); err == nil || !strings.Contains(err.Error(), last+" took its place") {
		t.Errorf("correcting the old one: %v", err)
	}
	if _, told := hooked(t, srv, c); told != fix+` by 1A1 Work on 1A1 said "A fifth faster". Now (`+last+`): No faster.` {
		t.Errorf("1C1 was told %q", told)
	}
	pf, _ := srv.forumFor(forumProject)
	if got := srv.toldOf(pf)[fix]; len(got.Waiting) != 0 {
		t.Errorf("still waiting for the old one: %+v", got)
	}
}

// An agent whose prompts bring no posts isn't said to be told.
func TestAnotherAgentIsntSaidToBeTold(t *testing.T) {
	srv, ts, a, b, _ := threeSessions(t)
	ts.update(b, func(r *store.TabRecord) bool { r.Kind = agentKind; return true })
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast."})
	forumLines(t, srv, b, `{}`)
	if _, more := say(t, srv, a, map[string]any{"text": "A fifth.", "corrects": p}); !strings.Contains(more, "can't be told by InOut: 1B1") || strings.Contains(more, "next prompt") {
		t.Errorf("the author was told %q", more)
	}
}

func TestOnlyYourOwnPostIsCorrected(t *testing.T) {
	srv, _, a, b, _ := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast."})
	for want, args := range map[string]map[string]any{
		"only its author":      {"text": "No.", "corrects": p},
		"no post is called p9": {"text": "No.", "corrects": "p9"},
		"give the post":        {"text": "No.", "wrong": "fast"},
	} {
		if _, _, err := trySay(srv, b, args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, _, err := trySay(srv, a, map[string]any{"text": "No.", "corrects": p, "wrong": "ten times"}); err == nil || !strings.Contains(err.Error(), `doesn't have the words "ten times"`) {
		t.Errorf("words it hasn't: %v", err)
	}
	if n := len(forumPosts(t)); n != 1 {
		t.Errorf("%d posts were written", n)
	}
}

// A tab keeps what it read and wrote when it's closed and reopened.
func TestAReopenedTabsCorrections(t *testing.T) {
	srv, _, a, b, _ := threeSessions(t)
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast.", "affects": []string{"1B"}})
	hooked(t, srv, b)
	srv.carryMarks(forumProject, a, "a-again")
	srv.carryMarks(forumProject, b, "b-again")
	pf, _ := srv.forumFor(forumProject)
	post := forumPosts(t)[0]
	pf.mu.Lock()
	defer pf.mu.Unlock()
	if !pf.wrote("a-again", nil, post) || pf.wrote("b-again", nil, post) || !pf.wrote("c", []string{a}, post) || !pf.saw("b-again", p) {
		t.Errorf("the marks are %+v", pf.marks)
	}
}

// A post in another project's forum: its main agent is told and not woken, and
// so is a session elsewhere that read it there.
func TestCorrectionAcrossProjects(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	b1, b2, main := ids["b1"], ids["b2"], ids["main"]
	p, _ := say(t, srv, b1, map[string]any{"text": "Twice as fast.", "project": "ab-616"})
	if posts, _ := hooked(t, srv, main); posts != p {
		t.Fatalf("the main agent was given %q", posts)
	}
	forumLines(t, srv, b2, `{"project":"ab-616"}`)
	fix, more := say(t, srv, b1, map[string]any{"text": "A fifth faster.", "project": "ab-616", "corrects": p})
	if !strings.Contains(more, "main") {
		t.Errorf("the author was told %q", more)
	}
	posted := forumPosts(t)
	if c := posted[len(posted)-1]; c.ID != fix || len(c.Affects)+len(c.Tabs) != 0 {
		t.Errorf("the correction names somebody to wake: %+v", c)
	}
	for name, tab := range map[string]string{"the main agent": main, "a session elsewhere": b2} {
		posts, told := hooked(t, srv, tab)
		if posts != "" || !strings.Contains(told, "Now ("+fix+"): A fifth faster.") || strings.Contains(told, "in the forum of ab-616") != (tab == b2) {
			t.Errorf("%s was given %q and told %q", name, posts, told)
		}
		if _, told := hooked(t, srv, tab); told != "" {
			t.Errorf("%s was told again: %q", name, told)
		}
	}
}

// What a session is told keeps to what internal/spend's list says, at four
// characters a token, and comes a few at a time.
func TestWhatACorrectionCosts(t *testing.T) {
	srv, _, a, b, _ := threeSessions(t)
	long := strings.TrimSpace(strings.Repeat("every word of this is wrong ", 60))
	var posts []string
	for range toldAtOnce + 1 {
		p, _ := say(t, srv, a, map[string]any{"text": long, "affects": []string{"1B"}})
		posts = append(posts, p)
	}
	hooked(t, srv, b)
	for _, p := range posts {
		say(t, srv, a, map[string]any{"text": long, "corrects": p})
	}
	const header = "Corrected since you read it:\n- "
	for _, level := range []struct {
		spend.Level
		most int
	}{{spend.High, 150}, {spend.Low, 60}} {
		srv.spend.Set(level.Level)
		got, err := srv.calls["forum-pending"](b, nil)
		if err != nil {
			t.Fatal(err)
		}
		notes := got.(forumPending).Corrected
		if len(notes) != toldAtOnce {
			t.Errorf("on %s it's told of %d at once", level.Level, len(notes))
		}
		n := (len(header) + len([]rune(notes[0].Text)) + 3) / 4
		t.Logf("on %s: %d tokens: %s", level.Level, n, notes[0].Text)
		away := srv.correctedText(work.Post{ID: "p1000", From: work.From{Key: "1A1", Title: long}, Text: long}, "p999", long, strings.Repeat("p", 62))
		if n := (len(header) + len([]rune(away)) + 3) / 4; n > level.most {
			t.Errorf("on %s one from another project, with a long id, takes %d tokens: %s", level.Level, n, away)
		}
		forgetOffers(srv, forumProject)
		if n > level.most {
			t.Errorf("on %s one takes %d tokens, over %d", level.Level, n, level.most)
		}
	}
	hooked(t, srv, b)
	if _, told := hooked(t, srv, b); strings.Count(told, "\n") != 0 || told == "" {
		t.Errorf("then it's told %q", told)
	}
}

// The forum's tab is given who has been told, and whether the user had seen it.
func TestTheForumSaysWhoWasTold(t *testing.T) {
	srv, ts, ids, _ := projectWindow(t)
	a, b := ids["main"], ids["a2"]
	p, _ := say(t, srv, a, map[string]any{"text": "Twice as fast.", "affects": []string{"all"}})
	hooked(t, srv, b)
	if err := srv.markForumSeen("ab-616"); err != nil {
		t.Fatal(err)
	}
	fix, _ := say(t, srv, a, map[string]any{"text": "A fifth faster.", "corrects": p})
	again, _ := say(t, srv, a, map[string]any{"text": "No faster.", "corrects": fix})
	forum := ""
	for _, tab := range ts.List() {
		if tab.Record.Kind == "forum" && tab.Record.ProjectID == "ab-616" {
			forum = tab.Record.ID
		}
	}
	if forum == "" {
		t.Fatal("no forum tab")
	}
	view := func() work.ForumView {
		got, err := srv.calls["forum-view"](forum, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return got.(work.ForumView)
	}
	v := view()
	if told := v.Told[again]; len(told.Told) != 0 || len(told.Waiting) != 1 {
		t.Errorf("before its prompt: %+v", v.Told)
	}
	saw := map[string]bool{}
	for _, p := range v.Posts {
		saw[p.ID] = p.UserSaw
	}
	if !saw[fix] || saw[again] {
		t.Errorf("the user saw: %v", saw)
	}
	hooked(t, srv, b)
	if told := view().Told[again]; len(told.Told) != 1 || len(told.Waiting) != 0 {
		t.Errorf("after its prompt: %+v", told)
	}
}

// The hook asks after every tool a session uses: this is all it adds to that, on
// a forum of 1,000 posts the session has read.
func BenchmarkCorrectedFor(b *testing.B) {
	for _, corrections := range []int{0, 25} {
		b.Run(fmt.Sprint(corrections, " corrections"), func(b *testing.B) {
			b.Setenv("INOUT_STATE_DIR", b.TempDir())
			if err := os.MkdirAll(paths.ProjectDir(forumProject), 0o700); err != nil {
				b.Fatal(err)
			}
			ts := &Tabs{tabs: map[string]*entry{"t": {tab: Tab{Record: store.TabRecord{ID: "t", ProjectID: forumProject}}}}}
			srv := &Server{spend: spend.New(spend.High), tabs: ts, clock: time.Now, forums: map[string]*projectForum{}}
			pf, err := srv.forumFor(forumProject)
			if err != nil {
				b.Fatal(err)
			}
			for i := range 1000 {
				p := work.Post{Kind: "status", Text: "Something happened."}
				if i > 0 && i <= corrections {
					p.Corrects = "p1"
				}
				got, err := pf.forum.Post(p, time.Now())
				if err != nil {
					b.Fatal(err)
				}
				pf.marksOf("t").Read = append(pf.marksOf("t").Read, got.ID)
			}
			for b.Loop() {
				srv.correctedFor("t", nil)
			}
		})
	}
}
