package server

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

// project-details gives a project's main agent's now line and its last
// three forum posts, newest last; an unknown project is an error.
func TestProjectDetailsWindowMessage(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	withState(ts, ids["main"], "s-main", claude.Done)
	record := filepath.Join(os.Getenv("HOME"), ".claude", "decisions", "inout-1", "session-s-main.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"now":{"text":"Planning workstream 1C"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two", "three", "four"} {
		if _, err := srv.postToForum("sd-616", work.Post{From: work.From{Key: "1C1", Title: "Session policy"}, Kind: "status", Text: text}); err != nil {
			t.Fatal(err)
		}
	}

	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "d1", Project: "sd-616"})
	m := c.next("the details", isType(protocol.TypeProjectDetails))
	if m.ID != "d1" || m.Project != "sd-616" || m.Text != "Planning workstream 1C" {
		t.Fatalf("details %+v", m)
	}
	var got []string
	for _, p := range m.Posts {
		got = append(got, p.ID+" "+p.From+" "+p.Kind+" "+p.Text)
	}
	want := []string{"p2 1C1 Session policy status two", "p3 1C1 Session policy status three", "p4 1C1 Session policy status four"}
	if !slices.Equal(got, want) {
		t.Fatalf("posts %q, want %q", got, want)
	}

	// A project with no main agent and no forum yet has neither.
	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "d2", Project: "sd-700"})
	if m := c.next("the details", isType(protocol.TypeProjectDetails)); m.ID != "d2" || m.Text != "" || len(m.Posts) != 0 {
		t.Fatalf("details %+v", m)
	}
	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "d3", Project: "nope"})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "d3" || e.Text != `no project "nope"` {
		t.Fatalf("error %+v", e)
	}
}

// prInNotes takes the first link that looks like a pull request, by its
// address or a title with PR in it, from prs and then links, else the
// first link; nothing for notes that are missing, broken or have none.
func TestPRInNotes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, c := range []struct{ name, body, want string }{
		{"by-address", `{"links":[{"url":"https://claude.ai/x","title":"Plan"},{"url":"https://github.com/o/r/pull/12).","title":"Fix"}]}`, "https://github.com/o/r/pull/12"},
		{"by-title", `{"links":[{"url":"https://claude.ai/x","title":"Plan"},{"url":"https://example.com/231","title":"PR #231 cloud/console"}]}`, "https://example.com/231"},
		{"prs-first", `{"links":[{"url":"https://github.com/o/r/pull/1"}],"prs":[{"url":"https://github.com/o/r/pull/2"}]}`, "https://github.com/o/r/pull/2"},
		{"first-link", `{"links":[{"url":"not a link"},{"url":"https://claude.ai/x","title":"Plan"}]}`, "https://claude.ai/x"},
		{"no-word", `{"links":[{"url":"https://claude.ai/x","title":"APRIL notes"}]}`, "https://claude.ai/x"},
		{"none", `{"summary":"x"}`, ""},
		{"broken", `not json`, ""},
	} {
		if got := prInNotes(write(c.name+".claude.json", c.body)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := prInNotes(filepath.Join(dir, "missing.claude.json")); got != "" {
		t.Errorf("missing notes gave %q", got)
	}
}

// open-pr opens the pull request in the tab's Claude notes, else the one
// gh finds in its folder, and says which in the window; with neither, or
// when the browser won't open, it says why not.
func TestOpenPRWindowMessage(t *testing.T) {
	_, ts, ids, c := projectWindow(t)
	repo := t.TempDir()
	notes := filepath.Join(repo, ".nvim", "fterm", "notes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notes, "20261205-abcd.claude.json"),
		[]byte(`{"links":[{"url":"https://github.com/o/r/pull/7","title":"Fix"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ts.update(ids["a2"], func(r *store.TabRecord) bool { r.Repo, r.NoteID = repo, "20261205-abcd"; return true })

	var opened, asked []string
	openErr := error(nil)
	oldOpen, oldGH := openURL, ghPR
	t.Cleanup(func() { openURL, ghPR = oldOpen, oldGH })
	openURL = func(url string) error { opened = append(opened, url); return openErr }
	ghFinds := ""
	ghPR = func(dir string) string { asked = append(asked, dir); return ghFinds }

	c.send(protocol.Message{Type: protocol.TypeOpenPR, ID: "o1", Tab: ids["a2"]})
	if m := c.next("the info", isType(protocol.TypeInfo)); m.ID != "o1" || m.Text != "Opened https://github.com/o/r/pull/7" {
		t.Fatalf("info %+v", m)
	}
	if !slices.Equal(opened, []string{"https://github.com/o/r/pull/7"}) || len(asked) != 0 {
		t.Fatalf("opened %q, asked gh in %q", opened, asked)
	}

	// No notes: gh is asked in the tab's folder.
	ghFinds = "https://github.com/o/r/pull/9"
	c.send(protocol.Message{Type: protocol.TypeOpenPR, ID: "o2", Tab: ids["b1"]})
	if m := c.next("the info", isType(protocol.TypeInfo)); m.ID != "o2" || m.Text != "Opened https://github.com/o/r/pull/9" {
		t.Fatalf("info %+v", m)
	}
	if len(asked) != 1 || asked[0] != ts.Get(ids["b1"]).Record.Cwd {
		t.Fatalf("gh asked in %q", asked)
	}

	ghFinds = ""
	c.send(protocol.Message{Type: protocol.TypeOpenPR, ID: "o3", Tab: ids["b1"]})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "o3" || e.Text != "No pull request found for b1." {
		t.Fatalf("error %+v", e)
	}
	openErr = errors.New("no browser")
	c.send(protocol.Message{Type: protocol.TypeOpenPR, ID: "o4", Tab: ids["a2"]})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "o4" || e.Text != "Couldn't open https://github.com/o/r/pull/7: no browser" {
		t.Fatalf("error %+v", e)
	}
}

// A show saying a page of the window's own covers its tab (the home page)
// stops the tab counting as shown, so a post that waited for it wakes it,
// and the tab under the page keeps its view.
func TestCoveredTabIsWoken(t *testing.T) {
	srv, ts, dir := forumServer(t)
	id, out := sessionTab(t, ts, dir, "1B1", claude.Done)
	c := pipeClient(t, srv)
	c.hello()
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "the window to show 1B1", func() bool { return srv.shownInWindow(id) })
	p, err := srv.postToForum(forumProject, work.Post{From: work.From{Key: "A"}, Kind: "question", Text: "Which way?", Affects: []string{"1B1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := typed(out); got != "" {
		t.Fatalf("a shown tab was woken: %q", got)
	}
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}, Focused: id, Covered: true})
	eventually(t, 10*time.Second, "1B1 to be woken under the page", func() bool { return typed(out) == wakeText(p)+"\n" })
	if srv.shownInWindow(id) {
		t.Fatal("a covered tab still counts as shown")
	}
	c.show(id, 80, 24, id)
	eventually(t, 10*time.Second, "1B1 to count as shown again", func() bool { return srv.shownInWindow(id) })
}

// project-details with a tab gives that session's own last three posts,
// by its tab or its key, newest last; a tab outside the project is an
// error.
func TestSessionDetailsWindowMessage(t *testing.T) {
	srv, ts, ids, c := projectWindow(t)
	inProject(ts, ids["a2"], "sd-616", "builder", "1B1", "Expired sign-in")
	for i, from := range []work.From{
		{Key: "1B1", Title: "Expired sign-in"}, {Key: "1C1"}, {Tab: ids["a2"], Key: "1B1"},
		{Key: "1B1"}, {Key: "A"}, {Key: "1B1"},
	} {
		if _, err := srv.postToForum("sd-616", work.Post{From: from, Kind: "status", Text: strconv.Itoa(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "s1", Project: "sd-616", Tab: ids["a2"]})
	m := c.next("the details", isType(protocol.TypeProjectDetails))
	var got []string
	for _, p := range m.Posts {
		got = append(got, p.Text)
	}
	if m.ID != "s1" || m.Tab != ids["a2"] || m.Text != "" || !slices.Equal(got, []string{"3", "4", "6"}) {
		t.Fatalf("details %+v, posts %q", m, got)
	}
	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "s2", Project: "sd-616", Tab: ids["b1"]})
	if e := c.next("the refusal", isType(protocol.TypeError)); e.ID != "s2" {
		t.Fatalf("error %+v", e)
	}

	// The forum tab has no posts of its own: it gives the project's last
	// three, whoever wrote them.
	inProject(ts, ids["top"], "sd-616", "", "", "")
	ts.update(ids["top"], func(r *store.TabRecord) bool { r.Kind = "forum"; return true })
	c.send(protocol.Message{Type: protocol.TypeProjectDetails, ID: "s3", Project: "sd-616", Tab: ids["top"]})
	m = c.next("the forum tab's details", isType(protocol.TypeProjectDetails))
	got = nil
	for _, p := range m.Posts {
		got = append(got, p.Text)
	}
	if m.ID != "s3" || !slices.Equal(got, []string{"4", "5", "6"}) {
		t.Fatalf("the forum tab's details %+v, posts %q", m, got)
	}
}
