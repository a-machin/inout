package pane

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A window's pane is a new program each time InOut starts again, an update
// included. So that the user stays on what they were reading, the pane writes
// down where they are as they move, in a file named after its tab, and the one
// that takes its place is told that tab (INOUT_PANEL_BEFORE).

// place is where the user is in the pane. What's half typed is kept with the
// decision (drafts.go).
type place struct {
	Every     bool     `json:"every,omitempty"`     // every session, not this tab's list
	EveryRing string   `json:"everyRing,omitempty"` // the stop the ring is on there
	List      listView `json:"list"`
	Tab       string   `json:"tab,omitempty"` // whose list List is of
	// Folder and ID are the decision open, Ring where the ring is on it, and Box the
	// box open there, nil for none.
	Folder string    `json:"folder,omitempty"`
	ID     string    `json:"id,omitempty"`
	Ring   string    `json:"ring,omitempty"`
	Box    *placeBox `json:"box,omitempty"`
	// State is the decision's then, to tell whether it has gone since.
	State string `json:"state,omitempty"`
}

// placeBox is an answerBox as it's written down.
type placeBox struct {
	Kind    string  `json:"kind"`
	Option  int     `json:"option,omitempty"`
	Pending *Action `json:"pending,omitempty"`
	Answer  Answer  `json:"answer"`
}

// placesFor is how long a place is kept that no pane has taken over: its window closed.
const placesFor = 30 * 24 * time.Hour

var tabID = regexp.MustCompile(`^[0-9a-f]{1,32}$`)

// placeFile is where the pane in tab keeps its place, "" for a tab with no
// such name.
func placeFile(data, tab string) string {
	if data == "" || !tabID.MatchString(tab) {
		return ""
	}
	return filepath.Join(data, "pane-places", tab+".json")
}

// takePlace is the place the pane in tab before left, nil for none. The one at
// file, this pane's own, comes first: its program may have been started again. The
// old one stays, as InOut can go again before the window hears of this pane. It
// clears away those long left.
func takePlace(data, before, file string, now time.Time) *place {
	if file == "" {
		return nil
	}
	p := readPlace(file)
	if was := placeFile(data, before); p == nil && was != "" {
		p = readPlace(was)
	}
	entries, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > placesFor {
			os.Remove(filepath.Join(filepath.Dir(file), e.Name()))
		}
	}
	if p != nil {
		if b, err := json.Marshal(p); err == nil {
			writePlace(file, b)
		}
	}
	return p
}

func readPlace(file string) *place {
	b, err := os.ReadFile(file)
	var p place
	if err != nil || json.Unmarshal(b, &p) != nil {
		return nil
	}
	return &p
}

// writePlace puts b at file whole, as the pane can be ended at any moment.
func writePlace(file string, b []byte) bool {
	if os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return false
	}
	part := file + ".new"
	return os.WriteFile(part, b, 0o600) == nil && os.Rename(part, file) == nil
}

func (m Model) place() place {
	p := place{Every: m.every, EveryRing: m.everyRing, List: m.list, Tab: m.snap.Tab.ID}
	if m.screen == screenDecision && !m.dv.call {
		p.Folder, p.ID, p.Ring, p.State = m.dv.dec.Folder, m.dv.dec.ID, m.dv.ring, m.dv.dec.State
		if m.dv.went != "" {
			p.State = "open" // so that the next pane says so too
		}
		if b := m.dv.box; b != nil {
			p.Box = &placeBox{b.kind, b.option, b.pending, b.answer}
		}
	}
	return p
}

// keepPlace writes down where the user is once msg has moved them: something
// they did, or a view they asked for. A snapshot moves nothing else worth
// keeping, and as InOut starts again one can come with the lists still empty.
func (m Model) keepPlace(msg tea.Msg) Model {
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, heldOne:
	case Snapshot:
		if msg.View == "" {
			return m
		}
	default:
		return m
	}
	if m.cfg.Place == "" || !m.have || m.arriving { // not there yet, so the place is as it was
		return m
	}
	b, err := json.Marshal(m.place())
	if err != nil || string(b) == m.placed {
		return m
	}
	if writePlace(m.cfg.Place, b) {
		m.placed = string(b)
	}
	return m
}

// startedAgain is m in the place of a pane that went as InOut started again, going
// on at p once serve has said what there is. p is nil when the last one left none.
func (m Model) startedAgain(p *place) Model {
	m.arriving, m.resuming = true, p
	if p != nil {
		m.every = p.Every
	}
	return m
}

// resumed is m, after msg, back where the last pane was as far as it's there.
// Serve may have started a moment ago too, so a snapshot can come before it
// knows the window's tab: until one has it, what's missing may still come.
// What the user does first ends it. What they typed before they saw this pane was
// meant for the last one, so keys count only after a pause.
func (m Model) resumed(msg tea.Msg) Model {
	if !m.arriving {
		return m
	}
	arrived := func() Model {
		m.arriving, m.resuming = false, nil
		return m
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		if m.have && !m.unseen.waits() {
			return arrived()
		}
	case Snapshot:
		if !m.unseen.again {
			m.unseen = unseenTyping("InOut has just started again")
			m.unseen.again = true
		}
		if msg.View != "" { // sent somewhere else
			return arrived()
		}
		if m.resuming != nil {
			m = m.goBackTo(*m.resuming)
		}
		if msg.Tab.ID != "" {
			return arrived()
		}
	}
	return m
}

// goBackTo is m at p, as far as it's there.
func (m Model) goBackTo(p place) Model {
	m.everyRing = p.EveryRing
	if m.snap.Tab.ID == p.Tab {
		m.list = p.List
	}
	if p.ID == "" {
		return m.settle()
	}
	d, ok := m.findNow(p.Folder, p.ID)
	if !ok {
		return m.settle()
	}
	m = m.openDecision(d)
	if has(m.decisionOut().Stops, p.Ring) {
		m.dv.ring = p.Ring
		if n := optOf(p.Ring); n != 0 {
			m = m.highlightOption(n)
		}
	}
	was := d
	was.State = cmp.Or(p.State, d.State)
	if b := p.Box; b != nil && (isWaiting(was) || was.State == "ready") {
		m.dv.box = &answerBox{kind: b.Kind, option: b.Option, pending: b.Pending, answer: b.Answer}
	}
	return m.wentElsewhere(was, m.halfWritten()).settle()
}
