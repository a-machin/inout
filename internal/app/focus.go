package app

// This file is focus: which of the six blocks has it, how the focus keys
// move it between them, and how keys pressed in a list block become the
// named actions the block is given.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
)

// dir is a way focus can move, in the order of layout.Side.
type dir int

const (
	dirLeft dir = iota
	dirDown
	dirUp
	dirRight
)

// neighbours is the block each way from each block (left, down, up,
// right), BlockNone where there's nothing that way. It's the same at every
// width: where the columns have no place, the one focus lands in slides out.
var neighbours = map[BlockID][4]BlockID{
	BlockEverything: {BlockNone, BlockProjects, BlockNone, BlockList},
	BlockProjects:   {BlockNone, BlockNone, BlockEverything, BlockList},
	BlockList:       {BlockProjects, BlockSession, BlockNone, BlockTerminal},
	BlockSession:    {BlockProjects, BlockNone, BlockList, BlockTerminal},
	BlockTerminal:   {BlockList, BlockNone, BlockNone, BlockSide},
	BlockSide:       {BlockTerminal, BlockNone, BlockNone, BlockNone},
}

// moveFocus moves focus to the pane d of the one with the keys, and from the
// outermost pane, or with no split, to the block d of the focused one. A block
// that can't take focus now is passed over for the next one that way; with
// none that way, focus stays where it is.
func (m *Model) moveFocus(d dir) tea.Cmd {
	if tab := m.paneTowards(d); tab != "" {
		m.goToTab(tab)
		return nil
	}
	to := m.blockTowards(d)
	switch {
	case to != BlockNone:
		m.Focus(to)
	case d == dirLeft && m.shell.focus == BlockSide:
		m.Focus(BlockTerminal) // zoomed, a view over the session has nothing else left of it
	}
	return nil
}

// blockTowards is the block moveFocus goes to, BlockNone for none.
func (m *Model) blockTowards(d dir) BlockID {
	to := neighbours[m.shell.focus][d]
	// The table has no loop in any one direction, but a bound costs nothing.
	for range len(neighbours) {
		if to == BlockNone || m.reachable(to) {
			break
		}
		to = neighbours[to][d]
	}
	// Left of column 2 is the row of column 1 the screen is on, which is in
	// the Everything block while Everything is picked.
	if d == dirLeft && to == BlockProjects && m.shell.scope == ScopeEverything && m.focusable(BlockEverything) {
		to = BlockEverything
	}
	if to != BlockNone && !m.reachable(to) {
		return BlockNone
	}
	return to
}

// reachable is focusable for the focus keys, which go by what A can see:
// never the terminal under a side view that covers it, nor a side view that
// isn't on screen.
func (m *Model) reachable(b BlockID) bool {
	switch b {
	case BlockTerminal:
		return !m.sideCovers()
	case BlockSide:
		return m.mainSplit().Side.W > 0
	}
	return m.focusable(b)
}

// focusable reports whether focus can land on b now: the terminal always
// can, any other block when it says so, except Everything while column 1
// is swapped (SetColumn1), when the block in the Projects slot is
// column 1's only focus.
func (m *Model) focusable(b BlockID) bool {
	switch {
	case b == BlockTerminal:
		return true
	case b == BlockEverything && m.shell.col1 != nil:
		return false
	}
	blk := m.blockAt(b)
	return blk != nil && blk.Focusable(m)
}

// Focus moves focus to block b, telling the block where it came from so it
// can put its highlight where the Keys page says. A block that can't take
// focus now doesn't get it.
func (m *Model) Focus(b BlockID) {
	if b == m.shell.focus || !m.focusable(b) {
		return
	}
	from := m.shell.focus
	m.shell.focus = b
	m.dockOut() // the strip has the keys only while the terminal block does
	if from == BlockProjects {
		m.closeSearch(true) // left for another block: the screen stays where it is
	}
	// A count, the g of gg or the z of za typed in one block isn't the next's.
	m.nav.Reset()
	m.shell.fold = false
	if blk := m.blockAt(b); blk != nil {
		blk.Focused(m, from)
	}
}

// FocusedBlock is the block with focus.
func (m *Model) FocusedBlock() BlockID { return m.shell.focus }

// listKey handles key msg while a column block has focus, after the
// window's direct keys and the prefix have had it: the block's own Key
// first, then the moves (keys.Nav, so vim off leaves only the arrows),
// then the list keys (Keymap.List), each given to the block's Do. A key
// none of them takes is dropped: it never reaches the program while a
// list block has focus.
func (m *Model) listKey(blk Block, msg tea.KeyPressMsg) tea.Cmd {
	if m.shell.focus == BlockSide {
		m.nowTyping(msg.String()) // the next key would go to the session if the view went (sideGone)
	}
	if took, cmd := blk.Key(m, msg); took {
		return cmd
	}
	k := msg.String()
	if m.shell.fold {
		// z waits for the a of za, which folds as space does.
		m.shell.fold = false
		if k == "a" {
			return m.listAction(blk, keys.ListFold, 1)
		}
	} else if k == "z" && m.set.Vim && !m.nav.Pending() {
		m.shell.fold = true
		return nil
	}
	// 1-9 are rows to jump to, not counts.
	if a, ok := m.keymap.List(k); ok && a.TabNumber() > 0 {
		m.nav.Reset()
		return m.listAction(blk, a, 1)
	}
	move, count, ok := m.nav.Feed(k)
	if !ok && m.nav.Pending() {
		return nil // a count or the first g of gg
	}
	if ok {
		switch move {
		case keys.Down:
			return m.listAction(blk, keys.ListDown, count)
		case keys.Up:
			return m.listAction(blk, keys.ListUp, count)
		case keys.Top:
			return m.listAction(blk, keys.ListTop, 1)
		case keys.Bottom:
			return m.listAction(blk, keys.ListBottom, 1)
		case keys.Left:
			return m.moveFocus(dirLeft)
		case keys.Right:
			return m.moveFocus(dirRight)
		}
	}
	if a, ok := m.keymap.List(k); ok {
		return m.listAction(blk, a, 1)
	}
	return nil
}

// listAction gives action a (n times) to blk, the focused block, and when
// the block doesn't take it does the shell's part: list-down and list-up
// carry on into the block below or above, list-back goes back to the
// terminal, another block's own key does nothing, and the window's own
// actions (close, rename, move, a numbered row) run as
// from the terminal.
func (m *Model) listAction(blk Block, a keys.Action, n int) tea.Cmd {
	if took, cmd := blk.Do(m, a, n); took {
		return cmd
	}
	at := m.shell.focus
	switch a {
	case keys.ListDown:
		cmd := m.moveFocus(dirDown)
		if at == BlockEverything && m.shell.focus == BlockProjects && m.shell.col1 == nil {
			// j walked onto the first row, so the screen follows it, as k
			// does going up.
			return tea.Batch(cmd, m.shell.projects.land(m, m.col1Shown()))
		}
		return cmd
	case keys.ListUp:
		cmd := m.moveFocus(dirUp)
		if at == BlockProjects && m.shell.focus == BlockEverything {
			// k walked onto the row, so the screen follows it as within a
			// block; ctrl+shift+k only moves focus.
			return tea.Batch(cmd, m.shell.everything.land(m))
		}
		return cmd
	case keys.ListBack:
		m.Focus(BlockTerminal)
		return nil
	case keys.ListTop, keys.ListBottom, keys.ListOpen:
		return nil
	case keys.Archive:
		// From column 2 it's the project column 2 shows; the question is
		// asked on its row in column 1, and focus comes back after it.
		if at == BlockList {
			return m.shell.projects.archiveFrom(m, at)
		}
		return nil
	case keys.NewProject, keys.Restore, keys.Record, keys.NextLink, keys.PrevLink, keys.ListFold:
		return nil // not this block's key
	}
	return m.do(a)
}
