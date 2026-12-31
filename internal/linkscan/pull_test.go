package linkscan

import "testing"

func TestAsksPull(t *testing.T) {
	const shelf, glaze = "https://github.com/example/shelf/pull/51", "https://gitlab.example.com/kiln/tools/glaze/-/merge_requests/12"
	for _, c := range []struct{ ask, text, want string }{
		{shelf, "opened " + shelf + ".", "example/shelf #51"},
		{" " + shelf + "/files#diff-1 ", shelf, "example/shelf #51"},
		{shelf, shelf + "/commits", "example/shelf #51"},
		{shelf, `{"url":"` + shelf + `"}`, "example/shelf #51"},
		{shelf, shelf + "2", ""},
		{shelf, "https://github.com/example/bowls/pull/51", ""},
		{shelf, "https://git.example.com/example/shelf/pull/51", ""},
		{shelf, shelf + "2 and then " + shelf, "example/shelf #51"},
		{"#51", shelf, "example/shelf #51"},
		{"#5", shelf, ""},
		{"shelf#51", shelf, "example/shelf #51"},
		{"elf#51", shelf, ""},
		{"Example/Shelf #51", shelf, "example/shelf #51"},
		{glaze + "/diffs", glaze, "kiln/tools/glaze !12"},
		{"!12", glaze, "kiln/tools/glaze !12"},
	} {
		asked, ok := AsksPull(c.ask)
		if got := asked.In(c.text); !ok || got != c.want {
			t.Errorf("%q in %q is %q (%v), want %q", c.ask, c.text, got, ok, c.want)
		}
	}
	if asked, _ := AsksPull(shelf + "/files"); asked.URL != shelf {
		t.Errorf("its page is %q", asked.URL)
	}
	for _, text := range []string{"", "51", "#", "# 51", "#51 is late", "fix #51", "see " + shelf, "https://github.com/example/shelf/issues/51", "https://github.com/example/shelf"} {
		if asked, ok := AsksPull(text); ok {
			t.Errorf("%q asks for %+v", text, asked)
		}
	}
}
