// Package boardview is `inout board`: the program in a project's board tab,
// where A reads the project's board of cards in three columns (todo, in
// progress, done) and moves about it.
package boardview

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/board"
)

// pollEvery is how often the board is read for changes.
const pollEvery = time.Second

// Server is how the view reaches the board. Send's error text is shown on
// the status line as it is.
type Server interface {
	List() ([]board.Card, error)
	Add(title, notes, column string) (board.Card, error)
	Update(id string, column, title, notes *string, take *bool) (board.Card, error)
	Delete(id string) error
	Send(id string) error
}

// Colours are the theme's colours by name (text, muted, border, selected,
// working, done), as #rrggbb; one missing is drawn in the terminal's own
// colour.
type Colours map[string]string

// ColoursFrom reads the colours InOut gives a board tab, as it gives a
// plugin panel: INOUT_COLOUR_<NAME>.
func ColoursFrom(getenv func(string) string) Colours {
	c := Colours{}
	for _, name := range []string{"text", "muted", "border", "selected", "working", "done"} {
		if v := getenv("INOUT_COLOUR_" + strings.ToUpper(name)); v != "" {
			c[name] = v
		}
	}
	return c
}

// Messages the view's commands give back.
type (
	readMsg struct {
		cards []board.Card
		err   error
	}
	tickMsg struct{}
)

// Model is the board tab's view.
type Model struct {
	srv     Server
	colours Colours
	now     func() time.Time
	w, h    int

	cols   [3][]board.Card // the cards in each column, as List gave them
	loaded bool            // the first read has answered
	status string          // what A needs to know, in place of the hints

	col, row int    // the selected card; row is 0 in an empty column
	top      [3]int // the first line of each column drawn, for scrolling
	pendingG bool   // a g waits for the second
}

// New is the view of the board srv reaches, drawn in colours; now says what
// time it is, for the ages on the cards.
func New(srv Server, colours Colours, now func() time.Time) *Model {
	return &Model{srv: srv, colours: colours, now: now, w: 80, h: 24}
}

func (m *Model) Init() tea.Cmd { return m.read() }

func (m *Model) read() tea.Cmd {
	return func() tea.Msg {
		cards, err := m.srv.List()
		return readMsg{cards, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case readMsg:
		m.took(msg)
		m.follow()
		return m, tea.Tick(pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
	case tickMsg:
		return m, m.read()
	case tea.KeyPressMsg:
		cmd := m.key(msg)
		m.follow()
		return m, cmd
	}
	m.follow()
	return m, nil
}

// took puts the cards a read gave in their columns. The cursor stays on the
// same card if it is still on the board, even in another column, otherwise
// on the card now at its place, or the last one.
func (m *Model) took(msg readMsg) {
	m.loaded = true
	if msg.err != nil {
		m.status = "Can't read the board: " + msg.err.Error()
		return
	}
	if strings.HasPrefix(m.status, "Can't read") {
		m.status = ""
	}
	id := ""
	if c, ok := m.selected(); ok {
		id = c.ID
	}
	m.cols = [3][]board.Card{}
	for _, c := range msg.cards {
		for i, name := range board.Columns {
			if c.Column == name {
				m.cols[i] = append(m.cols[i], c)
			}
		}
	}
	if id != "" {
		for i := range m.cols {
			for j, c := range m.cols[i] {
				if c.ID == id {
					m.col, m.row = i, j
					return
				}
			}
		}
	}
	m.clamp()
}

// clamp keeps the cursor on a card, or at row 0 of an empty column.
func (m *Model) clamp() {
	m.row = max(min(m.row, len(m.cols[m.col])-1), 0)
}

// selected is the card the cursor is on, if the column has one.
func (m *Model) selected() (board.Card, bool) {
	if m.row < len(m.cols[m.col]) {
		return m.cols[m.col][m.row], true
	}
	return board.Card{}, false
}

// key does what key msg does: move about the board.
func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	g := m.pendingG
	m.pendingG = false
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "j", "down":
		m.row = min(m.row+1, max(len(m.cols[m.col])-1, 0))
	case "k", "up":
		m.row = max(m.row-1, 0)
	case "h", "left":
		m.toColumn(m.col - 1)
	case "l", "right":
		m.toColumn(m.col + 1)
	case "g":
		if g {
			m.row = 0
		} else {
			m.pendingG = true
		}
	case "G":
		m.row = max(len(m.cols[m.col])-1, 0)
	}
	return nil
}

// toColumn moves the cursor to column i, if there is one, keeping its row
// when the column has it and going to the last card when not.
func (m *Model) toColumn(i int) {
	if i < 0 || i >= len(m.cols) {
		return
	}
	m.col = i
	m.clamp()
}

func (m *Model) colour(name string) color.Color {
	if c := m.colours[name]; c != "" {
		return lipgloss.Color(c)
	}
	return lipgloss.NoColor{}
}
