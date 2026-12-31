package app

// This file is the palette's HISTORY: the sessions the server finds by what
// was said in them, open or closed, and its two filters. The window only asks
// and draws what came: the server does the searching, so typing never waits.

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/linkscan"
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
// name in SESSIONS and an action found by another word for it, over an
// action's initials.
const historyScore = 400

// pullScore is for a session with the pull request that was asked for, over one
// that only has its number in its name.
const pullScore = 2000

// paletteHistory is what the palette holds of the server's answers.
type paletteHistory struct {
	only    string // "", openOnly or closedOnly
	asked   string // the query and filter last asked for
	ask     string // that ask's id
	found   []protocol.FoundSession
	reading bool // the server hasn't read every conversation yet
	looking bool // it's reading them for a pull request's link, and answers again
	looked  bool // it has read them all for it, and none has it
	link    bool // the last ask was such a link, so it may be about to
	// answered is the last ask having been: until then found is for the
	// query before. The server answers again when it has read more.
	answered bool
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
	if q == "" {
		m.stopLooking()
	}
	h.answered, h.looking, h.looked, h.link = false, false, false, false
	m.askSeq++
	h.ask = "find-" + strconv.Itoa(m.askSeq)
	if q == "" && h.only != closedOnly {
		h.found, h.reading, h.answered = nil, false, true // nothing to look for
		return
	}
	if asked, ok := linkscan.AsksPull(q); ok {
		h.link = asked.URL != ""
	}
	m.send(protocol.Message{Type: protocol.TypeFind, ID: h.ask, Text: q, Kind: h.only})
}

// stopLooking has the server stop reading conversations for a link that's no
// longer in the palette, or that is about to be read for: a newer ask does that.
func (m *Model) stopLooking() {
	if m.palette == nil || !m.takesFind() {
		return
	}
	if h := m.palette.history; h.link && (h.looking || !h.answered) {
		m.send(protocol.Message{Type: protocol.TypeFind})
	}
}

// historyFound takes the server's answer to the last ask.
func (m *Model) historyFound(msg protocol.Message) {
	if m.palette == nil || msg.ID != m.palette.history.ask {
		return
	}
	h, repick := &m.palette.history, m.repicks(msg)
	h.found, h.reading, h.looking, h.looked, h.answered = msg.Found, msg.Reading, msg.Looking, msg.Looked, true
	if repick {
		m.palette.sel = m.paletteBest(m.paletteResults())
	}
}

// repicks reports whether find's answer msg moves the highlight to the best
// row: the first answer for what's typed does, unless A has moved it. A later
// one only does when it's on no more than "Ask Claude", as A may be about to
// press enter.
func (m *Model) repicks(msg protocol.Message) bool {
	h := &m.palette.history
	if h.moved || msg.ID != h.ask {
		return false
	}
	res := m.paletteResults()
	sel := m.palette.sel
	return !h.answered || sel < 0 || sel >= len(res) || res[sel].kind == palTyped
}

// paletteTyped has the palette follow what's typed in it, now that it has
// changed.
func (m *Model) paletteTyped() {
	m.palette.history.moved = false
	m.askHistory()
	m.palette.sel = m.paletteBest(m.paletteResults())
}

// historyReconnected asks a new server what an open palette asked the last.
func (m *Model) historyReconnected() {
	m.overviewAsks()
	if m.palette == nil {
		return
	}
	m.palette.history.asked, m.palette.history.reading, m.palette.history.looking = "", false, false
	m.readHistory()
	m.askHistory()
}

// paletteFilter puts filter only on, or takes it off.
func (m *Model) paletteFilter(only string) {
	h := &m.palette.history
	if m.palette.split != nil {
		return // only an open tab can be a pane
	}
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
		label, project := m.foundLabel(f)
		state := "closed"
		if f.Tab != "" {
			state = "open"
		}
		if f.At > 0 {
			state += " · " + m.noteWhen(f.At)
		}
		it := palItem{kind: palFound, project: f.ProjectID, tabID: f.Tab, closed: f.Closed, session: f.Session,
			label: label + " · " + project, right: state, score: historyScore - i}
		if f.Pull != "" {
			it.score = pullScore - i
		}
		if !m.palette.history.answered {
			it.stale, it.score = true, -2 // under "Ask Claude", so it's never picked
		}
		if f.Line != "" {
			it.said = "you: "
			if f.Claude {
				it.said = "Claude: "
			}
			it.said += cleanWhole(f.Line)
		}
		if f.Pull != "" {
			it.said = cleanWhole(f.Pull)
		}
		out = append(out, it)
	}
	return out
}

// foundLabel is what f is called, and the project it's in.
func (m *Model) foundLabel(f protocol.FoundSession) (label, project string) {
	label, project = tabLabel(protocol.TabInfo{Name: f.Name, Key: f.Key, Title: f.Title, RoleLabel: f.RoleLabel}), "Top level"
	for _, p := range m.projects {
		if p.ID == f.ProjectID && f.ProjectID != "" {
			project = m.projectShort(p)
		}
	}
	return label, project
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
