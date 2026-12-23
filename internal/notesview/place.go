package notesview

// This file is where the cursor was in each of the notes, kept in InOut's
// folder for the next editor: when the session the notes are open in ends
// they open in another, and A may be in the middle of a sentence.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Place is where the cursor was in a note. The notes can change before
// they're next open, so it has the text of its line and of those either side.
type Place struct {
	Row    int    `json:"row"`
	Col    int    `json:"col"` // in characters
	Line   string `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
	AtEnd  bool   `json:"atEnd"` // on an empty last line: A goes on at the end, whatever is there now
	Shown  bool   `json:"shown"` // the note was the one shown
}

// lineAt is line i of n, "" past either end.
func (n *note) lineAt(i int) string {
	if i < 0 || i >= len(n.lines) {
		return ""
	}
	return string(n.lines[i])
}

func (n *note) place() Place {
	return Place{Row: n.row, Col: n.col, Line: n.lineAt(n.row), Before: n.lineAt(n.row - 1), After: n.lineAt(n.row + 1),
		AtEnd: n.row == len(n.lines)-1 && len(n.lines[n.row]) == 0}
}

// toEnd puts the cursor on an empty line at the end of the notes, so that
// what A types joins no line already there. Without one there it's under the
// text, and isn't in the file until A types on it.
func (n *note) toEnd() {
	n.row = len(n.lines) - 1
	n.col = len(n.lines[n.row])
	if n.col > 0 {
		n.split()
		n.under = true
	}
}

// onUnder is whether the cursor is on the line toEnd put under the text.
func (n *note) onUnder() bool { return n.under && n.row == len(n.lines)-1 }

// useUnder makes that line one of the text if the cursor is on it.
func (n *note) useUnder() { n.under = n.under && !n.onUnder() }

// goTo puts the cursor at p, or at the end of the notes with none, as in notes
// that haven't been open before, or when A left off there.
func (n *note) goTo(p *Place) {
	n.placed = true
	if p == nil || p.AtEnd {
		n.toEnd()
		return
	}
	n.row = len(n.lines) - 1
	n.col = len(n.lines[n.row])
	row, best := p.Row, 0
	for i := range n.lines {
		s := n.like(i, p)
		if s > best || s == best && s > 0 && abs(i-p.Row) < abs(row-p.Row) {
			row, best = i, s
		}
	}
	if row < 0 || row >= len(n.lines) {
		return // the notes are shorter now: their end
	}
	n.row = row
	n.col, _ = glyphAt(n.lines[row], colIn(n.lineAt(row), p))
}

// like is how much line i of n is like the one the cursor was on at p, and
// the lines either side like those there, 0 for not at all. Empty lines say
// little, as any is like any other.
func (n *note) like(i int, p *Place) int {
	score := 0
	for _, l := range []struct {
		now, was string
		same     int
	}{{n.lineAt(i), p.Line, 4}, {n.lineAt(i - 1), p.Before, 2}, {n.lineAt(i + 1), p.After, 2}} {
		if l.now == l.was && strings.TrimSpace(l.was) != "" {
			score += l.same
		}
	}
	if p.Line == "" && n.lineAt(i) == "" {
		score++
	}
	return score
}

// colIn is the cursor's place in line, which may have changed since p: with
// the same text after it or before it, else at the end.
func colIn(line string, p *Place) int {
	was, now := []rune(p.Line), []rune(line)
	col := max(0, min(p.Col, len(was)))
	before, after := string(was[:col]), string(was[col:])
	switch {
	case line == p.Line:
		return col
	case after != "" && strings.HasSuffix(line, after):
		return len(now) - (len(was) - col)
	case before != "" && strings.HasPrefix(line, before):
		return col
	}
	return len(now)
}

func abs(i int) int { return max(i, -i) }

// keepPlaces keeps where the cursor is in each note that has been read, when
// it has moved since that was last done, and which note is shown.
func (m *Model) keepPlaces() {
	for i, n := range m.tabs {
		p := n.place()
		if !n.placed {
			// Not read: its cursor stays where it was kept.
			was := m.files.Place(n.name)
			if was == nil || !m.chose {
				continue
			}
			p = *was
		}
		p.Shown = i == m.cur
		// The notes open without one, so failing to keep it isn't an error.
		if (!n.wasKept || p != n.kept) && m.files.SetPlace(n.name, p) == nil {
			n.kept, n.wasKept = p, true
		}
	}
}

// scrolled is what goes over when the editor is swapped for a new build of
// itself (tabprog.Swap): how far each note was scrolled. The rest is in the
// files, the text and where the cursor is (keepPlaces) with it.
type scrolled struct {
	W, H int
	Top  [2]int
	Away [2]bool // by the wheel, so the cursor may be off the screen
}

// carry gives that, ok only when it's all there is to lose: a text that isn't
// all in its file, one that hasn't been read, or one with some selected isn't.
func (m *Model) carry() (at any, ok bool) {
	if !m.asked || !m.hung.IsZero() || m.edging || m.resuming != nil {
		return nil, false
	}
	s := scrolled{W: m.w, H: m.h}
	for i, n := range m.tabs {
		if !n.loaded || n.dirty || n.failed || n.waits || n.err != "" || len(n.held) > 0 || n.sel != nil {
			return nil, false
		}
		s.Top[i], s.Away[i] = n.top, n.away
	}
	return s, true
}

// resume has the editor go on at s, once the notes have been read (goOn).
func (m *Model) resume(s scrolled) {
	if s.W > 0 && s.H > 0 {
		m.w, m.h = s.W, s.H
	}
	m.resuming = &s
}

// goOn scrolls each note as it was.
func (m *Model) goOn() {
	for i, n := range m.tabs {
		n.top, n.away = m.resuming.Top[i], m.resuming.Away[i]
	}
	m.resuming = nil
}

// showLast shows the note the last editor showed, unless A has gone to one
// already. What they typed meanwhile is for that note. It may not have been
// read: what A types then waits for it, where the project's notes would put
// A's own in a file that Claudes read. Until it's known which note that was,
// it's looked for again at each check of the files.
func (m *Model) showLast(places [2]*Place) {
	if m.chose {
		return
	}
	for i, p := range places {
		if p == nil && !m.tabs[i].loaded {
			continue
		}
		m.chose = true
		if p != nil && p.Shown && i != m.cur {
			was, n := m.tabs[m.cur], m.tabs[i]
			n.held, was.held = append(was.held, n.held...), nil
			m.cur = i
			return
		}
	}
}

func (d diskFiles) placeFile(name string) string {
	return d.inState(name, "cursors", ".json")
}

// Place is where SetPlace last put name's cursor, nil for nowhere.
func (d diskFiles) Place(name string) *Place {
	b, err := os.ReadFile(d.placeFile(name))
	var p Place
	var has struct{ Row *int } // a file without one has no place in it
	if err != nil || json.Unmarshal(b, &p) != nil || json.Unmarshal(b, &has) != nil || has.Row == nil {
		return nil
	}
	return &p
}

// SetPlace keeps p for name's next Place.
func (d diskFiles) SetPlace(name string, p Place) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	path := d.placeFile(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path) // an editor killed here leaves the last one whole
}

func (f *foundFiles) Place(name string) *Place {
	files, err := f.found()
	if err != nil {
		return nil
	}
	return files.Place(name)
}

func (f *foundFiles) SetPlace(name string, p Place) error {
	files, err := f.found()
	if err != nil {
		return err
	}
	return files.SetPlace(name, p)
}
