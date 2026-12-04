package work

import (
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
	f.Post(Post{Kind: "note", Text: "a", Affects: []string{"1B"}}, t0)
	f.Post(Post{Kind: "note", Text: "b", Affects: []string{"main", "1B1"}}, t0)
	f.Post(Post{Kind: "note", Text: "c"}, t0)
	f.Post(Post{Kind: "note", Text: "d", Affects: []string{"1B"}}, t0)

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
	f.Post(Post{Kind: "note", Text: "a"}, t0)
	f.Post(Post{Kind: "note", Text: "b"}, t0)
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
