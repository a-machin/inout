package boardview

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	repo  *board.Lanes // a repo's board, in place of cards

	// What was called, in order, as text: "Add(title|notes|column)",
	// "Update(id, column=.. title=.. notes=.. take=..)" with only what was
	// passed, "Delete(id)" and "Send(id)".
	calls   []string
	listErr error
	sendErr error
	addErr  error
	working bool // the main agent is, so a card sent waits
	cleared bool // it has just been cleared, so a card sent waits a moment

	escs   int // the times EscUnused was called
	escErr error
}

// EscUnused counts the escs the view had no use for. It's kept out of what
// else was called.
func (f *fakeServer) EscUnused() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.escs++
	return f.escErr
}

func (f *fakeServer) List(archived bool) (board.Lanes, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.listErr != nil {
		return board.Lanes{}, f.listErr
	}
	if f.repo != nil {
		return f.lanes(archived), nil
	}
	return oneLane(slices.Clone(f.cards)), nil
}

// oneLane is a project's board with cards.
func oneLane(cards []board.Card) board.Lanes {
	return board.Lanes{Lanes: []board.Lane{{Cards: cards}}}
}

func (f *fakeServer) Add(project, title, notes, column string) (board.Card, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.repo != nil {
		return f.addTo(project, title, notes, column)
	}
	f.calls = append(f.calls, "Add("+title+"|"+notes+"|"+column+")")
	if f.addErr != nil {
		return board.Card{}, f.addErr
	}
	c := board.Card{ID: "b" + strconv.Itoa(len(f.cards)+1), Title: title, Notes: notes, Column: column, Added: clock.Unix(), Moved: clock.Unix()}
	f.cards = append(f.cards, c)
	return c, nil
}

func (f *fakeServer) Update(id string, column, title, notes *string, take *bool) (board.Card, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := "Update(" + id
	if column != nil {
		call += " column=" + *column
	}
	if title != nil {
		call += " title=" + *title
	}
	if notes != nil {
		call += " notes=" + *notes
	}
	if take != nil {
		call += " take=" + strconv.FormatBool(*take)
	}
	f.calls = append(f.calls, call+")")
	if f.repo != nil {
		return f.updateIn(id, column)
	}
	for i := range f.cards {
		c := &f.cards[i]
		if c.ID != id {
			continue
		}
		if column != nil {
			c.Column = *column
			c.Moved = clock.Unix()
		}
		if title != nil {
			c.Title = *title
		}
		if notes != nil {
			c.Notes = *notes
		}
		if take != nil {
			c.On = ""
			if *take {
				c.On = "A"
			}
		}
		return *c, nil
	}
	return board.Card{}, board.ErrNoCard
}

func (f *fakeServer) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Delete("+id+")")
	for i, c := range f.cards {
		if c.ID == id {
			f.cards = slices.Delete(f.cards, i, i+1)
			return nil
		}
	}
	return board.ErrNoCard
}

func (f *fakeServer) Send(id string) (board.Sent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "Send("+id+")")
	if f.sendErr != nil {
		return board.Sent{}, f.sendErr
	}
	for i := range f.cards {
		c := &f.cards[i]
		if c.ID != id {
			continue
		}
		if c.Waiting = f.working || f.cleared; !c.Waiting {
			c.Column, c.On, c.Moved = board.Doing, "main", clock.Unix()
		}
		return board.Sent{Card: *c, Cleared: f.cleared}, nil
	}
	return board.Sent{}, board.ErrNoCard
}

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

// run runs cmd and feeds what it gives back to m, and what that gives, as
// the program would, leaving the poll's timer alone.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case readMsg:
		m.Update(msg)
	case doneMsg, reloadMsg:
		_, next := m.Update(msg)
		run(m, next)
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
		case "shift+left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}
		case "shift+right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		case "ctrl+j":
			msg = tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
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

// idPrefix is the id a card's first line starts with.
var idPrefix = regexp.MustCompile(`^b\d+\s+`)

// trimmed is the lines of out with the padding either side taken off, and
// the id off the front of a card's first line, so a title can be looked for
// whole (card 1, and not card 12).
func trimmed(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		lines = append(lines, idPrefix.ReplaceAllString(strings.TrimSpace(l), ""))
	}
	return lines
}

// plain is m's view with its colours taken out.
func plain(m *Model) string { return ansi.Strip(m.View().Content) }

// sgr is the theme's colour name as a terminal is sent it: "r;g;b".
func sgr(t *testing.T, name string) string {
	t.Helper()
	for _, kv := range theme.Env(theme.Default()) {
		var r, g, b int
		if hex, ok := strings.CutPrefix(kv, "INOUT_COLOUR_"+strings.ToUpper(name)+"="); ok {
			if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
				t.Fatal(err)
			}
			return fmt.Sprintf("2;%d;%d;%d", r, g, b)
		}
	}
	t.Fatalf("the theme has no colour %s", name)
	return ""
}

// golden checks m's view against the file name, and that nothing in it is in
// a colour that says A is needed: nothing on the board is.
func golden(t *testing.T, m *Model, name string) {
	t.Helper()
	for _, colour := range []string{"accent", "look", "needs_you"} {
		if strings.Contains(m.View().Content, sgr(t, colour)) {
			t.Errorf("%s is drawn with the %s colour", name, colour)
		}
	}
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

func TestHeadingColours(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	head := strings.Split(m.View().Content, "\n")[0]
	for name, colour := range map[string]string{"TODO": "text", "IN PROGRESS": "working", "DONE": "done"} {
		if !strings.Contains(head, "\x1b[38;"+sgr(t, colour)+"m"+name) {
			t.Errorf("%s isn't in the %s colour: %q", name, colour, head)
		}
	}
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
	if !strings.Contains(out, "card 12") || slices.Contains(trimmed(out), "card 1") {
		t.Fatalf("the last card isn't shown, or the first still is:\n%s", out)
	}
	press(m, "g", "g")
	if !slices.Contains(trimmed(plain(m)), "card 1") {
		t.Fatalf("gg didn't scroll back:\n%s", plain(m))
	}
}

func TestPolls(t *testing.T) {
	srv := &fakeServer{}
	m := view(t, srv, 120, 30)
	if srv.lists != 1 {
		t.Fatalf("after Init %d reads, want 1", srv.lists)
	}
	_, cmd := m.Update(m.read()())
	if cmd == nil {
		t.Fatal("a read didn't start the next tick")
	}
	_, cmd = m.Update(tickMsg{})
	run(m, cmd)
	if srv.lists != 3 {
		t.Fatalf("after a tick %d reads, want 3", srv.lists)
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

// last is the last call the fake server had, or "".
func (f *fakeServer) last() string {
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

// bottomLine is the last line of m's view.
func bottomLine(m *Model) string {
	lines := strings.Split(plain(m), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// isRule reports whether line is the rule under the cards.
func isRule(line string) bool { return line != "" && strings.Trim(line, "─") == "" }

func TestAddCard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "a", "R", "e", "t", "r", "y", "ctrl+j", "o", "n", " ", "c", "l", "o", "s", "e", "enter")
	if got := srv.last(); got != "Add(Retry|on close|todo)" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(plain(m), "Retry") {
		t.Fatalf("the new card isn't on the board:\n%s", plain(m))
	}
	if c, _ := m.selected(); c.Title != "Retry" {
		t.Fatalf("the cursor is on %q, not the new card", c.Title)
	}

	// n is the same, and the card goes in the column the cursor is in.
	press(m, "l", "n", "x", "enter")
	if got := srv.last(); got != "Add(x||doing)" {
		t.Fatalf("got %q", got)
	}

	// esc cancels.
	n := len(srv.calls)
	press(m, "a", "y", "esc", "j")
	if len(srv.calls) != n {
		t.Fatalf("esc still called the server: %v", srv.calls[n:])
	}
	if strings.Contains(plain(m), "new card ›") {
		t.Fatal("the box is still up after esc")
	}
}

func TestAddNeedsATitle(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "a", "enter")
	if len(srv.calls) != 0 {
		t.Fatalf("called the server: %v", srv.calls)
	}
	if !strings.Contains(plain(m), "A card needs a title.") {
		t.Fatalf("no status:\n%s", plain(m))
	}
	// A box with only notes has no title either.
	press(m, "ctrl+j", "x", "enter")
	if len(srv.calls) != 0 {
		t.Fatalf("called the server: %v", srv.calls)
	}
}

func TestEditCard(t *testing.T) {
	cards := sample()
	cards[0].Notes = "the notes"
	srv := &fakeServer{cards: cards}
	m := view(t, srv, 120, 30)
	press(m, "e")
	out := plain(m)
	if !strings.Contains(out, "edit b14 › Retry on socket close") || !strings.Contains(out, "the notes") {
		t.Fatalf("the box isn't filled:\n%s", out)
	}
	press(m, "esc")

	// A card with no notes has only its title in the box.
	press(m, "j", "e", "!", "enter")
	if got := srv.last(); got != "Update(b15 title=Tidy evidence README!)" {
		t.Fatalf("got %q", got)
	}
	press(m, "k")

	// enter opens it too; changing only the notes passes only the notes.
	press(m, "enter", "ctrl+j", "m", "o", "r", "e", "enter")
	if got := srv.last(); got != "Update(b14 notes=the notes\nmore)" {
		t.Fatalf("got %q", got)
	}

	// Nothing changed, nothing sent.
	n := len(srv.calls)
	press(m, "e", "enter")
	if len(srv.calls) != n {
		t.Fatalf("an edit that changed nothing called the server: %v", srv.calls[n:])
	}
}

func TestMoveCard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "H")
	if len(srv.calls) != 0 {
		t.Fatalf("H at the left edge called the server: %v", srv.calls)
	}
	press(m, "L")
	if got := srv.last(); got != "Update(b14 column=doing)" {
		t.Fatalf("got %q", got)
	}
	if c, _ := m.selected(); c.ID != "b14" || m.col != 1 {
		t.Fatalf("the cursor is on %q in column %d", c.ID, m.col)
	}
	press(m, "L", "L")
	if m.col != 2 || len(srv.calls) != 2 {
		t.Fatalf("col %d, calls %v", m.col, srv.calls)
	}
	press(m, "H")
	if got := srv.last(); got != "Update(b14 column=doing)" || m.col != 1 {
		t.Fatalf("got %q, col %d", got, m.col)
	}
}

func TestTake(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "j", "t")
	if got := srv.last(); got != "Update(b15 take=true)" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(plain(m), "you · 5m") {
		t.Fatalf("the card doesn't show you on it:\n%s", plain(m))
	}
	press(m, "t")
	if got := srv.last(); got != "Update(b15 take=false)" {
		t.Fatalf("got %q", got)
	}
}

// Taking a card A added leaves its line as it was, so the status says what
// t did, until the next key.
func TestTakeSaysSo(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	for _, want := range []string{"You're on b14.", "You're off b14."} {
		press(m, "t")
		if got := bottomLine(m); got != want {
			t.Fatalf("status %q, want %q", got, want)
		}
	}
	press(m, "j")
	if got := bottomLine(m); !isRule(got) {
		t.Fatalf("status %q after the next key", got)
	}
}

func TestSearch(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "/", "s", "o", "c", "k")
	out := plain(m)
	if !strings.Contains(out, "/ sock") {
		t.Fatalf("no search box:\n%s", out)
	}
	if !strings.Contains(out, "Retry on socket close") || strings.Contains(out, "Tidy evidence") {
		t.Fatalf("the filter isn't live:\n%s", out)
	}
	if strings.Count(out, "no cards match") != 2 {
		t.Fatalf("want no cards match in the two empty columns:\n%s", out)
	}
	press(m, "enter")
	if got := bottomLine(m); got != "/ sock" {
		t.Fatalf("search %q", got)
	}
	// j skips the cards that don't match.
	press(m, "j")
	if c, _ := m.selected(); c.ID != "b14" {
		t.Fatalf("on %q", c.ID)
	}
	// A poll keeps the filter.
	run(m, m.read())
	if strings.Contains(plain(m), "Tidy evidence") {
		t.Fatal("a poll cleared the filter")
	}
	press(m, "esc")
	if !strings.Contains(plain(m), "Tidy evidence") || !isRule(bottomLine(m)) {
		t.Fatalf("esc didn't clear:\n%s", plain(m))
	}

	// esc in the box clears it too, and no match shows in every column.
	press(m, "/", "z", "z", "z")
	if strings.Count(plain(m), "no cards match") != 3 {
		t.Fatalf("\n%s", plain(m))
	}
	press(m, "esc")
	if !strings.Contains(plain(m), "Tidy evidence") {
		t.Fatalf("esc in the box didn't clear:\n%s", plain(m))
	}
}

func TestSearchMovesAmongMatches(t *testing.T) {
	srv := &fakeServer{cards: []board.Card{
		card("b1", "alpha one", board.Todo, "A", time.Hour),
		card("b2", "beta", board.Todo, "A", time.Hour),
		card("b3", "alpha two", board.Todo, "A", time.Hour),
	}}
	m := view(t, srv, 120, 30)
	press(m, "/", "a", "l", "p", "h", "a", "enter", "j")
	if c, _ := m.selected(); c.ID != "b3" {
		t.Fatalf("on %q, want b3", c.ID)
	}
	press(m, "j")
	if c, _ := m.selected(); c.ID != "b3" {
		t.Fatalf("j went past the last match: %q", c.ID)
	}
}

func TestDelete(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "d")
	if got := bottomLine(m); got != "delete b14? y/n" {
		t.Fatalf("question %q", got)
	}
	press(m, "n")
	// Any key but y cancels, and does nothing else.
	for _, k := range []string{"n", "j", "Y", "a", "enter", "esc"} {
		press(m, "d", k)
		if len(srv.calls) != 0 || m.confirm != "" || m.row != 0 || m.box != nil {
			t.Fatalf("%s didn't just cancel: %v", k, srv.calls)
		}
	}
	press(m, "d", "y")
	if got := srv.last(); got != "Delete(b14)" {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(plain(m), "Retry on socket close") {
		t.Fatal("the card is still drawn")
	}
}

func TestSend(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "l", "l", "j", "s")
	if got := srv.last(); got != "Send(b3)" {
		t.Fatalf("got %q", got)
	}
	if got := bottomLine(m); got != "Sent b3 to the main agent." {
		t.Fatalf("status %q", got)
	}
	srv.sendErr = errors.New("The main agent is waiting on you, so nothing was sent.")
	press(m, "s")
	if got := bottomLine(m); got != "The main agent is waiting on you, so nothing was sent." {
		t.Fatalf("status %q", got)
	}
}

// A send the server doesn't answer in time may still be typed later, so the
// status says so with the card's id. Other calls keep their own message.
func TestSendNoAnswerSaysItMayStillBeSent(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	srv.sendErr = noAnswerError{errors.New("the server didn't answer board-send in time")}
	press(m, "s")
	if got := bottomLine(m); got != "InOut didn't answer in time, so b14 may still be sent." {
		t.Fatalf("status %q", got)
	}
}

func TestNoAnswerErrorKeepsItsMessage(t *testing.T) {
	err := error(noAnswerError{errors.New("the server didn't answer board-add in time")})
	if err.Error() != "the server didn't answer board-add in time" || !errors.Is(err, errNoAnswer) {
		t.Fatalf("got %q, is errNoAnswer %v", err, errors.Is(err, errNoAnswer))
	}
}

// A card sent while the main agent works says when it goes, on the status
// line and under its title, until a read says it no longer waits.
func TestSendWaits(t *testing.T) {
	srv := &fakeServer{cards: sample(), working: true}
	m := view(t, srv, 120, 30)
	press(m, "s")
	if got := bottomLine(m); got != "The main agent is working. It gets b14 when it stops." {
		t.Fatalf("status %q", got)
	}
	golden(t, m, "waiting")
	srv.cards[0].Waiting = false
	run(m, m.read())
	if strings.Contains(plain(m), "to main when it stops") {
		t.Fatal("the line is still up once the card no longer waits")
	}
	if got := bottomLine(m); !isRule(got) {
		t.Fatalf("the foot still says %q", got)
	}
}

// One sent just after A cleared the main agent says it goes in a moment.
func TestSendJustAfterAClear(t *testing.T) {
	m := view(t, &fakeServer{cards: sample(), cleared: true}, 120, 30)
	press(m, "s")
	if got := bottomLine(m); got != "The main agent has just been cleared. It gets b14 in a moment." {
		t.Fatalf("status %q", got)
	}
}

func TestStatusClears(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "s")
	if !strings.Contains(bottomLine(m), "Sent b14") {
		t.Fatalf("no status: %q", bottomLine(m))
	}
	// The key that clears it is handled as usual.
	press(m, "j")
	if !isRule(bottomLine(m)) {
		t.Fatalf("status still up: %q", bottomLine(m))
	}
	if m.row != 1 {
		t.Fatalf("the key was swallowed: row %d", m.row)
	}
}

// With a box or the question up, the movement keys are not for the cursor.
func TestKeysInBoxDontMove(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "a", "j", "k", "l", "L", "d", "esc")
	if m.col != 0 || m.row != 0 {
		t.Fatalf("cursor moved to %d,%d", m.col, m.row)
	}
	press(m, "d", "j", "d", "l", "d", "L")
	if m.col != 0 || m.row != 0 {
		t.Fatalf("cursor moved to %d,%d with the question up", m.col, m.row)
	}
}

func TestGoldenAdding(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "a", "R", "e", "t", "r", "y", "ctrl+j", "n", "o", "t", "e", "s")
	golden(t, m, "adding")
}

func TestGoldenDeleteQuestion(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "d")
	golden(t, m, "delete-question")
}

func TestGoldenSearch(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "/", "s", "o", "c", "k", "enter")
	golden(t, m, "search")
}

// A board that can't be read says so until it can be, keys or not, and
// isn't called empty.
func TestUnreadableBoard(t *testing.T) {
	const fail = "The board's file can't be read: /p/board.json"
	srv := &fakeServer{listErr: errors.New(fail)}
	m := view(t, srv, 120, 30)
	press(m, "j")
	if got := bottomLine(m); got != fail {
		t.Fatalf("status %q", got)
	}
	if strings.Contains(plain(m), "no cards yet") {
		t.Fatalf("it says there are no cards:\n%s", plain(m))
	}
	press(m, "a")
	if !strings.Contains(plain(m), fail) {
		t.Fatalf("not said over the box:\n%s", plain(m))
	}
	press(m, "esc")
	srv.listErr, srv.cards = nil, sample()
	run(m, m.read())
	if got := bottomLine(m); !isRule(got) || !strings.Contains(plain(m), "Retry on socket close") {
		t.Fatalf("the board isn't back:\n%s", plain(m))
	}
	// Any other failure says what couldn't be done.
	srv.listErr = errors.New("no server")
	run(m, m.read())
	if got := bottomLine(m); got != "Can't read the board: no server" {
		t.Fatalf("status %q", got)
	}
}

// A read after a change doesn't start another poll tick.
func TestChangeDoesNotDoubleTheTicks(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	_, cmd = m.Update(cmd())
	msg := cmd()
	if _, ok := msg.(reloadMsg); !ok {
		t.Fatalf("the read after a change is %T", msg)
	}
	if _, cmd = m.Update(msg); cmd != nil {
		t.Fatal("the read after a change started a tick")
	}
}

// held sends keys to m while the call from the first is out, and gives what
// finishes that call, its reload and whatever the keys then call.
func held(t *testing.T, m *Model, first string, keys ...string) (finish func()) {
	t.Helper()
	_, cmd := m.Update(tea.KeyPressMsg{Code: rune(first[0]), Text: first})
	if cmd == nil || !m.busy {
		t.Fatalf("%s didn't leave a call to run", first)
	}
	press(m, keys...)
	return func() { run(m, cmd) }
}

// What opens a box is kept during a call, with all that is typed and pasted
// after it, and runs once the call and its reload are done: a key in it that
// is also one of the board's is only text.
func TestTypingDuringCallIsKept(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	finish := held(t, m, "t")
	m.Update(tea.PasteMsg{Content: "with no box to go in"})
	press(m, "a", "study d")
	m.Update(tea.PasteMsg{Content: "pasted "})
	press(m, "sly", "enter")
	if m.box != nil || len(srv.calls) != 0 {
		t.Fatal("a key ran during the call")
	}
	finish()
	want := []string{"Update(b14 take=true)", "Add(study dpasted sly||todo)"}
	if !slices.Equal(srv.calls, want) || m.busy {
		t.Fatalf("calls %v, want %v; busy %v", srv.calls, want, m.busy)
	}
}

// They wait for the reload too.
func TestTypingWaitsForTheReload(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'L', Text: "L"})
	_, cmd = m.Update(cmd())
	press(m, "/", "sock")
	if m.box != nil {
		t.Fatal("a key ran before the reload")
	}
	run(m, cmd)
	if m.box == nil || m.filter != "sock" {
		t.Fatalf("the search isn't up: %q", m.filter)
	}
}

// No key typed during a call acts on a card: it was meant for the board as it
// was, and the cursor may be on another card by then. That goes for one after
// a box that is closed again, too.
func TestKeysDuringCallDontActOnCards(t *testing.T) {
	for _, tc := range []struct {
		name  string
		keys  []string
		calls []string // after the first
	}{
		{"moving and deleting", []string{"j", "d", "y"}, nil},
		{"sending", []string{"s"}, nil},
		{"after a box is left", []string{"a", "x", "esc", "d", "y"}, nil},
		{"after a search", []string{"/", "sock", "enter", "s"}, nil},
		{"after a card is added", []string{"a", "One", "enter", "d", "y", "s", "n", "Two", "enter", "t"}, []string{"Add(One||todo)"}},
		{"after two cards are added", []string{"a", "One", "enter", "n", "Two", "enter", "t"}, []string{"Add(One||todo)", "Add(Two||todo)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &fakeServer{cards: sample()}
			m := view(t, srv, 120, 30)
			held(t, m, "t", tc.keys...)()
			if want := append([]string{"Update(b14 take=true)"}, tc.calls...); !slices.Equal(srv.calls, want) {
				t.Fatalf("calls %v, want %v", srv.calls, want)
			}
			if m.confirm != "" || m.busy || m.box != nil {
				t.Fatalf("question %q, busy %v, box up %v", m.confirm, m.busy, m.box != nil)
			}
		})
	}
}

// With a search on, a new card it doesn't match leaves the cursor on another:
// an s typed straight after isn't for that one.
func TestSendAfterAddingUnderASearch(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "/", "sock", "enter", "a", "Other")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	press(m, "s")
	run(m, cmd)
	if want := []string{"Add(Other||todo)"}; !slices.Equal(srv.calls, want) {
		t.Fatalf("calls %v, want %v", srv.calls, want)
	}
	if got := bottomLine(m); got != "Added b6, hidden by the search." {
		t.Fatalf("status %q", got)
	}
}

// After a call or a reload that failed what was typed is dropped: the board
// isn't as A thought.
func TestTypingDroppedWhenTheCallFails(t *testing.T) {
	for _, reload := range []bool{false, true} {
		srv := &fakeServer{cards: sample()}
		m := view(t, srv, 120, 30)
		finish := held(t, m, "s", "a", "x", "enter")
		want := "no"
		if reload {
			srv.listErr = errors.New("no")
			want = "Sent b14 to the main agent."
		} else {
			srv.sendErr = errors.New("no")
		}
		finish()
		if len(srv.calls) != 1 || m.box != nil || m.busy || bottomLine(m) != want {
			t.Fatalf("reload %v: calls %v, busy %v, status %q", reload, srv.calls, m.busy, bottomLine(m))
		}
		m.now = func() time.Time { return clock.Add(lateKeys) }
		press(m, "j")
		if m.row != 1 {
			t.Fatalf("reload %v: the next key doesn't work", reload)
		}
	}
}

// No more than 64 keys are kept, the one that opens the box among them.
func TestTypingKeptDuringCall(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	held(t, m, "t", "a", strings.Repeat("n", 70))()
	if m.box == nil || m.box.Value() != strings.Repeat("n", 63) {
		t.Fatalf("the box is up %v", m.box != nil)
	}
}

// ctrl+c quits during a call.
func TestQuitDuringCall(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	held(t, m, "t", "a")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c did nothing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c didn't quit")
	}
}

// A poll that comes while a call is out is passed over, so the cursor still
// goes to the card the call was for. The polling goes on.
func TestPollDuringCall(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	before := m.read()()
	press(m, "a", "New")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	_, reload := m.Update(cmd())
	if _, tick := m.Update(before); tick == nil {
		t.Fatal("the poll didn't start the next tick")
	}
	run(m, reload)
	if c, _ := m.selected(); c.Title != "New" {
		t.Fatalf("the cursor is on %q, not the new card", c.Title)
	}
}

// A poll asked for before a call and answered after its reload is older than
// what is shown, so it is passed over too. The polling goes on.
func TestPollOlderThanTheReload(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	before := m.read()()
	press(m, "a", "New", "enter")
	if _, tick := m.Update(before); tick == nil {
		t.Fatal("the poll didn't start the next tick")
	}
	if c, _ := m.selected(); c.Title != "New" {
		t.Fatalf("the cursor is on %q, not the new card", c.Title)
	}
	srv.cards = srv.cards[:1]
	run(m, m.read())
	if strings.Contains(plain(m), "Tidy evidence") {
		t.Fatal("the next poll isn't shown")
	}
}

// Once a key has been dropped, A may be typing for a box that isn't there: no
// key does anything until none has been typed for a moment.
func TestLateKeysAfterADroppedOne(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail bool
		keys []string // during the call
	}{
		{"one dropped", false, []string{"e"}},
		{"dropped, then one that opens a box", false, []string{"e", "a"}},
		{"kept, and the call failed", true, []string{"/"}},
		{"after a kept box is left", false, []string{"a", "x", "esc", "e", "n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := clock
			srv := &fakeServer{cards: sample()}
			m := view(t, srv, 120, 30)
			m.now = func() time.Time { return now }
			if tc.fail {
				srv.sendErr = errors.New("no")
			}
			held(t, m, "s", tc.keys...)()
			status := bottomLine(m)
			for _, k := range "sock" {
				now = now.Add(lateKeys - time.Millisecond) // each restarts the wait
				press(m, string(k))
			}
			if len(srv.calls) != 1 || m.box != nil || m.col != 1-btoi(tc.fail) || m.row != 0 || bottomLine(m) != status {
				t.Fatalf("a late key did something: calls %v, at %d,%d, status %q", srv.calls, m.col, m.row, bottomLine(m))
			}
			if _, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil {
				t.Fatal("ctrl+c didn't quit")
			}
			now = now.Add(lateKeys)
			press(m, "a", "Back", "enter")
			if got := srv.last(); !strings.HasPrefix(got, "Add(Back|") {
				t.Fatalf("keys don't work after the wait: %q", got)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A box that is still up, as after an add that failed, takes keys at once,
// and the mouse works.
func TestLateKeysLeaveABoxAndTheMouseAlone(t *testing.T) {
	srv := &fakeServer{cards: sample(), addErr: errors.New("no")}
	m := view(t, srv, 120, 30)
	press(m, "a", "New")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	press(m, "x") // dropped
	run(m, cmd)
	press(m, "!")
	if m.box == nil || m.box.Value() != "New!" {
		t.Fatal("the box doesn't take keys")
	}
	press(m, "esc", "j")
	if m.row != 0 {
		t.Fatal("a late key reached the board")
	}
	click(m, 5, 4)
	if m.row != 1 {
		t.Fatal("a click was ignored")
	}
}

// With nothing dropped, the keys after a call work at once.
func TestKeysAfterACallWorkAtOnce(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "t", "j")
	if m.row != 1 {
		t.Fatal("a key after the call was ignored")
	}
	held(t, m, "t", "/", "sock", "enter")()
	press(m, "/")
	if m.box == nil {
		t.Fatal("a key after a kept run was ignored")
	}
}

// A card added while a search that doesn't match it is on isn't shown, so
// the status says it was added.
func TestAddUnderASearch(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "/", "sock", "enter", "a", "Other", "enter")
	if got := bottomLine(m); got != "Added b6, hidden by the search." {
		t.Fatalf("status %q", got)
	}
	press(m, "a", "Socket", "enter")
	if got := bottomLine(m); got != "/ sock" {
		t.Fatalf("status %q for one that shows", got)
	}
}

// An edit for a card that went from the board is kept, with a status.
func TestEditOfDeletedCard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "e", "!")
	srv.cards = srv.cards[1:]
	run(m, m.read())
	press(m, "enter")
	out := plain(m)
	if !strings.Contains(out, "b14 was deleted, so the edit wasn't saved.") || !strings.Contains(out, "Retry on socket close!") {
		t.Fatalf("\n%s", out)
	}
	if len(srv.calls) != 0 {
		t.Fatalf("called the server: %v", srv.calls)
	}
}

// othersEdit has someone else change the first card while A's box is up.
func othersEdit(m *Model, srv *fakeServer, change func(*board.Card)) {
	change(&srv.cards[0])
	run(m, m.read())
}

// An edit sends only what A changed, so what someone else changed in the
// meantime stays.
func TestEditKeepsOthersChanges(t *testing.T) {
	cards := sample()
	cards[0].Notes = "the notes\n" // not as the box gives it back
	srv := &fakeServer{cards: cards}
	m := view(t, srv, 120, 30)
	press(m, "e", "ctrl+j", "m", "o", "r", "e")
	othersEdit(m, srv, func(c *board.Card) { c.Title = "Theirs" })
	press(m, "enter")
	if got := srv.last(); got != "Update(b14 notes=the notes\n\nmore)" || m.box != nil {
		t.Fatalf("got %q, box up %v", got, m.box != nil)
	}

	// With nothing changed by A, nothing is sent, whatever others did.
	n := len(srv.calls)
	press(m, "e")
	othersEdit(m, srv, func(c *board.Card) { c.Title, c.Notes = "Theirs again", "and these" })
	press(m, "enter")
	if len(srv.calls) != n || m.box != nil {
		t.Fatalf("sent %v, box up %v", srv.calls[n:], m.box != nil)
	}
}

// A field both A and someone else changed is only saved by a second enter,
// and asks again if it has changed again by then.
func TestEditAsksBeforeOverwriting(t *testing.T) {
	const asks = "b14 changed while you were editing. Enter again saves yours."
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "e", "!")
	for _, theirs := range []string{"Theirs", "Theirs again"} {
		othersEdit(m, srv, func(c *board.Card) { c.Title = theirs })
		press(m, "enter")
		if out := plain(m); len(srv.calls) != 0 || !strings.Contains(out, asks) || !strings.Contains(out, "Retry on socket close!") {
			t.Fatalf("calls %v:\n%s", srv.calls, out)
		}
	}
	press(m, "enter")
	if got := srv.last(); got != "Update(b14 title=Retry on socket close!)" || m.box != nil {
		t.Fatalf("got %q, box up %v", got, m.box != nil)
	}

	// Being told of the notes doesn't let A's title go over others' unasked.
	n := len(srv.calls)
	srv.cards[0].Notes = "the notes"
	run(m, m.read())
	press(m, "e", "?")
	othersEdit(m, srv, func(c *board.Card) { c.Title, c.Notes = "Mine", "new notes" })
	press(m, "enter") // asks about the notes, the box's last line
	press(m, "up", "!", "enter")
	if len(srv.calls) != n || !strings.Contains(plain(m), asks) {
		t.Fatalf("a title changed after the notes were asked about went unasked: %v", srv.calls[n:])
	}
	press(m, "esc")
	srv.cards[0].Notes = ""
	run(m, m.read())

	// The same change by both is no conflict.
	press(m, "e", "?")
	othersEdit(m, srv, func(c *board.Card) { c.Title += "?" })
	n = len(srv.calls)
	press(m, "enter")
	if len(srv.calls) != n || m.box != nil {
		t.Fatalf("sent %v, box up %v", srv.calls[n:], m.box != nil)
	}
}

func TestPasteClearsStatus(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	press(m, "s", "/")
	m.status = "x"
	m.Update(tea.PasteMsg{Content: "sock"})
	if m.status != "" {
		t.Fatalf("status %q", m.status)
	}
}

// mouse sends a mouse message to m after drawing it, as the program does
// before it gets one, and runs what that gives back.
func mouse(m *Model, msg tea.Msg) {
	m.View()
	_, cmd := m.Update(msg)
	run(m, cmd)
}

func click(m *Model, x, y int) {
	mouse(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	mouse(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func TestClickSelectsCard(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	click(m, 5, 4) // the second todo card's title line
	if m.col != 0 || m.row != 1 {
		t.Fatalf("at %d,%d, want 0,1", m.col, m.row)
	}
	click(m, 85, 5) // the meta line of done's second card
	if m.col != 2 || m.row != 1 {
		t.Fatalf("at %d,%d, want 2,1", m.col, m.row)
	}
	click(m, 45, 20) // empty space under in progress
	if m.col != 1 || m.row != 0 {
		t.Fatalf("at %d,%d, want 1,0", m.col, m.row)
	}
	click(m, 5, 20) // empty space under todo: its last card
	if m.col != 0 || m.row != 1 {
		t.Fatalf("at %d,%d, want 0,1", m.col, m.row)
	}
	press(m, "a")
	click(m, 85, 2) // the box is up: a click does nothing
	if m.col != 0 || m.box == nil {
		t.Fatalf("a click acted with the box up: col %d", m.col)
	}
}

func TestClickEmptyColumn(t *testing.T) {
	srv := &fakeServer{cards: []board.Card{card("b1", "only", board.Todo, "A", time.Hour)}}
	m := view(t, srv, 120, 30)
	click(m, 85, 10)
	if m.col != 2 || m.row != 0 {
		t.Fatalf("at %d,%d, want 2,0", m.col, m.row)
	}
}

func TestDoubleClickEdits(t *testing.T) {
	now := clock
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	m.now = func() time.Time { return now }
	click(m, 5, 4)
	if m.box != nil {
		t.Fatal("one click opened the box")
	}
	now = now.Add(300 * time.Millisecond)
	click(m, 6, 5)
	if m.box == nil || m.boxKind != boxEdit || m.boxID != "b15" {
		t.Fatalf("two clicks didn't open the edit box for b15: %v %v", m.boxKind, m.boxID)
	}

	// Too slow, or on another card: no.
	m = view(t, &fakeServer{cards: sample()}, 120, 30)
	now = clock
	m.now = func() time.Time { return now }
	click(m, 5, 4)
	now = now.Add(500 * time.Millisecond)
	click(m, 5, 4)
	click(m, 5, 2)
	if m.box != nil {
		t.Fatal("slow or different clicks opened the box")
	}
}

func TestDragMovesCard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	mouse(m, tea.MouseClickMsg{X: 5, Y: 2, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 60, Y: 3, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	golden(t, m, "drag")
	head := strings.Split(m.View().Content, "\n")[0]
	if n := strings.Count(head, "48;2;"); n != 1 || !strings.Contains(head[strings.Index(head, "48;2;"):], "DONE") {
		t.Fatalf("only DONE's heading should be on a background: %q", head)
	}
	mouse(m, tea.MouseReleaseMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	if srv.last() != "Update(b14 column=done)" {
		t.Fatalf("calls %v", srv.calls)
	}
	if strings.Contains(strings.Split(m.View().Content, "\n")[0], "48;2;") {
		t.Fatal("the drag highlight stayed")
	}
}

func TestDragWithoutMovingIsAClick(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	mouse(m, tea.MouseClickMsg{X: 5, Y: 4, Button: tea.MouseLeft})
	mouse(m, tea.MouseReleaseMsg{X: 5, Y: 4, Button: tea.MouseLeft})
	if len(srv.calls) != 0 || m.row != 1 {
		t.Fatalf("calls %v row %d", srv.calls, m.row)
	}
}

func TestDragBackOrOutsideDoesNothing(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	mouse(m, tea.MouseClickMsg{X: 5, Y: 2, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 10, Y: 8, Button: tea.MouseLeft})
	if strings.Contains(strings.Split(m.View().Content, "\n")[0], "48;2;") {
		t.Fatal("highlight stayed over the same column")
	}
	mouse(m, tea.MouseReleaseMsg{X: 10, Y: 8, Button: tea.MouseLeft})
	mouse(m, tea.MouseClickMsg{X: 5, Y: 2, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	mouse(m, tea.MouseReleaseMsg{X: 90, Y: 29, Button: tea.MouseLeft}) // under the cards
	if len(srv.calls) != 0 {
		t.Fatalf("calls %v", srv.calls)
	}
	if strings.Contains(strings.Split(m.View().Content, "\n")[0], "48;2;") {
		t.Fatal("highlight stayed after release outside")
	}
}

func TestDragIgnoredWithBoxUp(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	press(m, "/")
	mouse(m, tea.MouseClickMsg{X: 5, Y: 2, Button: tea.MouseLeft})
	mouse(m, tea.MouseMotionMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	mouse(m, tea.MouseReleaseMsg{X: 90, Y: 8, Button: tea.MouseLeft})
	if len(srv.calls) != 0 {
		t.Fatalf("calls %v", srv.calls)
	}
}

func TestMouseModeOn(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatal("mouse tracking isn't on")
	}
}

func TestWheelScrollsColumnUnderPointer(t *testing.T) {
	var cards []board.Card
	for i := range 12 {
		cards = append(cards, card("b"+strconv.Itoa(i+1), "card "+strconv.Itoa(i+1), board.Doing, "A", time.Hour))
	}
	m := view(t, &fakeServer{cards: cards}, 60, 12) // 9 body rows, 2 lines a card
	m.View()
	row := m.row
	mouse(m, tea.MouseWheelMsg{X: 25, Y: 4, Button: tea.MouseWheelDown})
	if m.top[1] != 3 || m.top[0] != 0 || m.row != row || m.col != 0 {
		t.Fatalf("top %v, cursor %d,%d", m.top, m.col, m.row)
	}
	// The poll doesn't throw it back.
	m.Update(tickMsg{})
	m.Update(m.read()())
	if m.top[1] != 3 {
		t.Fatalf("a read scrolled back: %v", m.top)
	}
	mouse(m, tea.MouseWheelMsg{X: 25, Y: 4, Button: tea.MouseWheelUp})
	mouse(m, tea.MouseWheelMsg{X: 25, Y: 4, Button: tea.MouseWheelUp})
	if m.top[1] != 0 {
		t.Fatalf("top %v", m.top)
	}
	for range 20 {
		mouse(m, tea.MouseWheelMsg{X: 25, Y: 4, Button: tea.MouseWheelDown})
	}
	if m.top[1] != 15 {
		t.Fatalf("top %v, want the last page", m.top)
	}
	// The wheel works with a box up.
	press(m, "/")
	mouse(m, tea.MouseWheelMsg{X: 25, Y: 4, Button: tea.MouseWheelUp})
	if m.top[1] != 15-3 {
		t.Fatalf("wheel ignored with the box up: %v", m.top)
	}
}

// manyCards is n cards in todo, "card 1" and so on, with ids b1...
func manyCards(n int) []board.Card {
	var cards []board.Card
	for i := range n {
		cards = append(cards, card("b"+strconv.Itoa(i+1), "card "+strconv.Itoa(i+1), board.Todo, "A", time.Hour))
	}
	return cards
}

// The cursor's own card grows (someone else edits its title) at the bottom
// of the window: it is scrolled to still show.
func TestFollowsWhenCursorCardGrows(t *testing.T) {
	srv := &fakeServer{cards: manyCards(12)}
	m := view(t, srv, 60, 12)
	press(m, "G")
	srv.cards[11].Title = strings.Repeat("grown ", 12)
	m.Update(m.read()())
	_, end := m.span(m.col, m.row)
	if end > m.top[0]+m.bodyRows() {
		t.Fatalf("the cursor's card runs off the bottom: end %d, top %d", end, m.top[0])
	}
}

// A card above the cursor grows, which pushes the cursor's card down out of
// the window: it is scrolled back.
func TestFollowsWhenCardAboveGrows(t *testing.T) {
	srv := &fakeServer{cards: manyCards(12)}
	m := view(t, srv, 60, 12)
	press(m, "G")
	srv.cards[10].Title = strings.Repeat("grown ", 12)
	m.Update(m.read()())
	start, end := m.span(m.col, m.row)
	if start < m.top[0] || end > m.top[0]+m.bodyRows() {
		t.Fatalf("the cursor's card isn't shown: %d-%d, top %d", start, end, m.top[0])
	}
}

// Clicking a card that is partly shown doesn't scroll, so the second click
// of a double click is on the same card.
func TestDoubleClickOnPartlyShownCard(t *testing.T) {
	m := view(t, &fakeServer{cards: manyCards(12)}, 60, 12) // 9 rows, 2 lines a card
	m.top[0] = 1                                            // card 1 has its id line cut off
	m.View()
	click(m, 5, 2) // card 1's meta line, the top line shown
	click(m, 5, 2)
	if m.box == nil || m.boxID != "b1" {
		t.Fatalf("no edit box for b1: %v %q", m.box != nil, m.boxID)
	}
}

// shown is whether the cursor's card is wholly inside the column's window.
func shown(m *Model) bool {
	start, end := m.span(m.col, m.row)
	return start >= m.top[m.col] && end <= m.top[m.col]+m.bodyRows()
}

// A double click on the bottom-most card opens the box, which makes the
// window shorter: the card is still shown.
func TestDoubleClickBottomCardStaysShown(t *testing.T) {
	cards := manyCards(12)
	cards[3].Notes = "some notes" // the edit box is two lines, so shorter window
	m := view(t, &fakeServer{cards: cards}, 60, 12)
	m.View()
	y := m.lay.bodyEnd - 1 // the last line of the bottom card
	click(m, 5, y)
	click(m, 5, y)
	if m.box == nil {
		t.Fatal("no edit box")
	}
	if !shown(m) {
		t.Fatalf("the card is hidden: top %v rows %d", m.top, m.bodyRows())
	}
}

// A window too small for the headings, rules and a row of cards still
// draws, and never more rows than it has.
func TestTinyWindowDrawsWithinItsRows(t *testing.T) {
	for h := 1; h <= 5; h++ {
		for w := 1; w <= 10; w++ {
			m := view(t, &fakeServer{cards: sample()}, w, h)
			got := plain(m)
			if n := strings.Count(got, "\n") + 1; n > h {
				t.Errorf("%dx%d window drew %d rows:\n%s", w, h, n, got)
			}
			press(m, "j", "l", "s")
			m.View()
		}
	}
}

// A card the user added, or is on, says "you": "A" is only the stored key.
func TestOwnCardsSayYou(t *testing.T) {
	m := view(t, &fakeServer{}, 120, 30)
	for _, c := range []board.Card{
		card("b1", "one", board.Todo, "A", time.Hour),
		{ID: "b2", On: "A", By: board.From{Tab: "t", Key: "1B1"}, Moved: clock.Add(-time.Hour).Unix()},
	} {
		if got := m.meta(c); got != "you · 1h" {
			t.Errorf("%s: %q", c.ID, got)
		}
	}
}

// With vim keys off the board moves with the arrows alone.
func TestLettersDoNothingWithVimOff(t *testing.T) {
	m := view(t, &fakeServer{cards: sample()}, 120, 30)
	m.Vim = func() bool { return false }
	at := func() [2]int { return [2]int{m.col, m.row} }
	press(m, "down")
	start := at()
	for _, k := range []string{"j", "k", "g", "g", "G", "h", "l"} {
		press(m, k)
		if at() != start {
			t.Fatalf("%s moved the cursor from %v to %v", k, start, at())
		}
	}
	press(m, "right")
	if at() == start {
		t.Error("right doesn't move with vim off")
	}
}

// The board reads the setting as it is now, so a change applies to a board
// that's already open.
func TestVimFollowsTheSettingsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	vim := vimFrom(path)
	if !vim() {
		t.Error("vim is on by default")
	}
	if err := os.WriteFile(path, []byte(`{"vim": false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if vim() {
		t.Error("still on after the file turned it off")
	}
}

// With vim keys off a card moves with shift and an arrow, and the hint says so.
func TestShiftArrowsMoveACard(t *testing.T) {
	srv := &fakeServer{cards: sample()}
	m := view(t, srv, 120, 30)
	m.Vim = func() bool { return false }
	if h := fmt.Sprint(m.Hints()); !strings.Contains(h, "⇧←/→") || strings.Contains(h, "H/L") {
		t.Fatalf("hints %s", h)
	}
	press(m, "shift+right")
	if got := srv.last(); got != "Update(b14 column=doing)" {
		t.Fatalf("got %q", got)
	}
	press(m, "shift+left")
	if got := srv.last(); got != "Update(b14 column=todo)" {
		t.Fatalf("got %q", got)
	}
}
