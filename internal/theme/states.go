package theme

import (
	"image/color"
	"math"
)

// LikeState is the state whose colour in t is so near c, as it's drawn, that
// one could be taken for the other: "needs you", "working", "done", "error",
// or "" for none.
func LikeState(t Theme, c color.Color) string {
	c = Readable(c, t.Hardest)
	near, by := "", math.Inf(1)
	for _, s := range []struct {
		name   string
		colour color.Color
	}{{"needs you", t.NeedsYou}, {"working", t.Working}, {"done", t.Done}, {"error", t.Red}} {
		if d := apart(c, s.colour); d < apartBy && d < by {
			near, by = s.name, d
		}
	}
	return near
}
