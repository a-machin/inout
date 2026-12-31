package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// forumLines is what forum-read answers tab, decoded loosely.
func forumLines(t *testing.T, srv *Server, tab, args string) []map[string]any {
	t.Helper()
	got, err := srv.calls["forum-read"](tab, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(got)
	var out []map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return out
}

// A long forum is read with its newest posts whole and the older ones as a
// line each, which says how to read it whole. A post read the way a wake or
// the hook says to (since the one before) is whole however old it is.
func TestForumReadIsShort(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	reader := ids["a2"]
	long := "The first thing happened. " + strings.Repeat("and more ", 400) // about 3,600
	for i := range 12 {
		p := work.Post{From: work.From{Key: "1B1", Title: "Emails"}, Kind: "status", Text: long}
		if i == 1 {
			p.ReplyTo, p.Summary = "p1", "A summary."
		}
		if _, err := srv.postToForum("ab-642", p); err != nil {
			t.Fatal(err)
		}
		if _, err := srv.postToForum("ab-642", work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}); err != nil {
			t.Fatal(err)
		}
	}
	all := forumLines(t, srv, reader, `{}`)
	if len(all) != 12 {
		t.Fatalf("%d posts, want the 12 that aren't woke notes", len(all))
	}
	whole := 0
	for _, p := range all {
		if p["text"] != nil {
			whole++
		}
	}
	if whole != 6 || all[0]["text"] == nil || all[11]["text"] == nil { // five of the newest, and the first
		t.Errorf("%d are whole", whole)
	}
	if p := all[1]; p["summary"] != "A summary." || p["whole"] != "forum_read id p3 (or since p2)" || p["from"] != "1B1 Emails" || p["replyTo"] != "p1" {
		t.Errorf("a short one is %v", p)
	}
	if p := forumLines(t, srv, reader, `{"since":"p4"}`)[0]; p["id"] != "p5" || p["text"] != long {
		t.Errorf("the first after since is %v", p["id"])
	}
	if got := forumLines(t, srv, reader, `{"id":"p3"}`); len(got) != 2 || got[0]["text"] != long || got[1]["text"] != long {
		t.Errorf("a post with its conversation is %d posts", len(got))
	}
	if _, err := srv.calls["forum-read"](reader, json.RawMessage(`{"id":"p99"}`)); err == nil {
		t.Error("an id that isn't there wasn't refused")
	}
}

// A very long forum gives only the newest of its older posts a line, and says
// how many it left out and how to get them. Asking that way, page by page,
// reaches every post there is.
func TestForumReadLeavesOutTheOldest(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	reader := ids["a2"]
	pf, err := srv.forumFor("ab-642")
	if err != nil {
		t.Fatal(err)
	}
	long := "It happened. " + strings.Repeat("and more ", 1000) // about 9,000: two fit whole
	for i := range 350 {
		p := work.Post{From: work.From{Key: "1B1"}, Kind: "status", Text: long}
		if i%2 == 0 {
			p.Affects = []string{"1C"}
		}
		if _, err := pf.forum.Post(p, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got := forumLines(t, srv, reader, `{}`)
	if len(got) != 104 { // the first, the note, 100 lines and 2 whole
		t.Fatalf("%d entries", len(got))
	}
	if got[0]["id"] != "p1" || got[0]["text"] != long {
		t.Errorf("it starts with %v", got[0]["id"])
	}
	if n := got[1]; n["leftOut"] != 247.0 || n["posts"] != "p2 to p248" || n["read"] != "forum_read before p249" {
		t.Errorf("the note is %v", n)
	}
	if got[2]["id"] != "p249" || got[103]["id"] != "p350" {
		t.Errorf("then %v to %v", got[2]["id"], got[103]["id"])
	}
	// The note keeps to what was asked for.
	n := forumLines(t, srv, reader, `{"since":"p10","affecting":"1C"}`)[1]
	if n["read"] != "forum_read before p147 since p10 affecting 1C" {
		t.Errorf("with since and affecting it's %v", n)
	}
	if n["else"] == nil {
		t.Error("a session with an older tool isn't told what to do")
	}
	// Another project's posts are asked for in that project.
	other := forumLines(t, srv, reader, `{"project":"ab-642"}`)
	if n, p := other[1], other[2]; n["read"] != "forum_read before p249 project ab-642" || p["whole"] != "forum_read id p249 project ab-642 (or since p248)" {
		t.Errorf("with a project it's %v and %v", n["read"], p["whole"])
	}
	// Every post is reached, page by page.
	seen, before := map[any]bool{}, ""
	for page := 0; ; page++ {
		if page > 5 {
			t.Fatal("it never ends")
		}
		args, _ := json.Marshal(map[string]string{"before": before})
		before = ""
		for _, p := range forumLines(t, srv, reader, string(args)) {
			if read, ok := p["read"].(string); ok {
				before = strings.TrimPrefix(read, "forum_read before ")
				continue
			}
			seen[p["id"]] = true
		}
		if before == "" {
			break
		}
	}
	if len(seen) != 350 {
		t.Errorf("paging reached %d posts", len(seen))
	}
	if _, err := srv.calls["forum-read"](reader, json.RawMessage(`{"before":"p999"}`)); err == nil {
		t.Error("before a post that isn't there wasn't refused")
	}
}

// What a session posts keeps its summary, on one line, and a post from an
// older session has none and goes in as before.
func TestForumPostSummary(t *testing.T) {
	srv, _, ids, _ := projectWindow(t)
	tab := ids["a2"]
	for _, args := range []string{
		`{"kind":"status","text":"1B: long.","summary":"Emails\n are in.","needsUser":true}`,
		`{"kind":"status","text":"1B: long."}`,
	} {
		if _, err := srv.calls["forum-post"](tab, json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	got := forumLines(t, srv, tab, "")
	if got[0]["summary"] != "Emails are in." || got[0]["needsUser"] != true || got[1]["summary"] != nil || got[1]["needsUser"] != nil {
		t.Errorf("posted %v", got)
	}
}

// What's new starts at the first post that waited for the user. It stays as they
// read and as posts come while the forum is on show, and moves when some have
// waited again. A woke note is never news.
func TestForumNewFrom(t *testing.T) {
	srv, ts, _, _ := projectWindow(t)
	pf, err := srv.forumFor("ab-642")
	if err != nil {
		t.Fatal(err)
	}
	// post makes a post that was made ago.
	post := func(p work.Post, ago time.Duration) {
		t.Helper()
		if _, err := pf.forum.Post(p, time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
		srv.refreshForumFacts("ab-642")
	}
	real, woke := work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "x"}, work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}
	want := func(when, from string, unread int) {
		t.Helper()
		p, _ := srv.work.Get("ab-642")
		if got := srv.forumNewFrom(p); got != from {
			t.Errorf("%s: new from %q, want %q", when, got, from)
		}
		if got := forumInfoOf(t, srv, ts, "ab-642"); got.ForumNew != unread {
			t.Errorf("%s: %d unread, want %d", when, got.ForumNew, unread)
		}
	}
	look := func() {
		t.Helper()
		if err := srv.markForumSeen("ab-642"); err != nil {
			t.Fatal(err)
		}
	}
	want("with no posts", "", 0)
	post(real, 3*time.Hour) // p1
	post(woke, 3*time.Hour) // p2
	post(real, 3*time.Hour) // p3
	want("before the first look", "p1", 2)
	look()
	want("while reading", "p1", 0)
	post(real, -time.Hour) // p4, seen as it comes, however slow the machine
	want("a post under their eyes", "p1", 1)
	look()
	want("still reading", "p1", 0)
	post(woke, time.Hour) // p5
	want("only a woke note since", "p1", 0)
	if got := forumInfoOf(t, srv, ts, "ab-642").ForumLatest; got == nil || got.ID != "p4" {
		t.Errorf("the latest post is %+v", got)
	}
	post(real, time.Hour) // p6
	post(real, time.Hour) // p7
	want("away for an hour", "p6", 2)
	look()
	want("back again", "p6", 0)
}

// The forum's own tab reads every post as it is, with where new starts.
func TestForumViewCall(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	if _, err := srv.postToForum("ab-642", work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.postToForum("ab-642", work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypeForum, Project: "ab-642", Stay: true})
	var tab string
	eventually(t, 10*time.Second, "the forum tab", func() bool { tab = srv.tabs.forumOf("ab-642"); return tab != "" })
	got, err := srv.calls["forum-view"](tab, json.RawMessage(`{"since":"p1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if v := got.(work.ForumView); len(v.Posts) != 1 || v.Posts[0].ID != "p2" || v.NewFrom != "p2" {
		t.Errorf("the view got %+v", v)
	}
	if all := forumLines(t, srv, tab, ""); len(all) != 2 {
		t.Errorf("forum-read gives the forum's tab %d posts, want both", len(all))
	}
}

// The post the user went to in the window is given to the forum's tab once, and
// not after a while: it would take them there when they came for something else.
func TestTheForumIsToldWhichPost(t *testing.T) {
	srv, _, _, c := projectWindow(t)
	if _, err := srv.postToForum("ab-642", work.Post{From: work.From{Key: "1B1"}, Kind: "question", Text: "Which blue?"}); err != nil {
		t.Fatal(err)
	}
	tab, err := srv.ensureForumTab("ab-642")
	if err != nil {
		t.Fatal(err)
	}
	// Its own program would take what this asks for.
	other := mustNew(t, srv.tabs, "shell", t.TempDir(), "")
	srv.tabs.update(tab, func(r *store.TabRecord) bool { r.ProjectID = ""; return true })
	srv.tabs.update(other, func(r *store.TabRecord) bool { r.ProjectID = "ab-642"; return true })
	view := func() string {
		t.Helper()
		got, err := srv.calls["forum-view"](other, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		return got.(work.ForumView).GoTo
	}
	c.send(protocol.Message{Type: protocol.TypeForumAt, Project: "ab-642", Text: "p1"})
	eventually(t, 5*time.Second, "the post", func() bool { return view() == "p1" })
	if got := view(); got != "" {
		t.Errorf("given again: %q", got)
	}
	srv.forumTabMu.Lock()
	srv.forumGoTo["ab-642"] = forumGoTo{post: "p1", at: srv.clock().Add(-2 * forumAtFor)}
	srv.forumTabMu.Unlock()
	if got := view(); got != "" {
		t.Errorf("given late: %q", got)
	}
}
