package improvements

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/theme"
)

// A new theme shows at once, with the changes marked so far still marked.
func TestANewThemeShows(t *testing.T) {
	light := tabprog.Theme{Light: true, Colours: theme.Names(theme.Light())}
	x, want := open(t, 100, 30), open(t, 100, 30)
	want.colours, want.doc = ColoursFrom(light.Getenv), nil
	for _, x := range []*tab{x, want} {
		x.press("a", "down")
	}
	old := x.View().Content
	marks := len(x.marks)
	x.send(light)
	if x.View().Content == old || x.View().Content != want.View().Content {
		t.Error("it isn't drawn as one started in the new theme")
	}
	if ansi.Strip(x.View().Content) != ansi.Strip(old) || marks == 0 || len(x.marks) != marks {
		t.Errorf("marks were %d, are %d", marks, len(x.marks))
	}
}
