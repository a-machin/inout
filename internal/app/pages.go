package app

// This file is what the pages share: the overview, Catch me up and the
// project's changes. Each takes every key but the window's own. The overview and
// Catch me up take the whole window above the bottom bar, and each is a row that
// next and previous walk through. Changes takes the session panel and has no row.

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/keys"
)

// pageRect is where a full-screen page goes.
func pageRect(window Rect) Rect { return Rect{Y: window.Y, W: window.W, H: window.H - 1} }

// pageClose is at the right of a full-screen page's top edge: a click on it
// closes the page, as esc does.
const pageClose = "esc ×"

// pageCloseAt is the button on a page w wide, "" for one too narrow to have
// it beside its title.
func pageCloseAt(w int) string {
	if w < 36 {
		return ""
	}
	return pageClose
}

// onPageClose reports whether x, y of page p is on its close button.
func (m *Model) onPageClose(p Float, x, y int) bool {
	w := m.slotRect(p).W
	from := w - 2 - ansi.StringWidth(pageClose)
	return y == 0 && pageCloseAt(w) != "" && x >= from && x < from+ansi.StringWidth(pageClose)
}

// pageCloseHover is the close button of page p under x, y.
func (m *Model) pageCloseHover(p Float, x, y int) hoverSpot {
	return spanSpot(x, y, 0, m.slotRect(p).W, func(x int) bool { return m.onPageClose(p, x, y) })
}

// pageShowing is the column 2 row of the page that's up.
func (m *Model) pageShowing() (listRowKind, bool) {
	switch m.shell.float.(type) {
	case *overviewPage:
		return lrOverview, true
	case *catchupPage, *awayPage:
		return lrCatchUp, true
	}
	return 0, false
}

// openPage shows the global page of column 2 row kind, in place of any other
// float; one already up stays.
func (m *Model) openPage(kind listRowKind) tea.Cmd {
	if at, ok := m.pageShowing(); ok && at == kind {
		return nil
	}
	switch kind {
	case lrOverview:
		return m.openOverview()
	case lrCatchUp:
		return m.openCatchUp()
	}
	return nil
}

// togglePage is the page's key: it opens it, and closes it once it shows.
func (m *Model) togglePage(kind listRowKind) tea.Cmd {
	if at, ok := m.pageShowing(); ok && at == kind {
		return m.CloseFloat()
	}
	return m.openPage(kind)
}

// global reports whether the row opens one of the global pages. Moving the
// cursor onto it opens nothing: enter or a click does.
func (r listRow) global() bool { return r.Kind == lrOverview || r.Kind == lrCatchUp }

// pageRows are the rows of Everything's lists that open the global pages.
func pageRows(m *Model) []listRow {
	if len(m.sessionIDs()) == 0 {
		return nil
	}
	catchUp := "Catch me up"
	if been := m.beenAway(); been != "" {
		catchUp = been
	}
	return []listRow{
		{Kind: lrOverview, Symbol: "▦", Left: "Overview", Right: m.rowKey(keys.Overview), Selectable: true},
		{Kind: lrCatchUp, Symbol: "◎", Left: catchUp, Right: m.rowKey(keys.CatchUp), Selectable: true},
	}
}
