package app

// This file is the palette's HISTORY: the sessions the server finds by what
// was said in them, open or closed, and its two filters. The window only asks
// and draws what came: the server does the searching, so typing never waits.

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

// The palette's filters, by the key that puts each on and takes it off, and
// how the server names them.
const (
	openOnlyKey   = "alt+t"
	closedOnlyKey = "alt+s"
	openOnly      = "open"
	closedOnly    = "closed"
)

// historyScore is a found session's score at its best: under one found by
// name in SESSIONS, over letters scattered through an action's label.
const historyScore = 400

// paletteHistory is what the palette holds of the server's answers.
type paletteHistory struct {
	only    string // "", openOnly or closedOnly
	asked   string // the query and filter last asked for
	ask     string // that ask's id
	found   []protocol.FoundSession
	reading bool // the server hasn't read every conversation yet
	// moved is A having moved the highlight since they last typed: rows that
	// come later then leave it where it is.
	moved bool
}

// takesFind reports whether the server finds old sessions: an older build
// answers a message it doesn't know with an error.
func (m *Model) takesFind() bool {
	t, ok := m.srv.(interface{ TakesFind() bool })
	return ok && t.TakesFind() && m.link == linkUp
}

// paletteQuery is what's typed in the palette, without the : it may start with.
func (m *Model) paletteQuery() string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.palette.input.Value()), ":"))
}

// readHistory has the server read what sessions have said since the palette
// was last open.
func (m *Model) readHistory() {
	if m.takesFind() {
		m.send(protocol.Message{Type: protocol.TypeFind, Open: true})
	}
}

// askHistory asks the server for the sessions to list for the query and
// filter, if they've changed. The rows it has stay until the answer comes.
func (m *Model) askHistory() {
	h, q := &m.palette.history, m.paletteQuery()
	if asked := h.only + " " + q; !m.takesFind() || asked == h.asked {
		return
	} else {
		h.asked = asked
	}
	m.askSeq++
	h.ask = "find-" + strconv.Itoa(m.askSeq)
	if q == "" && h.only != closedOnly {
		h.found, h.reading = nil, false // nothing to look for
		return
	}
	m.send(protocol.Message{Type: protocol.TypeFind, ID: h.ask, Text: q, Kind: h.only})
}

// historyFound takes the server's answer to the last ask.
func (m *Model) historyFound(msg protocol.Message) {
	if m.palette == nil || msg.ID != m.palette.history.ask {
		return
	}
	h := &m.palette.history
	h.found, h.reading = msg.Found, msg.Reading
	if !h.moved {
		m.palette.sel = m.paletteBest(m.paletteResults())
	}
}

// paletteFilter puts filter only on, or takes it off.
func (m *Model) paletteFilter(only string) {
	h := &m.palette.history
	if h.only == only {
		only = ""
	}
	h.only, h.found, h.moved = only, nil, false
	m.askHistory()
	m.palette.sel = m.paletteBest(m.paletteResults())
}

// paletteFound are the rows for what the server found, in its order.
func (m *Model) paletteFound() []palItem {
	var out []palItem
	for i, f := range m.palette.history.found {
		t := protocol.TabInfo{Name: f.Name, Key: f.Key, Title: f.Title, RoleLabel: f.RoleLabel}
		label, project := tabLabel(t), "Top level"
		for _, p := range m.projects {
			if p.ID == f.ProjectID && f.ProjectID != "" {
				project = projectShort(p)
			}
		}
		state := "closed"
		if f.Tab != "" {
			state = "open"
		}
		if f.At > 0 {
			state += " · " + m.noteWhen(f.At)
		}
		it := palItem{kind: palFound, project: f.ProjectID, tabID: f.Tab, closed: f.Closed, session: f.Session,
			label: label + " · " + project, right: state, score: historyScore - i}
		if f.Line != "" {
			it.said = "you: "
			if f.Claude {
				it.said = "Claude: "
			}
			it.said += cleanWhole(f.Line)
		}
		out = append(out, it)
	}
	return out
}

// saidRow draws a found row's second line, what was said with the words
// looked for in style match.
func saidRow(said string, words []string, room int, dim, match lipgloss.Style) string {
	said = ansi.Truncate(said, room, "…")
	low := strings.ToLower(said)
	if len(low) != len(said) {
		return dim.Render(said) // a letter whose lower case is another length
	}
	var b strings.Builder
	for at := 0; at < len(said); {
		// The word that comes first from here, the longest of those.
		next, end := len(said), len(said)
		for _, w := range words {
			if i := strings.Index(low[at:], w); w != "" && i >= 0 && (at+i < next || at+i == next && at+i+len(w) > end) {
				next, end = at+i, at+i+len(w)
			}
		}
		if next > at {
			b.WriteString(dim.Render(said[at:next]))
		}
		if next < len(said) {
			b.WriteString(match.Render(said[next:end]))
		}
		at = end
	}
	return b.String()
}
