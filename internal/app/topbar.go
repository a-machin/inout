package app

// This file is the top bar: one thin row across the top of the window with
// the counts that matter at a glance, right-aligned, each an icon and a
// number and shown only above 0: plugins' items (in install order), then
// unseen notifications, then tabs that need A. Everything else in the app
// works in the rows under it (Model.h is the window less this row), so the
// bar changes no size calculation.

// crumbSep is between the project and the tab in the breadcrumb, and
// crumbMinWidth the fewest columns worth showing it in.
const (
	crumbSep      = " › "
	crumbMinWidth = 6
)

// topBarItemWidth is the most columns a plugin's top bar item takes.
const topBarItemWidth = 8

// topRows is the rows the top bar takes: none, as the redesign has no top
// bar (its code stays until 3J deletes it).
func (m *Model) topRows() int { return 0 }
