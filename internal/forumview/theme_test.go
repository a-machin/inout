package forumview

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/theme"
)

// A new theme shows at once, and what's half typed and where it's scrolled
// to stay.
func TestANewThemeShows(t *testing.T) {
	light := tabprog.Theme{Light: true, Colours: theme.Names(theme.Light())}
	srv := &fakeServer{posts: slices.Clone(samplePosts)}
	m, want := view(t, srv, 60, 14), view(t, srv, 60, 14)
	want.colours = ColoursFrom(light.Getenv)
	for _, m := range []*Model{m, want} {
		press(m, "i", "half a thought")
		m.scroll = 2
	}
	old, words := m.View().Content, plain(m)
	m.Update(light)
	if m.View().Content == old || m.View().Content != want.View().Content {
		t.Error("it isn't drawn as one started in the new theme")
	}
	if plain(m) != words || m.box.Value() != want.box.Value() || m.box.Value() == "" || !m.writing {
		t.Errorf("the box has %q\n%s", m.box.Value(), plain(m))
	}
}
