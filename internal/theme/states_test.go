package theme

import (
	"testing"

	"charm.land/lipgloss/v2"
)

// A project's own colour is drawn to read in every shipped theme, and one
// like a state's is known for it.
func TestAProjectsColourInEveryTheme(t *testing.T) {
	for _, e := range Files("").List() {
		r, err := Load("", e.ID)
		if err != nil {
			t.Fatal(err)
		}
		th := r.Theme
		for _, hex := range append([]string{"#000000", "#ffffff", "#808080", "#ffff00", "#0000ff"}, RepoColours...) {
			c := Readable(lipgloss.Color(hex), th.Hardest)
			for name, on := range map[string]any{"background": th.Background, "surface": th.Surface, "raised": th.Raised, "selected": th.Selected, "open": th.Open} {
				bg, _ := on.(interface{ RGBA() (r, g, b, a uint32) })
				if got := Contrast(c, bg); got < 4.5 {
					t.Errorf("%s: %s on %s is %.2f:1", e.ID, hex, name, got)
				}
			}
		}
		if got := LikeState(th, th.NeedsYou); got != "needs you" {
			t.Errorf("%s: its needs-you colour is like %q", e.ID, got)
		}
	}
	if got := LikeState(Default(), lipgloss.Color("#7dcfff")); got != "" {
		t.Errorf("light blue is like %q in dark", got)
	}
}
