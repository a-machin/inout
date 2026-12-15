package boardview

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/theme"
)

// update rewrites the golden views: go test ./internal/boardview -update
var update = flag.Bool("update", false, "rewrite the golden views in testdata")

// clock is the time every test view thinks it is.
var clock = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

// fakeServer is a board held in memory.
type fakeServer struct {
	mu    sync.Mutex
	cards []board.Card
	lists int
}

func (f *fakeServer) List() ([]board.Card, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	return slices.Clone(f.cards), nil
}

func (f *fakeServer) Add(title, notes, column string) (board.Card, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := board.Card{ID: "b" + strconv.Itoa(len(f.cards)+1), Title: title, Notes: notes, Column: column}
	f.cards = append(f.cards, c)
	return c, nil
}

func (f *fakeServer) Update(id string, column, title, notes *string, take *bool) (board.Card, error) {
	return board.Card{}, board.ErrNoCard
}

func (f *fakeServer) Delete(id string) error { return board.ErrNoCard }
func (f *fakeServer) Send(id string) error   { return nil }

// card is a card in column, added by key, moved ago ago.
func card(id, title, column, key string, ago time.Duration) board.Card {
	t := clock.Add(-ago).Unix()
	return board.Card{ID: id, Title: title, Column: column, By: board.From{Key: key}, Added: t, Moved: t}
}

// view is a board view of srv, w by h, with the theme's colours as InOut
// gives them, that has read the board.
func view(t *testing.T, srv *fakeServer, w, h int) *Model {
	t.Helper()
	env := map[string]string{}
	for _, kv := range theme.Env(theme.Default()) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	m := New(srv, ColoursFrom(func(k string) string { return env[k] }), func() time.Time { return clock })
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	run(m, m.Init())
	return m
}

// run runs cmd and feeds what it gives back to m, leaving timers alone.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if msg, ok := cmd().(readMsg); ok {
		m.Update(msg)
	}
}

// press sends keys to m, running what they give back. A key is one
// character, or the name of a special key.
func press(m *Model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		default:
			for _, r := range k {
				_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
				run(m, cmd)
			}
			continue
		}
		_, cmd := m.Update(msg)
		run(m, cmd)
	}
}

// plain is m's view with its colours taken out.
func plain(m *Model) string { return ansi.Strip(m.View().Content) }

func golden(t *testing.T, m *Model, name string) {
	t.Helper()
	got := plain(m)
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("view differs from %s:\n%s\nwant:\n%s", path, got, want)
	}
}

// sample is two cards to do, one in progress (with someone on it) and two
// done.
func sample() []board.Card {
	doing := card("b9", "Restyle forum header", board.Doing, "A", 20*time.Minute)
	doing.On = "main"
	doing.Moved = clock.Add(-10 * time.Minute).Unix()
	return []board.Card{
		card("b14", "Retry on socket close", board.Todo, "A", 2*time.Hour),
		card("b15", "Tidy evidence README", board.Todo, "1K1", 5*time.Minute),
		doing,
		card("b12", "Board row contract", board.Done, "1K1", 3*time.Minute),
		card("b3", "Plugin catalogue names", board.Done, "A", 3*24*time.Hour),
	}
}

func TestGoldenThreeColumns(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	golden(t, m, "three-columns")
}

func TestGoldenEmpty(t *testing.T) {
	m := view(t, &fakeServer{}, 120, 30)
	golden(t, m, "empty")
}

// A long title wraps to its column and nothing, notes included, is drawn
// wider than the window.
func TestGoldenNarrow(t *testing.T) {
	long := card("b1", strings.Repeat("longtitle ", 25)[:250], board.Todo, "A", time.Minute)
	long.Notes = "one\ntwo\nthree\nfour\nfive"
	srv := &fakeServer{cards: append([]board.Card{long}, sample()[2:]...)}
	m := view(t, srv, 80, 24)
	golden(t, m, "narrow")
	lines := strings.Split(plain(m), "\n")
	if len(lines) != 24 {
		t.Fatalf("%d lines, want 24", len(lines))
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Fatalf("line wider than 80: %q", l)
		}
	}
}

func TestJKMovesInColumn(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "j")
	if m.col != 0 || m.row != 1 {
		t.Fatalf("after j at %d,%d", m.col, m.row)
	}
	press(m, "j")
	if m.row != 1 {
		t.Fatalf("j went past the last card: row %d", m.row)
	}
	press(m, "k", "k")
	if m.row != 0 {
		t.Fatalf("k went above the first card: row %d", m.row)
	}
}

func TestHLMovesColumn(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "j", "l") // second todo; in progress has one card
	if m.col != 1 || m.row != 0 {
		t.Fatalf("after l at %d,%d", m.col, m.row)
	}
	press(m, "l", "h")
	if m.col != 1 {
		t.Fatalf("at %d", m.col)
	}
	press(m, "l", "l")
	if m.col != 2 {
		t.Fatalf("l went past the last column: %d", m.col)
	}
	press(m, "h", "h", "h")
	if m.col != 0 {
		t.Fatalf("h went past the first column: %d", m.col)
	}

	// The row is kept when the next column has it, else it goes to the
	// last card.
	press(m, "l", "l", "j", "h")
	if m.col != 1 || m.row != 0 {
		t.Fatalf("done's second card to in progress: %d,%d, want 1,0", m.col, m.row)
	}
	m = view(t, &fakeServer{cards: append(sample(), card("b20", "more", board.Doing, "A", time.Hour))}, 120, 30)
	press(m, "j", "l")
	if m.col != 1 || m.row != 1 {
		t.Fatalf("row not kept: %d,%d, want 1,1", m.col, m.row)
	}
}

func TestArrowsLikeHJKL(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "down")
	if m.row != 1 {
		t.Fatalf("down: row %d", m.row)
	}
	press(m, "up")
	if m.row != 0 {
		t.Fatalf("up: row %d", m.row)
	}
	press(m, "right", "right")
	if m.col != 2 {
		t.Fatalf("right: col %d", m.col)
	}
	press(m, "left")
	if m.col != 1 {
		t.Fatalf("left: col %d", m.col)
	}
}

func TestGgAndG(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "G")
	if m.row != 1 {
		t.Fatalf("G: row %d", m.row)
	}
	press(m, "g")
	if m.row != 1 {
		t.Fatalf("a single g moved to row %d", m.row)
	}
	press(m, "g")
	if m.row != 0 {
		t.Fatalf("gg: row %d", m.row)
	}
	// A g then another key is not half of gg.
	press(m, "G", "g", "j", "g")
	if m.row != 1 {
		t.Fatalf("g j g moved to row %d", m.row)
	}
}

func TestCursorSurvivesRemoval(t *testing.T) {
	cards := []board.Card{
		card("b1", "one", board.Todo, "A", time.Hour),
		card("b2", "two", board.Todo, "A", time.Hour),
		card("b3", "three", board.Todo, "A", time.Hour),
	}
	srv := &fakeServer{cards: cards}
	m := view(t, srv, 120, 30)
	press(m, "G")
	if m.row != 2 {
		t.Fatalf("row %d", m.row)
	}
	srv.cards = cards[:2]
	run(m, m.read())
	if m.row != 1 {
		t.Fatalf("after the removal row %d, want 1", m.row)
	}
}

// The cursor stays on its card when one above it goes.
func TestCursorFollowsItsCard(t *testing.T) {
	cards := []board.Card{
		card("b1", "one", board.Todo, "A", time.Hour),
		card("b2", "two", board.Todo, "A", time.Hour),
	}
	srv := &fakeServer{cards: cards}
	m := view(t, srv, 120, 30)
	press(m, "j")
	srv.cards = cards[1:]
	run(m, m.read())
	if c, _ := m.selected(); c.ID != "b2" {
		t.Fatalf("on %q", c.ID)
	}
}

// The selected column scrolls to keep its card on screen.
func TestScrollFollowsCursor(t *testing.T) {
	var cards []board.Card
	for i := range 12 {
		cards = append(cards, card("b"+strconv.Itoa(i+1), "card "+strconv.Itoa(i+1), board.Todo, "A", time.Hour))
	}
	m := view(t, &fakeServer{cards: cards}, 60, 12)
	press(m, "G")
	out := plain(m)
	if !strings.Contains(out, "card 12") || strings.Contains(out, "card 1\n") {
		t.Fatalf("the last card isn't shown, or the first still is:\n%s", out)
	}
	press(m, "g", "g")
	if !strings.Contains(plain(m), "card 1 ") {
		t.Fatalf("gg didn't scroll back:\n%s", plain(m))
	}
}

func TestPolls(t *testing.T) {
	srv := &fakeServer{}
	m := view(t, srv, 120, 30)
	if srv.lists != 1 {
		t.Fatalf("after Init %d reads, want 1", srv.lists)
	}
	_, cmd := m.Update(readMsg{})
	if cmd == nil {
		t.Fatal("a read didn't start the next tick")
	}
	_, cmd = m.Update(tickMsg{})
	run(m, cmd)
	if srv.lists != 2 {
		t.Fatalf("after a tick %d reads, want 2", srv.lists)
	}
}

// Only the selected card is drawn on the selected background.
func TestSelectedCardHasBackground(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	lines := strings.Split(m.View().Content, "\n")
	bg := "48;2;"
	if !strings.Contains(lines[2], bg) || !strings.Contains(lines[3], bg) {
		t.Fatalf("the selected card isn't on a background: %q", lines[2])
	}
	if strings.Contains(lines[4], bg) {
		t.Fatalf("the next card is on a background: %q", lines[4])
	}
}
