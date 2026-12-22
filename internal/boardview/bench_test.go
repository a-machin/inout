package boardview

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// longCards is n cards across the three columns, each title long enough to
// wrap.
func longCards(n int) []board.Card {
	var cards []board.Card
	for i := range n {
		cards = append(cards, card("b"+strconv.Itoa(i+1), "Card "+strconv.Itoa(i+1)+" has a title long enough to go over the end of its line",
			board.Columns[i%3], "1K1", time.Hour))
	}
	return cards
}

// BenchmarkKey is one key and the drawing after it: moving about, and typing
// in the search.
func BenchmarkKey(b *testing.B) {
	for _, n := range []int{100, 1000} {
		for _, kind := range []string{"move", "search"} {
			b.Run(kind+"/"+strconv.Itoa(n), func(b *testing.B) {
				m := New(&fakeServer{}, Colours{}, func() time.Time { return clock })
				m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
				m.Update(readMsg{board: oneLane(longCards(n))})
				m.View()
				keys := []rune{'j', 'k'}
				if kind == "search" {
					m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
					keys = []rune{'7', tea.KeyBackspace} // each changes which cards match
				}
				for i := 0; b.Loop(); i++ {
					k := tea.KeyPressMsg{Code: keys[i%2]}
					if k.Code != tea.KeyBackspace {
						k.Text = string(k.Code)
					}
					m.Update(k)
					m.View()
				}
				b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(b.N), "ms/key")
			})
		}
	}
}

// A card's title is wrapped once for each change of its column's cards, the
// width or the search, however many keys, reads and drawings there are.
func TestWrapsEachCardOnce(t *testing.T) {
	const n = 1000
	srv := &fakeServer{cards: longCards(n)}
	m := view(t, srv, 120, 30)
	wraps := func(what string, want int, do func()) {
		t.Helper()
		before := m.wraps
		do()
		m.View()
		if got := m.wraps - before; got != want {
			t.Errorf("%s: %d wraps, want %d", what, got, want)
		}
	}
	if m.View(); m.wraps != n {
		t.Errorf("the first drawing: %d wraps, want %d", m.wraps, n)
	}
	wraps("moving about", 0, func() {
		for range 20 {
			press(m, "j", "l", "G")
			m.View()
		}
	})
	wraps("the wheel", 0, func() { mouse(m, tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown}) })
	wraps("a read with nothing new", 0, func() { run(m, m.read()) })
	wraps("a minute later", 0, func() { m.now = func() time.Time { return clock.Add(time.Minute) } })
	if !strings.Contains(plain(m), "1h") {
		t.Errorf("no ages:\n%s", plain(m))
	}
	wraps("a new width", n, func() { m.Update(tea.WindowSizeMsg{Width: 90, Height: 30}) })
	wraps("a changed card", len(m.cols[0]), func() { srv.cards[0].Title = "New"; run(m, m.read()) })
	wraps("a search", 1, func() { press(m, "/", "New") })
}
