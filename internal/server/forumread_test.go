package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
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
		if _, err := srv.postToForum("ab-616", p); err != nil {
			t.Fatal(err)
		}
		if _, err := srv.postToForum("ab-616", work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}); err != nil {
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

// What's new starts at the first post that waited for Ash. It stays as they
// read and as posts come while the forum is on show, and moves when some have
// waited again. A woke note is never news.
func TestForumNewFrom(t *testing.T) {
	srv, ts, _, _ := projectWindow(t)
	pf, err := srv.forumFor("ab-616")
	if err != nil {
		t.Fatal(err)
	}
	// post makes a post that was made ago.
	post := func(p work.Post, ago time.Duration) {
		t.Helper()
		if _, err := pf.forum.Post(p, time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
		srv.refreshForumFacts("ab-616")
	}
	real, woke := work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "x"}, work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}
	want := func(when, from string, unread int) {
		t.Helper()
		p, _ := srv.work.Get("ab-616")
		if got := srv.forumNewFrom(p); got != from {
			t.Errorf("%s: new from %q, want %q", when, got, from)
		}
		if got := forumInfoOf(t, srv, ts, "ab-616"); got.ForumNew != unread {
			t.Errorf("%s: %d unread, want %d", when, got.ForumNew, unread)
		}
	}
	look := func() {
		t.Helper()
		if err := srv.markForumSeen("ab-616"); err != nil {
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
	if got := forumInfoOf(t, srv, ts, "ab-616").ForumLatest; got == nil || got.ID != "p4" {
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
	if _, err := srv.postToForum("ab-616", work.Post{From: inoutFrom, Kind: "note", Text: "woke main"}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.postToForum("ab-616", work.Post{From: work.From{Key: "1B1"}, Kind: "note", Text: "x"}); err != nil {
		t.Fatal(err)
	}
	c.send(protocol.Message{Type: protocol.TypeForum, Project: "ab-616", Stay: true})
	var tab string
	eventually(t, 10*time.Second, "the forum tab", func() bool { tab = srv.tabs.forumOf("ab-616"); return tab != "" })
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
