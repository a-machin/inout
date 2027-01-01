package app

import (
	"fmt"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/theme"
)

// The web page draws repos in theme.Repos's colours.
func TestTheSitesRepoColoursAreTheWindows(t *testing.T) {
	for _, id := range []string{"dark", "light", "nord"} {
		r, err := theme.Load("", id)
		if err != nil {
			t.Fatal(err)
		}
		m := &Model{theme: r.Theme}
		for i, c := range theme.RepoColours {
			red, green, blue, _ := m.repoColour(protocol.TabInfo{Colour: c}).RGBA()
			got := fmt.Sprintf("#%02x%02x%02x", red>>8, green>>8, blue>>8)
			if want := theme.Repos(r.Theme)[fmt.Sprintf("repo%d", i+1)]; got != want {
				t.Errorf("%s in %s: the window draws %s, the page %s", c, id, got, want)
			}
		}
	}
}
