package work

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newForum(t *testing.T) (*Forum, string) {
	t.Helper()
	dir := t.TempDir()
	f, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f, dir
}

func mustPost(t *testing.T, f *Forum, p Post) Post {
	t.Helper()
	got, err := f.Post(p, t0)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPostAssignsIDs(t *testing.T) {
	f, _ := newForum(t)
	a, err := f.Post(Post{Kind: "note", Text: "one", From: From{Key: "A"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.Post(Post{Kind: "decision", Text: "two"}, t0.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "p1" || b.ID != "p2" {
		t.Fatalf("ids = %q, %q", a.ID, b.ID)
	}
	if a.At != t0.Unix() || b.At != t0.Unix()+5 {
		t.Fatalf("at = %d, %d", a.At, b.At)
	}
}

func TestPostRefusesUnknownKind(t *testing.T) {
	f, dir := newForum(t)
	if _, err := f.Post(Post{Kind: "shout", Text: "x"}, t0); err == nil {
		t.Fatal("want error for unknown kind")
	}
	if _, err := os.Stat(filepath.Join(dir, "forum.jsonl")); err == nil {
		t.Fatal("a refused post must not be written")
	}
}

func TestReadSinceAndAffecting(t *testing.T) {
	f, _ := newForum(t)
	mustPost(t, f, Post{Kind: "note", Text: "a", Affects: []string{"1B"}})
	mustPost(t, f, Post{Kind: "note", Text: "b", Affects: []string{"main", "1B1"}})
	mustPost(t, f, Post{Kind: "note", Text: "c"})
	mustPost(t, f, Post{Kind: "note", Text: "d", Affects: []string{"1B"}})

	all, err := f.Read("", "")
	if err != nil || len(all) != 4 {
		t.Fatalf("all = %d, %v", len(all), err)
	}
	after, _ := f.Read("p2", "")
	if len(after) != 2 || after[0].ID != "p3" {
		t.Fatalf("since p2 = %+v", after)
	}
	one, _ := f.Read("", "1B")
	if len(one) != 2 || one[0].ID != "p1" || one[1].ID != "p4" {
		t.Fatalf("affecting 1B = %+v", one)
	}
	both, _ := f.Read("p1", "1B")
	if len(both) != 1 || both[0].ID != "p4" {
		t.Fatalf("since p1 affecting 1B = %+v", both)
	}
	none, _ := f.Read("p4", "")
	if len(none) != 0 {
		t.Fatalf("since newest = %+v", none)
	}
}

func TestConcurrentPostsKeepEveryPost(t *testing.T) {
	f, dir := newForum(t)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.Post(Post{Kind: "note", Text: "x"}, t0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	posts, err := f.Read("", "")
	if err != nil || len(posts) != 50 {
		t.Fatalf("posts = %d, %v", len(posts), err)
	}
	ids := map[string]bool{}
	for _, p := range posts {
		ids[p.ID] = true
	}
	if len(ids) != 50 {
		t.Fatalf("distinct ids = %d", len(ids))
	}
	data, _ := os.ReadFile(filepath.Join(dir, "forum.jsonl"))
	if n := strings.Count(string(data), "\n"); n != 50 {
		t.Fatalf("lines = %d", n)
	}
}

func TestForumSurvivesReopen(t *testing.T) {
	f, dir := newForum(t)
	mustPost(t, f, Post{Kind: "note", Text: "a"})
	mustPost(t, f, Post{Kind: "note", Text: "b"})
	g, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := g.Post(Post{Kind: "note", Text: "c"}, t0)
	if err != nil || p.ID != "p3" {
		t.Fatalf("post = %+v, %v", p, err)
	}
	if posts, _ := g.Read("", ""); len(posts) != 3 {
		t.Fatalf("posts = %d", len(posts))
	}
}

func TestNames(t *testing.T) {
	cases := []struct {
		affects []string
		key     string
		newest  bool
		want    bool
	}{
		{[]string{"1B"}, "1B2", true, true},
		{[]string{"1B"}, "1B2", false, false},
		{[]string{"1B"}, "1C2", true, false},
		{[]string{"1B1"}, "1B1", false, true},
		{[]string{"1B1"}, "1B2", true, false},
		{[]string{"main"}, "main", false, true},
		{[]string{"main"}, "1B1", true, false},
		{[]string{"all"}, "main", true, false},
		{[]string{"all"}, "1B1", true, false},
		{[]string{"all", "main"}, "main", false, true},
		{nil, "main", true, false},
	}
	for _, c := range cases {
		if got := Names(c.affects, c.key, c.newest); got != c.want {
			t.Errorf("Names(%v, %q, %v) = %v, want %v", c.affects, c.key, c.newest, got, c.want)
		}
	}
}

func TestTornLastLineIsSkipped(t *testing.T) {
	dir := t.TempDir()
	good := `{"id":"p1","at":1,"from":{"tab":"","key":"A","title":""},"kind":"note","text":"a"}` + "\n" +
		`{"id":"p2","at":2,"from":{"tab":"","key":"A","title":""},"kind":"note","text":"b"}` + "\n"
	torn := `{"id":"p3","at":3,"from":{"tab":"","key":"A","ti`
	if err := os.WriteFile(filepath.Join(dir, "forum.jsonl"), []byte(good+torn), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	posts, err := f.Read("", "")
	if err != nil || len(posts) != 2 {
		t.Fatalf("posts = %d, %v", len(posts), err)
	}
	p, err := f.Post(Post{Kind: "note", Text: "c"}, t0)
	if err != nil || p.ID != "p3" {
		t.Fatalf("post = %+v, %v", p, err)
	}
	posts, err = f.Read("p2", "")
	if err != nil || len(posts) != 1 || posts[0].Text != "c" {
		t.Fatalf("after = %+v, %v", posts, err)
	}
}

// A post is written with the spec's lowercase from fields, and a line
// written before they had tags (Tab, Key, Title) still reads.
func TestFromFieldsLowercaseOldStillRead(t *testing.T) {
	dir := t.TempDir()
	old := `{"id":"p1","at":1,"from":{"Tab":"t1","Key":"1C1","Title":"Session policy"},"kind":"note","text":"a"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "forum.jsonl"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Post(Post{From: From{Tab: "t2", Key: "1B1", Title: "Expired sign-in"}, Kind: "note", Text: "b"}, t0); err != nil {
		t.Fatal(err)
	}
	posts, err := f.Read("", "")
	if err != nil || len(posts) != 2 {
		t.Fatalf("posts = %+v, %v", posts, err)
	}
	if want := (From{Tab: "t1", Key: "1C1", Title: "Session policy"}); posts[0].From != want {
		t.Fatalf("the old line's from read as %+v, want %+v", posts[0].From, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, "forum.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if want := `"from":{"tab":"t2","key":"1B1","title":"Expired sign-in"}`; len(lines) != 2 || !strings.Contains(lines[1], want) {
		t.Fatalf("the new line is %q, want it to have %s", lines[len(lines)-1], want)
	}
}

// Only A's own post (key A, no tab) is named A; a session that comes out
// as A is "session A", and a post with no name is "someone".
func TestFromName(t *testing.T) {
	for _, c := range []struct {
		from From
		want string
	}{
		{From{Key: "A"}, "A"},
		{From{Tab: "t1", Key: "A"}, "session A"},
		{From{Tab: "t1", Title: "a"}, "session a"},
		{From{Tab: "t1", Title: " A "}, "session A"},
		{From{Tab: "t1", Key: "1C1", Title: "Session policy"}, "1C1 Session policy"},
		{From{Key: "InOut"}, "InOut"},
		{From{}, "someone"},
	} {
		if got := c.from.Name(); got != c.want {
			t.Errorf("%+v is named %q, want %q", c.from, got, c.want)
		}
	}
}

// A post is read with forum_read since the post before it, as the tool
// can't read one post by its id.
func TestReadFrom(t *testing.T) {
	for id, want := range map[string]string{
		"p17": "forum_read since p16",
		"p2":  "forum_read since p1",
		"p1":  "forum_read",
		"x":   "forum_read",
	} {
		if got := ReadFrom(id); got != want {
			t.Errorf("ReadFrom(%q) = %q, want %q", id, got, want)
		}
	}
}

// The server reads a forum for every poll of its tab and every tool Claude
// runs, so an unchanged file isn't read and decoded again.
func TestReadKeepsAnUnchangedForum(t *testing.T) {
	dir := t.TempDir()
	f, err := OpenForum(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		if _, err := f.Post(Post{Kind: "note", Text: fmt.Sprint("post ", i), Affects: []string{"main"}}, time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	f.Read("", "")
	if n := testing.AllocsPerRun(5, func() { f.Read("p199", "") }); n > 20 {
		t.Errorf("reading an unchanged forum makes %.0f allocations", n)
	}

	// What a caller does to the posts it got is its own business.
	got, _ := f.Read("", "")
	got[0].Text = "changed by the caller"
	if again, _ := f.Read("", ""); again[0].Text != "post 0" {
		t.Errorf("the first post now reads %q", again[0].Text)
	}

	// A post, and a line another process adds, are both seen.
	f.Post(Post{Kind: "note", Text: "mine"}, time.Unix(2, 0))
	file, err := os.OpenFile(filepath.Join(dir, "forum.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(file, `{"id":"p202","kind":"note","text":"theirs"}`)
	file.Close()
	if got, _ := f.Read("p200", ""); len(got) != 2 || got[0].Text != "mine" || got[1].Text != "theirs" {
		t.Errorf("read %v", got)
	}
	os.Remove(filepath.Join(dir, "forum.jsonl"))
	if got, err := f.Read("", ""); len(got) != 0 || err != nil {
		t.Errorf("with the file gone: %v, %v", got, err)
	}
}

// What a caller does to the posts it is given doesn't reach the next.
func TestReadGivesItsOwnPosts(t *testing.T) {
	f, err := OpenForum(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Post(Post{From: From{Key: "1A1"}, Kind: "note", Text: "hi", Affects: []string{"1B"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	first, _ := f.Read("", "")
	first[0].Affects[0] = "changed"
	if again, _ := f.Read("", ""); again[0].Affects[0] != "1B" {
		t.Fatalf("the next read gave %v", again[0].Affects)
	}
}
