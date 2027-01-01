package pane

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// An answer given in the strip is on its way for UndoWindow. Its tab stays in
// the row meanwhile, counting down, and the strip goes on to the next decision.

// stripAct is a saved answer's action as the strip sends it: saved, held on its
// own for UndoWindow, then sent.
func (m Model) stripAct(a Action) Action {
	if !m.cfg.Strip {
		return a // the docked pane saves, and its s sends
	}
	switch a.Do {
	case "condition":
		a.Condition, a.Text = a.Text, ""
	case "text":
		a.Option = 0
	case "choose":
	default:
		return a
	}
	a.Do = "strip-answer"
	return a
}

// holdOf is the running hold the decision key is in, nil for none.
func (m Model) holdOf(key string) *Hold {
	for i, h := range m.snap.StripHolds {
		if slices.Contains(h.Keys, key) {
			return &m.snap.StripHolds[i]
		}
	}
	return nil
}

// undoable is the hold u takes back: that of the decision the user is on, else the
// newest. nil when there is none, or the newest answer is one serve hasn't said
// it holds yet (unheld).
func (m Model) undoable() *Hold {
	key := m.stripSel
	if key == listSel {
		key = m.all.open
		if key == "" {
			key = m.listRing()
		}
	}
	if h := m.holdOf(key); h != nil {
		return h
	}
	if m.unheld() == "" && len(m.snap.StripHolds) > 0 {
		return &m.snap.StripHolds[0]
	}
	return nil
}

// unheld is the answer on its way that serve hasn't said it holds yet: the one the user
// is on, else the last given. "" for none.
func (m Model) unheld() string {
	key, last := "", ""
	for _, d := range m.snap.Decisions {
		if !d.Holding || m.holdOf(tabKey(d)) != nil {
			continue
		}
		if tabKey(d) == m.stripSel {
			return m.stripSel
		}
		if a := d.Answer; key == "" || a != nil && a.AnsweredAt > last {
			key = tabKey(d)
			if a != nil {
				last = a.AnsweredAt
			}
		}
	}
	return key
}

// justSent is how long after the answer u was for has gone u is still taken as
// meant for it, and not for another. Any other key ends it.
const justSent = time.Second

// undoKey is u. One pressed before serve holds the answer waits for it (undoOwed).
func (m Model) undoKey() (Model, tea.Cmd) {
	if timeNow().Sub(m.goneAt) < justSent {
		m.status = "Too late: " + m.gone + "."
		return m, nil
	}
	if h := m.undoable(); h != nil {
		return m.undo(*h)
	}
	m.undoOwed = m.unheld()
	return m, nil
}

// undoOwing takes back the answer u was pressed for before serve held it, now
// that it does.
func (m Model) undoOwing() (Model, tea.Cmd) {
	if m.undoOwed == "" {
		return m, nil
	}
	for _, d := range m.snap.Decisions {
		if tabKey(d) != m.undoOwed || !d.Holding {
			continue
		}
		h := m.holdOf(m.undoOwed)
		if h == nil {
			return m, nil
		}
		m.undoOwed = ""
		return m.undo(*h)
	}
	m.undoOwed = ""
	return m, nil
}

// sawGo notes that the answer u was for, in before, has just gone, unless u is
// what ended it.
func (m Model) sawGo(before Model) Model {
	h := before.undoable()
	if h == nil || h.ID == m.undid || before.snap.Session != m.snap.Session ||
		slices.ContainsFunc(m.snap.StripHolds, func(x Hold) bool { return x.ID == h.ID }) {
		return m
	}
	m.gone, m.goneAt = strings.Join(h.Decisions, ", ")+" has gone", timeNow()
	if h.Kind == "withdraw" {
		m.gone = strings.Join(h.Decisions, ", ") + " is marked not needed"
	}
	return m
}

// undoHint is u for InOut's bottom bar. Away from the decision it takes back,
// it names it.
func (m Model) undoHint() []Hint {
	h := m.undoable()
	switch {
	case h == nil:
		return nil
	case slices.Contains(h.Keys, m.stripSel) || len(h.Decisions) != 1:
		return []Hint{letter("u", "undo")}
	}
	return []Hint{letter("u", "undo "+h.Decisions[0])}
}

// undo takes hold h back and goes to its decision. Serve puts it back to waiting,
// with the words the user typed as its draft.
func (m Model) undo(h Hold) (Model, tea.Cmd) {
	m.undid, m.own, m.unseen = h.ID, ownDone{}, unseen{} // The user is going to one they know
	m.pending = maps.Clone(m.pending)
	for _, key := range h.Keys {
		delete(m.pending, key) // serve's word on it is all that counts now
	}
	if !m.onStripList() && len(h.Keys) > 0 {
		m = m.goToTab(h.Keys[0])
	}
	return m, m.act(Action{Do: "strip-undo", ID: h.ID, Tab: m.snap.Tab.ID, Session: cmp.Or(h.Session, m.snap.Session)})
}

func (m Model) goToTab(key string) Model {
	if at := slices.Index(m.stripKeys(), key); at >= 0 {
		return m.selectTab(at)
	}
	return m
}

// movedOn is the strip on the next decision to answer when the one it was on
// before has just gone on its way. With none left it stays.
func (m Model) movedOn(before Model) Model {
	holding := func(m Model) (is, ok bool) {
		for _, d := range m.snap.Decisions {
			if tabKey(d) == before.stripSel {
				return d.Holding, true
			}
		}
		return false, false
	}
	was, had := holding(before)
	is, _ := holding(m)
	if !had || was || !is || m.stripSel != before.stripSel {
		return m
	}
	return m.toAnswer(slices.Index(m.stripKeys(), m.stripSel) + 1)
}

// toAnswer selects the first tab from from on, going round, that waits for the user;
// else one with an answer that isn't on its way; else it stays.
func (m Model) toAnswer(from int) Model {
	tabs := stripTabs(m.snap.Decisions)
	for _, ok := range []func(Decision) bool{waitsForUser, func(Decision) bool { return true }} {
		for i := range tabs {
			at := (from + i) % len(tabs)
			if !tabs[at].Holding && ok(tabs[at]) {
				return m.selectTab(at)
			}
		}
	}
	return m
}

// heldOut is a decision whose answer is on its way: to read, and to take back.
func (m Model) heldOut() listOut {
	for _, d := range m.snap.Decisions {
		if tabKey(d) == m.stripSel {
			return listOut{Lines: m.readLines(d)}
		}
	}
	return listOut{}
}

// scrollHeld moves a held answer too long for its rows.
func (m Model) scrollHeld(by int) Model {
	p := paneOf(m.heldOut().Lines, max(1, m.bodyRows()))
	from, _ := p.span(m.heldTop)
	m.heldTop = min(max(0, from+by), p.last())
	return m
}

// secondsLeft is a hold's time left in whole seconds, "4s".
func secondsLeft(left time.Duration) string {
	return fmt.Sprintf("%ds", max(0, int((left+time.Second-1)/time.Second)))
}

// UndoLeft is a hold's time left: the bar, or seconds with motion off.
func UndoLeft(left time.Duration, still bool) string {
	if still {
		return secondsLeft(left)
	}
	return UndoBar(left)
}

// motionRead is whether InOut's motion setting is off.
type motionRead struct{ still bool }

// readMotion reads it as a countdown starts, away from the update loop.
func readMotion(cfg Config) tea.Cmd {
	return func() tea.Msg { return motionRead{cfg.still(systemReduceMotion)} }
}

// still is whether InOut's motion setting is off, or auto with the system's
// Reduce motion on.
func (c Config) still(reduced func() bool) bool {
	var s struct{ Motion string }
	b, err := os.ReadFile(c.Settings)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return false
	}
	switch s.Motion {
	case "on":
		return false
	case "off":
		return true
	}
	return reduced()
}

// MotionOff is whether motion is off by InOut's settings file.
func MotionOff(settings string) bool { return Config{Settings: settings}.still(systemReduceMotion) }

// systemReduceMotion is macOS's Reduce motion, read as InOut reads it. Where it
// can't be read it counts as off.
func systemReduceMotion() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "defaults", "read", "com.apple.universalaccess", "reduceMotion").Output()
	return err == nil && strings.TrimSpace(string(out)) == "1"
}
