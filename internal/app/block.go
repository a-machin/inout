package app

// This file is the shell's block contract: the blocks in the two columns,
// how the shell draws their borders and titles round what each block draws,
// and the state the shell keeps for them. The terminal isn't a Block: it's
// the shell's own, as its keys go to the program, but it has BlockTerminal
// for focus. Each column block lives in its own file (everything.go,
// projects.go, listblock.go, sessionblock.go).

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/layout"
)

// Rect is a rectangle of the window in cells, from its top-left corner.
type Rect = layout.Rect

// BlockID names the six places focus can be.
type BlockID int

const (
	BlockNone       BlockID = iota
	BlockEverything         // column 1, top
	BlockProjects           // column 1, under it (or column 1's swapped content)
	BlockList               // column 2: the project, the top level or Everything's lists
	BlockSession            // column 2, under the list
	BlockTerminal           // the open session
	BlockSide               // its side view (sideview.go), beside it or over it
)

// Block is one of the blocks in the columns. The shell draws its border,
// its title on the top edge and the blue border when it has focus; the
// block draws what's inside.
type Block interface {
	// Title is the left and right text on the top border ("EVERYTHING", "^⇧g what needs you").
	// The right has no hints for what's selected: those are Hints'.
	Title(m *Model) (left, right string)
	// Rows is how tall the block wants to be, border included, in a
	// column w wide with avail rows free; 0 takes what's left, and less
	// than 0 means the block doesn't show.
	Rows(m *Model, w, avail int) int
	// View draws the inside, w×h cells.
	View(m *Model, w, h int, focused bool) string
	// Key gets every key first while the block has focus (a search field
	// takes everything); false lets the shell resolve it to an action.
	Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)
	// Do runs a named action (list-down, list-open, rename...), n its count.
	// false means "not mine here": for list-down/list-up at the end of the
	// list, the shell moves focus to the block below/above.
	Do(m *Model, a keys.Action, n int) (bool, tea.Cmd)
	// Mouse gets a press, motion or release inside the block, X/Y relative
	// to its inside. The shell focuses the block on a press first, and
	// sends motion and release to the block the press went to.
	Mouse(m *Model, e BlockMouse) tea.Cmd
	// Wheel scrolls by delta rows (+ down) without moving focus.
	Wheel(m *Model, delta int)
	// Hints are the bottom bar's buttons while the block has focus.
	Hints(m *Model) []Hint
	// Focusable reports whether focus can land on it now.
	Focusable(m *Model) bool
	// Focused tells the block focus arrived, from (the block it came from)
	// so it can put its highlight where the Keys page says.
	Focused(m *Model, from BlockID)
}

// BlockMouseKind is what the mouse did: pressed, moved or let go.
type BlockMouseKind int

const (
	MousePress BlockMouseKind = iota
	MouseMotion
	MouseRelease
)

type BlockMouse struct {
	X, Y       int            // inside the block, 0-based (may be outside it while dragging)
	WinX, WinY int            // in the window
	Kind       BlockMouseKind // MousePress, MouseMotion, MouseRelease
	Button     tea.MouseButton
	Mod        tea.KeyMod
}

// Dragging something from one block to another (a session onto a
// project): the block that got the press calls m.StartDrag once the mouse moves;
// on release over another block that implements DropTarget, the shell calls
// its Drop with X/Y inside it. A release anywhere else drops nothing.
type Drag struct {
	From BlockID
	Tab  string // the tab being dragged, "" for none
}

// DropTarget is a block something dragged from another block can be let go on.
type DropTarget interface {
	Drop(m *Model, d Drag, x, y int) tea.Cmd
}

// Paster is a block that can have a text box open: while the block has
// focus a paste goes to it first. false means no box is up, and the paste
// goes where it would have.
type Paster interface {
	Paste(m *Model, text string) bool
}

// Hint is one bottom bar button: it shows Key and Label. A click on it runs
// Action, for a key in the keymap: through the focused block's Do first, then
// the window's actions. For a key a mode or a float handles itself it presses
// Press instead, as if A typed it ("enter", "d", "shift+tab"). One with
// neither is two keys that go opposite ways (j/k), and a click does nothing.
// One the program in a tab sent has the tab's id in Tab, and Press goes to that
// program. Anywhere marks one that works wherever A is, which gives way to a
// program's, and Spare one that goes before any of the others.
//
// A list of them has what does something first, then the moves, and the way
// out last: short of room, they go from the right but for the last (fitHints),
// and beside narrow columns only two or three are left.
type Hint struct {
	Key, Label string
	Action     keys.Action
	Press      string
	Tab        string
	Anywhere   bool
	Spare      bool
}

// Scope is what column 2 shows: a project's (or the top level's) list, or
// Everything's.
type Scope int

const (
	ScopeProject    Scope = iota // a project (or the top level, Project "")
	ScopeEverything              // Everything picked: column 2 shows Waiting / Working / Finished
)

// Selection is where the window is: what column 2 shows, the window's
// project and the open session.
type Selection struct {
	Scope   Scope
	Project string // the window's project, "" the top level
	Tab     string // the open session (the terminal), "" none
	Viewing string // the project column 2 stays on with its repo's main agent open, "" for none
}

// shellState is everything the shell keeps for its blocks. What only one
// block needs is in that block's struct.
type shellState struct {
	focus      BlockID
	everything *everythingBlock    // everything.go
	projects   *projectsBlock      // projects.go
	list       *listBlock          // listblock.go
	session    *sessionBlock       // sessionblock.go
	side       sideBlock           // sideview.go
	sideTab    string              // the tab whose side view last had focus
	col1       Block               // column 1's swapped content, nil for Everything + Projects (search)
	float      Float               // the open float, nil for none (floatslot.go)
	under      []Float             // the floats OpenFloatOver put it over, the last one under it
	back       BlockID             // where focus goes when the last float closes
	backTab    string              // and the tab the terminal showed then, to go back to
	overlays   []Overlay           // over everything, drawn in order; never take keys
	lastTab    map[string]string   // each project's last open session, by project id ("" top level)
	places     placesState         // the way back from a project's harness, forum or board (places.go)
	steady     bool                // the window is moving beneath an open page, which stays up
	flags      map[string]keptFlag // each tab's flag, once it has gone out and until A types there
	visits     projectVisits       // the projects the window was in before this one (lastproject.go)
	view       viewState           // the project column 2 stays on with its repo's main agent open (repocolumn.go)
	repoAsk    repoAsk             // the repo's main agent asked for that hasn't come
	scope      Scope
	drag       BlockID // the block a mouse press went to, until release
	pressFrom  BlockID // the block that had the keys before that press
	over       int     // the column that had slid out after the last Update (columnMoved)
	focusWas   BlockID // the block that had focus after the last Update (columnMoved)
	dragX      int     // where the mouse is while something is dragged
	dragY      int
	dragged    *Drag // what that block started dragging (StartDrag), nil for nothing
	fold       bool  // a z typed in a list block, waiting for the a of za
	// onSelect is who to tell when the selection changes (OnSelect), and
	// told is the selection they were last told of.
	onSelect []func(prev, now Selection)
	told     Selection
	// stand is a Block standing in for a slot's own, by id: tests put one
	// there for behaviour the slot's own block doesn't have yet.
	stand map[BlockID]Block
}

// newShellState is the shell as a window starts: the four column blocks,
// and focus on the terminal, so keys go to the program as they always have.
func newShellState() shellState {
	return shellState{
		overlays:   []Overlay{cardOverlay{}}, // under the toast, which goes by itself
		focus:      BlockTerminal,
		focusWas:   BlockTerminal,
		everything: newEverythingBlock(),
		projects:   newProjectsBlock(),
		list:       newListBlock(),
		session:    newSessionBlock(),
		lastTab:    map[string]string{},
	}
}

// shellLayout is where each part of the window goes now: the columns go
// while zoomed, and one may have slid out over the rest (slidOut).
func (m *Model) shellLayout() layout.Shell {
	sh := layout.ShellFor(m.w, m.h, m.zoomed, m.set.Layout == "compact", m.set.TopBar,
		layout.Widest{Col1: m.set.Column1Width, Col2: m.set.Column2Width})
	if col := m.slidOut(sh); col > 0 {
		return sh.SlideOut(col)
	}
	return sh
}

// blockAt is the block id names, nil for the terminal and none.
// Column 1's swapped content (SetColumn1) is in the Projects slot.
func (m *Model) blockAt(id BlockID) Block {
	if id == BlockProjects && m.shell.col1 != nil {
		return m.shell.col1
	}
	if b, ok := m.shell.stand[id]; ok {
		return b
	}
	switch id {
	case BlockEverything:
		return m.shell.everything
	case BlockProjects:
		return m.shell.projects
	case BlockList:
		return m.shell.list
	case BlockSession:
		return m.shell.session
	case BlockSide:
		return m.shell.side
	}
	return nil
}

// SetColumn1 puts b in column 1 in place of the Projects block: it's
// drawn under Everything with the shell's border and b's title, and takes
// the Projects slot for focus (BlockProjects). Everything stays drawn but
// can't take focus while b is there, so focus on it moves to b. nil puts
// the Projects block back. Search uses it.
func (m *Model) SetColumn1(b Block) {
	m.shell.col1 = b
	from := m.shell.focus
	if from != BlockEverything && from != BlockProjects {
		return
	}
	// Whatever had the Projects slot has gone, so the block there now is
	// told focus arrived, as if it came from where focus was.
	m.shell.focus = BlockProjects
	m.nav.Reset()
	m.shell.fold = false
	if !m.focusable(BlockProjects) {
		m.shell.focus = BlockTerminal
		return
	}
	m.blockAt(BlockProjects).Focused(m, from)
}

// column is the blocks stacked in a column, top first.
type column []BlockID

// columnRects stacks the blocks of col down r: each block whose Rows is
// more than 0 gets what it asks for (never more than is left), the one
// asking 0 takes what remains, and one asking less than 0 gets no rows.
func (m *Model) columnRects(r Rect, col column) []Rect {
	rects, _ := m.columnStack(r, col)
	return rects
}

// roomy is a block that takes what remains of its column and says how many
// rows it would fill with nothing left out, its blank ones too.
type roomy interface{ Wants(m *Model) int }

// columnStack is columnRects, and how many blank rows part each block's title
// from what's in it: one, when the column has the room with everything in it
// showing, else none. With a frame round every block there are none, as the
// frames part them.
func (m *Model) columnStack(r Rect, col column) (rects []Rect, gap int) {
	if m.answers == nil {
		return m.stackColumn(r, col)
	}
	a := answered(&m.answers.stacks, func(a *stackAnswer) bool { return a.r == r && a.top == col[0] }, func() stackAnswer {
		rects, gap := m.stackColumn(r, col)
		return stackAnswer{r: r, top: col[0], rects: rects, gap: gap}
	})
	return a.rects, a.gap
}

func (m *Model) stackColumn(r Rect, col column) (rects []Rect, gap int) {
	m.working(askColumnStack)
	want := make([]int, len(col))
	fixed, rest, shown := 0, -1, 0
	for i, id := range col {
		if n := m.blockAt(id).Rows(m, r.W, r.H-fixed); n > 0 {
			want[i] = min(n, r.H-fixed)
			fixed += want[i]
			shown++
		} else if n == 0 {
			rest = i
		}
	}
	if rest >= 0 && m.oneFrame() && !(slices.Contains(col, BlockEverything) && m.shell.everything.cut(m)) {
		if b, ok := m.blockAt(col[rest]).(roomy); ok && fixed+shown+b.Wants(m)+3 <= r.H {
			gap = 1
			fixed = 0
			for i := range want {
				if want[i] > 0 {
					want[i]++
				}
				fixed += want[i]
			}
		}
	}
	if rest >= 0 {
		want[rest] = r.H - fixed
	}
	out := make([]Rect, len(col))
	y := r.Y
	for i := range col {
		out[i] = Rect{X: r.X, Y: y, W: r.W, H: want[i]}
		y += want[i]
	}
	return out, gap
}

// The columns: Everything above Projects in column 1, the list above the
// Session block in column 2.
var (
	column1 = column{BlockEverything, BlockProjects}
	column2 = column{BlockList, BlockSession}
)

// columnLayers draws what sh has beside the terminal: the columns that have
// a place there, column 1's foot, and the rail. One that has slid out over
// the terminal is overLayers'.
func (m *Model) columnLayers(sh layout.Shell) []*lipgloss.Layer {
	var layers []*lipgloss.Layer
	if sh.Over != 1 {
		layers = m.columnBoxes(layers, sh.Col1, column1, sh.Col1.W)
	}
	if sh.Over != 2 {
		layers = m.columnBoxes(layers, sh.Col2, column2, sh.Col2.W)
	}
	if sh.Foot.W > 0 {
		layers = append(layers, lipgloss.NewLayer(m.footRow(sh.Foot.W)).X(sh.Foot.X).Y(sh.Foot.Y))
	}
	if sh.Rail.W > 0 {
		layers = append(layers, lipgloss.NewLayer(m.railBox(sh.Rail)).X(sh.Rail.X).Y(sh.Rail.Y))
	}
	return layers
}

// overLayers draws the column that has slid out, as wide as it has got to,
// on top of layers.
func (m *Model) overLayers(layers []*lipgloss.Layer, sh layout.Shell) []*lipgloss.Layer {
	switch r := overRect(sh); sh.Over {
	case 1:
		return m.columnBoxes(layers, r, column1, m.slideWidth(r.W))
	case 2:
		return m.columnBoxes(layers, r, column2, m.slideWidth(r.W))
	}
	return layers
}

// columnBoxes adds the blocks of col, stacked down r and cut to w cells
// wide, to layers.
func (m *Model) columnBoxes(layers []*lipgloss.Layer, r Rect, col column, w int) []*lipgloss.Layer {
	if r.W == 0 {
		return layers
	}
	rects, gap := m.columnStack(r, col)
	for i, at := range rects {
		box := m.drawBlockIn(m.blockAt(col[i]), at, m.shell.focus == col[i], gap)
		if box == "" {
			continue
		}
		if w < at.W {
			box = shrinkBox(box, at.W, w, at.H)
		}
		layers = append(layers, lipgloss.NewLayer(box).X(at.X).Y(at.Y))
	}
	return layers
}

// footRow is column 1's foot, w wide: how to get help at the left and the
// app's name at the right, the name left out when both don't fit.
func (m *Model) footRow(w int) string {
	keyStyle := lipgloss.NewStyle().Foreground(m.theme.Focus)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	help := ""
	if k := m.keymap.KeyFor(keys.Help); k != "" {
		help = " " + keyStyle.Render(shortKey(k)) + " " + muted.Render("help")
	}
	used, label := ansi.StringWidth(help), ansi.StringWidth(appLabel)
	if used+2+label+1 > w {
		return fit(help, w)
	}
	return help + strings.Repeat(" ", w-used-label-1) + muted.Render(appLabel) + " "
}

// drawBlock is block b drawn in r: its border, blue when focused and the
// border colour otherwise, with its title's left text at the left of the
// top edge and its right text at the right, and what the block draws
// inside. A block too small for a border draws nothing.
func (m *Model) drawBlock(b Block, r Rect, focused bool) string {
	return m.drawBlockIn(b, r, focused, 0)
}

// drawBlockIn is drawBlock with gap blank rows under the title. Without the
// focus and with frames round only what has it, the block is a panel: a
// lighter background, its title on a thin line and one down its right.
func (m *Model) drawBlockIn(b Block, r Rect, focused bool, gap int) string {
	if r.W < 2 || r.H < 2 {
		return ""
	}
	if r.H < 3+gap {
		gap = 0
	}
	colour := m.theme.Border
	if focused {
		colour = m.theme.Focus
	}
	line := lipgloss.NewStyle().Foreground(colour)
	left, right := b.Title(m)
	inner := r.W - 2
	e := m.edges(focused)
	rows := []string{line.Render(e.TopLeft) + m.edgeTitle(left, right, inner, line) + line.Render(e.TopRight)}
	body := strings.Split(b.View(m, inner, r.H-2-gap, focused), "\n")
	side := line.Render(e.Left)
	for i := range r.H - 2 {
		row := ""
		if i >= gap && i-gap < len(body) {
			row = body[i-gap]
		}
		rows = append(rows, side+fit(row, inner)+line.Render(e.Right))
	}
	rows = append(rows, line.Render(e.BottomLeft+strings.Repeat(e.Bottom, inner)+e.BottomRight))
	if m.oneFrame() {
		for i := range rows {
			rows[i] = onBackground(rows[i], m.theme.Surface)
		}
	}
	return strings.Join(rows, "\n")
}

// oneFrame reports whether only the place the keys go to has a frame.
func (m *Model) oneFrame() bool { return m.set.Frames == "focused" }

// edges is what a block's frame is drawn with: round it when it has the keys
// or every block has one, else a line down its right alone. Its title's row
// stays a line either way.
func (m *Model) edges(focused bool) lipgloss.Border {
	if focused || !m.oneFrame() {
		return m.theme.Edge
	}
	return lipgloss.Border{TopLeft: " ", TopRight: "│", Left: " ", Right: "│", Bottom: " ", BottomLeft: " ", BottomRight: "│"}
}

// onBackground is row on bg wherever it has no background of its own.
func onBackground(row string, bg color.Color) string {
	r, g, b, _ := bg.RGBA()
	set := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
	row = strings.ReplaceAll(row, "\x1b[m", "\x1b[m"+set)
	return set + strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+set) + "\x1b[m"
}

// edgeTitle is a top edge w cells wide between its corners, drawn in line,
// with left at its left and right at its right, each with a space either
// side and at least one edge cell between them, as the boards draw it
// ("╭ EVERYTHING ── ^⇧g what needs you ╮"). When that doesn't fit, the two go tight
// (" LEFT RIGHT", no edge cells), so a narrow column keeps its key hint;
// only when even that doesn't fit is right left out, then left cut short.
func (m *Model) edgeTitle(left, right string, w int, line lipgloss.Style) string {
	e := m.theme.Edge.Top
	text := lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true)
	muted := lipgloss.NewStyle().Foreground(m.theme.Muted)
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if left != "" && right != "" {
		if lw+rw+5 > w && 1+lw+1+rw <= w {
			l, r := " "+left+" ", right
			return text.Render(l) + m.titleRight(r, muted) + line.Render(strings.Repeat(e, w-ansi.StringWidth(l)-rw))
		}
	}
	l, r := "", ""
	if left != "" {
		l = " " + left + " "
	}
	if right != "" {
		r = " " + right + " "
	}
	if ansi.StringWidth(l)+1+ansi.StringWidth(r) > w {
		r = ""
	}
	if ansi.StringWidth(l) > w {
		l = ""
		if w >= 3 {
			l = " " + ansi.Truncate(left, w-2, "…") + " "
		}
	}
	fill := w - ansi.StringWidth(l) - ansi.StringWidth(r)
	return text.Render(l) + line.Render(strings.Repeat(e, max(fill, 0))) + m.titleRight(r, muted)
}

// titleRight is the right of a top edge: muted, except the key in
// Everything's "^⇧g what needs you", which is purple as S01 draws it.
func (m *Model) titleRight(s string, muted lipgloss.Style) string {
	key := shortKey(m.keymap.KeyFor(keys.GoToNeedsYou))
	before, after, ok := strings.Cut(s, key+" what needs you")
	if key == "" || !ok {
		return muted.Render(s)
	}
	purple := lipgloss.NewStyle().Foreground(m.theme.NeedsYou)
	return muted.Render(before) + purple.Render(key) + muted.Render(" what needs you"+after)
}

// listHints are the bottom bar's buttons in a list block. j/k and h/l
// are two keys each, so clicking them does nothing.
var listHints = []Hint{
	{Key: "⏎", Label: "open", Action: keys.ListOpen},
	{Key: "j/k", Label: "move"}, {Key: "h/l", Label: "block"}, {Key: "esc", Label: "back", Action: keys.ListBack},
}

// emptyBlock is a block with nothing inside that takes no keys, mouse or
// actions, and can take focus unless the window is zoomed: where the
// columns have no place, the one with focus slides out. The column blocks
// start from it, each overriding what it needs.
type emptyBlock struct{}

func (emptyBlock) View(m *Model, w, h int, focused bool) string      { return "" }
func (emptyBlock) Key(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd)   { return false, nil }
func (emptyBlock) Do(m *Model, a keys.Action, n int) (bool, tea.Cmd) { return false, nil }
func (emptyBlock) Mouse(m *Model, e BlockMouse) tea.Cmd              { return nil }
func (emptyBlock) Wheel(m *Model, delta int)                         {}
func (emptyBlock) Hints(m *Model) []Hint                             { return listHints }
func (emptyBlock) Focusable(m *Model) bool                           { return !m.zoomed }
func (emptyBlock) Focused(m *Model, from BlockID)                    {}
