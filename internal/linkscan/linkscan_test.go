package linkscan

import (
	"reflect"
	"testing"
)

const id = "0f3a9c1e-4b2d-4e8a-9c3b-1a2b3c4d5e6f"

func TestFind(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Link
	}{
		{"github pr", "open https://github.com/example/inout/pull/41.", []Link{{"https://github.com/example/inout/pull/41", PR, 0}}},
		{"paren url", "(see https://x.y/a).", []Link{{"https://x.y/a", Web, 0}}},
		{"angle url", "<https://x.y>", []Link{{"https://x.y", Web, 0}}},
		{"markdown link", "[t](https://x.y/a)", []Link{{"https://x.y/a", Web, 0}}},
		{"balanced paren", "https://en.wikipedia.org/wiki/Go_(language)", []Link{{"https://en.wikipedia.org/wiki/Go_(language)", Web, 0}}},
		{"gitlab mr", "https://gitlab.com/g/r/-/merge_requests/12", []Link{{"https://gitlab.com/g/r/-/merge_requests/12", PR, 0}}},
		{"artifact", "https://claude.ai/artifact/" + id, []Link{{"https://claude.ai/artifact/" + id, Artifact, 0}}},
		{"public artifact", "https://claude.ai/public/artifacts/" + id, []Link{{"https://claude.ai/public/artifacts/" + id, Artifact, 0}}},
		{"file in parens", "Update(internal/app/view.go)", []Link{{"internal/app/view.go", File, 0}}},
		{"file with line", "`docs/x.md:42`", []Link{{"docs/x.md", File, 42}}},
		{"absolute with col", "/Users/a/b.txt:3:9", []Link{{"/Users/a/b.txt", File, 3}}},
		{"home path", "~/notes/todo.md", []Link{{"~/notes/todo.md", File, 0}}},
		{"relative dot", "see ./a/b.go now", []Link{{"./a/b.go", File, 0}}},
		{"trailing full stop", "edit docs/x.md.", []Link{{"docs/x.md", File, 0}}},
		{"and/or", "and/or", nil},
		{"fraction", "1/2", nil},
		{"version", "v1.2/3", nil},
		{"file in url", "https://x.y/a.go", []Link{{"https://x.y/a.go", Web, 0}}},
		{"decimals", "1.5/2.0", nil},
		{"version decimals", "v1.2/3.4", nil},
		{"bare file", "a.go", nil},
		{"trailing comma", "see https://x.y/a, then", []Link{{"https://x.y/a", Web, 0}}},
		{"trailing semicolon", "https://x.y/a; next", []Link{{"https://x.y/a", Web, 0}}},
		{"bold url", "**https://x.y/a**", []Link{{"https://x.y/a", Web, 0}}},
		{"url and path", "see https://x.y/a and docs/x.md:7", []Link{{"https://x.y/a", Web, 0}, {"docs/x.md", File, 7}}},
		{"after colon", "foo:bar/x.go", nil},
		{"duplicates and order", "a/b.go https://x.y a/b.go", []Link{{"a/b.go", File, 0}, {"https://x.y", Web, 0}, {"a/b.go", File, 0}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Find(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Find(%q) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

// Where a link is takes in a file's line number, and not the punctuation
// after it.
func TestSpans(t *testing.T) {
	in := "(see https://x.y/a). Then `docs/x.md:42:3`, and a/b.go."
	var got []string
	for _, s := range Spans(in) {
		got = append(got, in[s.Start:s.End])
	}
	if want := []string{"https://x.y/a", "docs/x.md:42:3", "a/b.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFindURLs(t *testing.T) {
	got := FindURLs("see a/b.go and https://x.y/z and https://github.com/o/r/pull/1")
	want := []Link{{"https://x.y/z", Web, 0}, {"https://github.com/o/r/pull/1", PR, 0}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestClassifyPullRequestsOnAnyHost(t *testing.T) {
	for url, want := range map[string]Kind{
		"https://acme.ghe.com/acme/app/pull/114":        PR,
		"https://git.example.com/acme/app/pull/8/files": PR,
		"https://git.example.com/acme/app/pull/new":     Web, // not a number
		"https://git.example.com/acme/pull/8":           Web, // no repository
		"https://git.example.com/a/b/c/pull/8":          Web,
	} {
		if got := Classify(url); got != want {
			t.Errorf("Classify(%q) = %s, want %s", url, got, want)
		}
	}
}

func TestShort(t *testing.T) {
	cases := []struct {
		l    Link
		want string
	}{
		{Link{"https://github.com/example/inout/pull/41", PR, 0}, "example/inout #41"},
		// GitHub Enterprise, on ghe.com or a company's own server.
		{Link{"https://acme.ghe.com/acme/app/pull/114", PR, 0}, "acme/app #114"},
		{Link{"https://git.example.com/acme/app/pull/8", PR, 0}, "acme/app #8"},
		{Link{"https://gitlab.com/g/r/-/merge_requests/12", PR, 0}, "g/r !12"},
		{Link{"https://claude.ai/artifact/" + id, Artifact, 0}, "claude.ai artifact 0f3a9c1e"},
		{Link{"https://claude.ai/public/artifacts/" + id, Artifact, 0}, "claude.ai artifact 0f3a9c1e"},
		{Link{"https://x.y/a/", Web, 0}, "x.y/a"},
		{Link{"https://x.y", Web, 0}, "x.y"},
		{Link{"https://%zz/a/", Web, 0}, "%zz/a"},
		{Link{"docs/x.md", File, 42}, "docs/x.md:42"},
		{Link{"docs/x.md", File, 0}, "docs/x.md"},
	}
	for _, c := range cases {
		if got := Short(c.l); got != c.want {
			t.Errorf("Short(%+v) = %q, want %q", c.l, got, c.want)
		}
	}
}
