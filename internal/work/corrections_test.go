package work

import (
	"slices"
	"strings"
	"testing"
)

func ids(posts []Post) string {
	var out []string
	for _, p := range posts {
		out = append(out, p.ID)
	}
	return strings.Join(out, " ")
}

func TestStanding(t *testing.T) {
	c := func(id, corrects, wrong string) Post { return Post{ID: id, Corrects: corrects, Wrong: wrong} }
	for name, tc := range map[string]struct {
		posts []Post
		want  string
		back  bool
	}{
		"none":                          {[]Post{{ID: "p1"}, {ID: "p2", ReplyTo: "p1"}}, "", false},
		"some words":                    {[]Post{{ID: "p1"}, c("p2", "p1", "twice")}, "p2", false},
		"two lots of words":             {[]Post{{ID: "p1"}, c("p2", "p1", "twice"), c("p3", "p1", "ten")}, "p2 p3", false},
		"all of it":                     {[]Post{{ID: "p1"}, c("p2", "p1", "")}, "p2", true},
		"all of it, after some":         {[]Post{{ID: "p1"}, c("p2", "p1", "twice"), c("p3", "p1", "")}, "p3", true},
		"the correction taken back":     {[]Post{{ID: "p1"}, c("p2", "p1", "twice"), c("p3", "p2", "")}, "p3", false},
		"some of the correction":        {[]Post{{ID: "p1"}, c("p2", "p1", ""), c("p3", "p2", "a fifth")}, "p2 p3", true},
		"one that isn't here":           {[]Post{{ID: "p1"}, c("p2", "p9", "")}, "", false},
		"a later one, which can't be":   {[]Post{{ID: "p1", Corrects: "p2"}, {ID: "p2"}}, "", false},
		"itself":                        {[]Post{c("p1", "p1", "")}, "", false},
		"a correction in a round trip":  {[]Post{c("p1", "p2", ""), c("p2", "p1", "")}, "p2", true},
		"a reply among the corrections": {[]Post{{ID: "p1"}, {ID: "p2", ReplyTo: "p1"}, c("p3", "p1", "")}, "p3", true},
	} {
		f := FixesOf(tc.posts)
		if got := ids(f.Standing("p1")); got != tc.want || f.TakenBack("p1") != tc.back {
			t.Errorf("%s: %q stand, taken back %v", name, got, f.TakenBack("p1"))
		}
	}
	f := FixesOf([]Post{{ID: "p1"}, c("p2", "p1", "twice"), c("p3", "p1", "ten")})
	if got := f.WrongIn("p1"); !slices.Equal(got, []string{"twice", "ten"}) {
		t.Errorf("wrong in p1: %q", got)
	}
}

// A file edited by hand can have an id twice. Nothing goes round for ever, and
// the first with an id is the post.
func TestAnIdTwice(t *testing.T) {
	c := func(id, corrects, wrong string) Post { return Post{ID: id, Corrects: corrects, Wrong: wrong} }
	for name, tc := range map[string]struct {
		posts []Post
		want  string
	}{
		"correcting itself":       {[]Post{{ID: "p1"}, c("p1", "p1", "")}, ""},
		"correcting its own fix":  {[]Post{{ID: "p1"}, c("p2", "p1", ""), c("p1", "p2", "")}, "p2"},
		"a correction twice":      {[]Post{{ID: "p1"}, c("p2", "p1", ""), c("p2", "p1", "")}, "p2"},
		"a correction of its own": {[]Post{{ID: "p1"}, c("p2", "p1", ""), c("p2", "p2", "")}, "p2"},
	} {
		f := FixesOf(tc.posts)
		if got := ids(f.Standing("p1")); got != tc.want {
			t.Errorf("%s: %q stand, want %q", name, got, tc.want)
		}
		for _, p := range tc.posts {
			f.Stands(p)
			f.Replaces(p)
		}
		if p, _ := f.Post("p1"); p.Corrects != "" {
			t.Errorf("%s: p1 is the second of them", name)
		}
	}
}

func TestCorrecting(t *testing.T) {
	old := Post{ID: "p1", Summary: "The map is faster.", Text: "Drawing is **twice\nas fast** now.\n- and `small`"}
	for wrong, ok := range map[string]bool{"": true, "twice as fast": true, "is **twice as fast**": true, "The map is faster": true, "three times": false, "Twice": false} {
		p, err := Post{Kind: "status"}.Correcting(old, wrong)
		if (err == nil) != ok {
			t.Errorf("%q: %v", wrong, err)
		}
		if err == nil && (p.Corrects != "p1" || p.ReplyTo != "p1" || p.Wrong != wrong) {
			t.Errorf("%q came out as %+v", wrong, p)
		}
	}
	long := Post{ID: "p1", Text: strings.Repeat("word ", 100)}
	if _, err := (Post{}).Correcting(long, long.Text); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("a long quote: %v", err)
	}
}
