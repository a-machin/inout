package app

// This file is rowList, a column block's own cursor over its rows. A block
// builds its rows from the model each time it needs them, so the cursor is
// kept by the row's key as well as its place: rows come and go as tabs do,
// and the cursor stays on the same row when it can.

// row is one row of a list, as the cursor knows it.
type row struct {
	key string // what the row stands for, unique in its list ("t:<tab id>", "p:<project id>", "harness")
}

// rowList is a block's cursor over its rows and how far they're scrolled.
type rowList struct {
	cur int    // the cursor's place
	key string // the key of the row the cursor is on
	top int    // the first row shown
	// seen is the cursor's place when the list last scrolled to keep it
	// in sight, and h how many rows were shown then, so the list scrolls
	// to it only when it moves (or the list's height changes), and the
	// wheel can scroll it out of sight.
	seen, h int
}

// sync puts the cursor back on its row in rows, which may have moved or
// gone since the cursor was put there. When it has gone, the cursor goes
// to the row keyed fallback if there is one, else stays at its place
// (the last row if the list got shorter).
func (l *rowList) sync(rows []row, fallback string) {
	if l.find(rows, l.key) {
		return
	}
	if fallback != "" && l.find(rows, fallback) {
		return
	}
	l.at(rows, l.cur)
}

// find puts the cursor on the row keyed key, reporting whether there is one.
func (l *rowList) find(rows []row, key string) bool {
	if key == "" {
		return false
	}
	for i, r := range rows {
		if r.key == key {
			l.cur, l.key = i, key
			return true
		}
	}
	return false
}

// at puts the cursor on row i, kept inside the list.
func (l *rowList) at(rows []row, i int) {
	if len(rows) == 0 {
		l.cur, l.key = 0, ""
		return
	}
	l.cur = max(min(i, len(rows)-1), 0)
	l.key = rows[l.cur].key
}

// move moves the cursor n rows (+ down), stopping at the ends, and reports
// whether it moved: false at the end it was moving towards.
func (l *rowList) move(rows []row, n int) bool {
	was := l.cur
	l.at(rows, l.cur+n)
	return l.cur != was
}
