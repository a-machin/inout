package forumview

import (
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/theme"
)

// A new theme shows at once in the list, a post open to be read and one being
// written, with what's half typed and where it is as they were.
func TestANewThemeShows(t *testing.T) {
	light := tabprog.Theme{Light: true, Colours: theme.Names(theme.Light())}
	for name, keys := range map[string][]string{"list": {"down"}, "open": {"enter"}, "writing": {"i", "half a thought"}} {
		srv := &fakeServer{posts: slices.Clone(samplePosts)}
		m, want := view(t, srv, 80, 14), view(t, srv, 80, 14)
		want.setColours(ColoursFrom(light.Getenv))
		press(m, keys...)
		press(want, keys...)
		old, words, typed := m.View().Content, plain(m), m.box.Value()
		m.Update(light)
		if m.View().Content == old || m.View().Content != want.View().Content {
			t.Errorf("%s: it isn't drawn as one started in the new theme", name)
		}
		if plain(m) != words || m.box.Value() != typed || name == "writing" && typed == "" {
			t.Errorf("%s: the box has %q, and it was\n%s\nand is\n%s", name, m.box.Value(), words, plain(m))
		}
	}
}
