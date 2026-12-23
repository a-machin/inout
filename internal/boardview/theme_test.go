package boardview

import (
	"testing"

	"github.com/AaronMachin/inout/internal/reader"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/theme"
)

// A new theme shows at once on the board, a card open over it and one being
// edited, with what's half typed as it was.
func TestANewThemeShows(t *testing.T) {
	light := tabprog.Theme{Light: true, Colours: theme.Names(theme.Light())}
	for name, keys := range map[string][]string{"board": nil, "card": {"enter"}, "editing": {"e", "tab", "half a thought"}} {
		srv := &fakeServer{cards: sample()}
		m, want := view(t, srv, 100, 24), view(t, srv, 100, 24)
		want.colours = ColoursFrom(light.Getenv)
		want.page = reader.New(want.colours)
		want.stale = true
		press(want, keys...)
		press(m, keys...)
		old, words := m.View().Content, plain(m)
		m.Update(light)
		if m.View().Content == old || m.View().Content != want.View().Content {
			t.Errorf("%s: it isn't drawn as one started in the new theme", name)
		}
		if plain(m) != words {
			t.Errorf("%s: it was\n%s\nand is\n%s", name, words, plain(m))
		}
	}
}
