package server

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// twoProjects makes projects "Redesign" and "InOut" in the store, with their
// folders, and gives their ids.
func twoProjects(t *testing.T, srv *Server) (redesign, inout work.Project) {
	t.Helper()
	var err error
	if redesign, err = srv.work.Create("Redesign", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if inout, err = srv.work.Create("InOut", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []work.Project{redesign, inout} {
		if err := os.MkdirAll(paths.ProjectDir(p.ID), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return redesign, inout
}

// A session in one project posts to another project's forum by naming it
// (its id or its name). The post is the real author's, with their project,
// and lands only in the target forum.
func TestForumPostToAnotherProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "builder", "main")
	redesign, inout := twoProjects(t, srv)
	inProject(ts, ids["builder"], inout.ID, "builder", "1B1", "Bar width")
	inProject(ts, ids["main"], redesign.ID, "planner", "main", "Redesign")

	got, fail := opCall(t, srv, "forum-post", ids["builder"], map[string]any{
		"kind": "status", "text": "The bar now runs the full width.", "affects": []string{"main"}, "project": redesign.ID})
	if fail != "" || got != "p1" {
		t.Fatalf("forum-post to another project answered %q, %q", got, fail)
	}
	// By name, ignoring case.
	if _, fail := opCall(t, srv, "forum-post", ids["builder"], map[string]any{
		"kind": "note", "text": "Again.", "project": "redesign"}); fail != "" {
		t.Fatalf("forum-post by project name failed: %s", fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", ids["main"], nil, &posts)
	if len(posts) != 2 {
		t.Fatalf("redesign forum has %+v", posts)
	}
	want := work.From{Tab: ids["builder"], Key: "1B1", Title: "Bar width", Home: "InOut"}
	if posts[0].From != want {
		t.Fatalf("post from %+v, want %+v", posts[0].From, want)
	}
	if got := posts[0].From.Name(); got != "1B1 Bar width (from InOut)" {
		t.Fatalf("name %q", got)
	}
	// The poster's own forum has nothing.
	opAnswer(t, srv, "forum-read", ids["builder"], nil, &posts)
	if len(posts) != 0 {
		t.Fatalf("own forum has %+v", posts)
	}
	// The poster reads the other forum by naming it too.
	opAnswer(t, srv, "forum-read", ids["builder"], map[string]any{"project": redesign.ID, "since": "p1"}, &posts)
	if len(posts) != 1 || posts[0].ID != "p2" {
		t.Fatalf("read of redesign since p1: %+v", posts)
	}
}

// Naming the caller's own project is an ordinary post, with no "from".
func TestForumPostNamingOwnProjectIsOrdinary(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "builder")
	_, inout := twoProjects(t, srv)
	inProject(ts, ids["builder"], inout.ID, "builder", "1B1", "Bar width")
	if _, fail := opCall(t, srv, "forum-post", ids["builder"], map[string]any{"kind": "note", "text": "x", "project": "InOut"}); fail != "" {
		t.Fatal(fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", ids["builder"], nil, &posts)
	if len(posts) != 1 || posts[0].From.Home != "" {
		t.Fatalf("posts %+v", posts)
	}
}

// A tab at the top level posts and reads when it names a project; without
// one it is told to.
func TestForumFromTheTopLevel(t *testing.T) {
	srv, _, ids, _ := callServer(t, "loose")
	redesign, _ := twoProjects(t, srv)
	_, fail := opCall(t, srv, "forum-post", ids["loose"], map[string]any{"kind": "note", "text": "hi"})
	if !strings.Contains(fail, "this tab isn't in a project") || !strings.Contains(fail, "project") {
		t.Fatalf("no project given failed with %q", fail)
	}
	if _, fail := opCall(t, srv, "forum-post", ids["loose"], map[string]any{"kind": "note", "text": "hi", "project": redesign.ID}); fail != "" {
		t.Fatal(fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", ids["loose"], map[string]any{"project": redesign.ID}, &posts)
	if len(posts) != 1 || posts[0].From.Home != "no project" || posts[0].From.Name() != "someone (from no project)" {
		// The tab has no key or title, so it reads as someone.
		t.Fatalf("posts %+v name %q", posts, posts[0].From.Name())
	}
}

// A project that doesn't exist is refused, and so is a post to an archived
// one, so a typo never makes a folder.
func TestForumUnknownAndArchivedProject(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "builder")
	redesign, inout := twoProjects(t, srv)
	inProject(ts, ids["builder"], inout.ID, "builder", "1B1", "Bar width")
	for _, op := range []string{"forum-post", "forum-read"} {
		_, fail := opCall(t, srv, op, ids["builder"], map[string]any{"kind": "note", "text": "x", "project": "../../etc"})
		if !strings.Contains(fail, "no project") {
			t.Errorf("%s to an unknown project failed with %q", op, fail)
		}
	}
	if err := srv.work.Archive(redesign.ID); err != nil {
		t.Fatal(err)
	}
	if _, fail := opCall(t, srv, "forum-post", ids["builder"], map[string]any{"kind": "note", "text": "x", "project": redesign.ID}); !strings.Contains(fail, "archived") {
		t.Fatalf("a post to an archived project failed with %q", fail)
	}
	var posts []work.Post
	opAnswer(t, srv, "forum-read", ids["builder"], map[string]any{"project": redesign.ID}, &posts)
}

// The forum tab and A's own key stay as they were: the forum tab only posts
// in its own project, and nothing posts as A.
func TestForumOutsidePostsKeepAsRules(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "forum", "impostor")
	redesign, inout := twoProjects(t, srv)
	ts.update(ids["forum"], func(r *store.TabRecord) bool { r.Kind, r.ProjectID = "forum", inout.ID; return true })
	if _, fail := opCall(t, srv, "forum-post", ids["forum"], map[string]any{"kind": "note", "text": "x", "project": redesign.ID}); fail == "" {
		t.Fatal("the forum tab posted to another project's forum")
	}
	inProject(ts, ids["impostor"], inout.ID, "", "A", "")
	if _, fail := opCall(t, srv, "forum-post", ids["impostor"], map[string]any{"kind": "note", "text": "x", "project": redesign.ID}); fail == "" {
		t.Fatal("a tab with key A posted to another project")
	}
}

// With no main agent open in the target, the poster is told, naming that
// project, so a post to a quiet project isn't taken as read.
func TestForumOutsidePostSaysWhoItNamedNobody(t *testing.T) {
	srv, ts, ids, _ := callServer(t, "builder")
	redesign, inout := twoProjects(t, srv)
	inProject(ts, ids["builder"], inout.ID, "builder", "1B1", "Bar width")
	got, fail := opCall(t, srv, "forum-post", ids["builder"], map[string]any{"kind": "status", "text": "x", "affects": []string{"main", "all"}, "project": redesign.ID})
	if want := "p1, but no open session in Redesign is named main, so nobody was woken for it"; fail != "" || got != want {
		t.Fatalf("answered %q, %q, want %q", got, fail, want)
	}
}

// The wake prompt for a post from outside says whose it is and from where.
func TestWakeTextNamesTheAuthorsProject(t *testing.T) {
	got := wakeText(work.Post{ID: "p4", Kind: "status", Text: "The bar is full width.",
		From: work.From{Tab: "t1", Key: "1B1", Title: "Bar width", Home: "InOut"}})
	if !strings.Contains(got, "from 1B1 Bar width (from InOut), status") {
		t.Fatalf("wake prompt %q", got)
	}
}
