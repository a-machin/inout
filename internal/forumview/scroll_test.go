package forumview

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Scrolling lays nothing out again, in the list or in an open post, so what a
// turn of the wheel costs doesn't grow with the forum. The view is drawn after
// every message, and turns come one by one, so one that costs more than it
// takes to turn the wheel leaves the screen behind. That's counted in
// allocations, which a busy computer doesn't change.
func TestScrollingCostsTheSameInALongForum(t *testing.T) {
	turn := func(b tea.MouseButton) tea.Msg { return tea.MouseWheelMsg{Button: b} }
	steps := map[string][2]tea.Msg{
		"wheel":   {turn(tea.MouseWheelDown), turn(tea.MouseWheelUp)},
		"key":     {tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyUp}},
		"pointer": {tea.MouseMotionMsg{X: 9, Y: 3}, tea.MouseMotionMsg{X: 9, Y: 9}},
	}
	for name, step := range steps {
		for _, open := range []bool{false, true} {
			cost := func(posts int) float64 {
				m := view(t, &fakeServer{posts: many(posts)}, 100, 30)
				if open {
					m.posts[0].Text = strings.Repeat("A line of a long post.\n\n", 200)
					m.show(m.posts[0].ID)
				}
				m.View()
				list := m.laid()
				there := true
				n := testing.AllocsPerRun(40, func() {
					msg := step[1]
					if there {
						msg = step[0]
					}
					there = !there
					m.Update(msg)
					m.View()
				})
				if m.laid() != list {
					t.Errorf("%s, a post open %v: the list was laid out again", name, open)
				}
				return n
			}
			short, long := cost(60), cost(1200)
			if long > short*1.2+10 {
				t.Errorf("%s, a post open %v: %v allocations with 60 posts, %v with 1200", name, open, short, long)
			}
			if long > 600 {
				t.Errorf("%s, a post open %v: %v allocations, so something is laid out again", name, open, long)
			}
			t.Logf("%s, a post open %v: %v allocations with 60 posts, %v with 1200", name, open, short, long)
		}
	}
}
