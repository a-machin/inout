package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/store"
)

// maxPin is the most text one pin holds.
const maxPin = 1 << 20

// pinNameLen is how many characters of a pin's first line name its float.
const pinNameLen = 30

// maxPinFirst is how many characters of a pin's first line tab info carries.
const maxPinFirst = 200

// maxPins is the most pins one tab holds.
const maxPins = 100

var errTooManyPins = fmt.Errorf("this tab has %d pins already; delete some with d in the pins list", maxPins)

// validPinID reports whether id is one newID makes: 16 lower-case hex
// digits. Only such an id names a pin's file, so an id from a hand-edited
// tabs.json can't reach outside the pins folder.
func validPinID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// pinFile is where the text of pin id is written for its float to show.
func pinFile(id string) string {
	return filepath.Join(paths.StateDir(), "pins", id+".txt")
}

// AddPin pins text to tab: to the tab a floating terminal belongs to when tab
// is one. Blank text, text over 1 MB and a pin past a tab's 100th are
// refused.
func (ts *Tabs) AddPin(tab, text string) error {
	_, err := ts.addPin(tab, text)
	return err
}

// addPin is AddPin, and gives the pin made.
func (ts *Tabs) addPin(tab, text string) (store.Pin, error) {
	if strings.TrimSpace(text) == "" {
		return store.Pin{}, errors.New("nothing to pin")
	}
	if len(text) > maxPin {
		return store.Pin{}, errors.New("too big to pin (over 1 MB)")
	}
	owner := ts.pinOwner(tab)
	if owner == "" {
		return store.Pin{}, errors.New("no such tab to pin to")
	}
	first, lines := pinSummary(text)
	pin := store.Pin{ID: newID(), Text: text, At: time.Now().UnixMilli(), First: first, Lines: lines}
	found, full := false, false
	ts.update(owner, func(r *store.TabRecord) bool {
		found = true
		if len(r.Pins) >= maxPins {
			full = true
			return false
		}
		// No two at one time, those that may be put back included, as that's what
		// a restored one's place goes by.
		if n := len(r.Pins); n > 0 {
			pin.At = max(pin.At, r.Pins[n-1].At+1)
		}
		for _, u := range ts.unpinned { // update holds ts.mu
			if u.tab == owner {
				pin.At = max(pin.At, u.pin.At+1)
			}
		}
		r.Pins = append(slices.Clone(r.Pins), pin)
		return true
	})
	switch {
	case !found:
		return store.Pin{}, errors.New("no such tab to pin to")
	case full:
		return store.Pin{}, errTooManyPins
	}
	return pin, nil
}

// pinOwner is the tab a pin from tab goes to: tab itself, or the tab it
// floats over. It is "" when there is no such tab, and for a float's own
// shell, which is no tab's and can't show a pin.
func (ts *Tabs) pinOwner(tab string) string {
	t := ts.Get(tab)
	if t == nil || t.Record.FloatShell || t.Record.SpaceTab() {
		return ""
	}
	if t.Record.FloatOf != "" {
		return t.Record.FloatOf
	}
	return tab
}

// RemovePin removes pin id from tab (or from the tab it floats over). A
// float showing the pin stays open until it is closed.
func (ts *Tabs) RemovePin(tab, id string) {
	owner := ts.pinOwner(tab)
	ts.update(owner, func(r *store.TabRecord) bool {
		i := slices.IndexFunc(r.Pins, func(p store.Pin) bool { return p.ID == id })
		if i < 0 {
			return false
		}
		r.Pins = slices.Delete(slices.Clone(r.Pins), i, i+1)
		return true
	})
}

// OpenPin returns owner's float showing its pin id, starting one when there
// is none: the pin's text is written to its file and the view program run on
// it, in a float named with the start of the pin's first line (the window
// adds the 📌). Asks for one owner are taken one at a time, so two asks
// make one float.
func (ts *Tabs) OpenPin(owner, id string) (*Tab, error) {
	unlock := ts.lockFloat(owner)
	defer unlock()
	ts.mu.Lock()
	o := ts.tabs[owner]
	if o == nil || o.tab.Record.InFloat() {
		ts.mu.Unlock()
		return nil, errors.New("no such tab for a floating terminal")
	}
	for _, e := range ts.tabs {
		if e.tab.Record.FloatOf == owner && e.tab.Record.Pin == id {
			tab := e.tab
			ts.mu.Unlock()
			return &tab, nil
		}
	}
	i := slices.IndexFunc(o.tab.Record.Pins, func(p store.Pin) bool { return p.ID == id })
	if i < 0 {
		ts.mu.Unlock()
		return nil, errors.New("that pin has gone")
	}
	pin, cwd := o.tab.Record.Pins[i], o.tab.Record.Cwd
	ts.mu.Unlock()
	view := ts.cfg().View
	if len(view) == 0 {
		return nil, errors.New("no view program is set to show a pin")
	}
	if !validPinID(id) {
		return nil, errors.New("that pin's id isn't one InOut made")
	}
	file := pinFile(id)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(file, []byte(pin.Text), 0o600); err != nil {
		return nil, fmt.Errorf("couldn't write the pin to a file: %w", err)
	}
	name := strings.TrimSpace(truncateRunes(pinFirstLine(pin.Text), pinNameLen))
	rec := store.TabRecord{ID: newID(), Kind: "command", Cwd: usableDir(cwd), Name: name, Renamed: true,
		Argv: append(slices.Clone(view), file), FloatOf: owner, Pin: id}
	tab, err := ts.add(rec, "", false)
	if err != nil {
		os.Remove(file)
		return nil, err
	}
	if ts.Get(owner) == nil {
		ts.Close(tab.Record.ID) // the owner closed while it started
	}
	return tab, nil
}

// pinInfos is what tab info says of pins: each one's first line and line
// count, never the text. A pin saved before those were kept has them worked
// out from its text.
func pinInfos(pins []store.Pin) []protocol.PinInfo {
	var infos []protocol.PinInfo
	for _, p := range pins {
		first, lines := p.First, p.Lines
		if lines == 0 {
			first, lines = pinSummary(p.Text)
		}
		infos = append(infos, protocol.PinInfo{ID: p.ID, First: first, Lines: lines, At: p.At})
	}
	return infos
}

// pinSummary is what tab info says of a pin's text: its first line that
// isn't blank, cut to 200 characters, and how many lines it has, not
// counting blank lines before and after.
func pinSummary(text string) (first string, lines int) {
	return truncateRunes(pinFirstLine(text), maxPinFirst), strings.Count(strings.TrimSpace(text), "\n") + 1
}

// pinFirstLine is the first line of text that isn't blank, with escape codes
// and control characters taken out and the spaces around it trimmed.
func pinFirstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		clean := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				if r == '\t' {
					return ' '
				}
				return -1
			}
			return r
		}, ansi.Strip(line))
		if clean = strings.TrimSpace(clean); clean != "" {
			return clean
		}
	}
	return ""
}

// truncateRunes is s cut to at most n characters.
func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// removePinFile removes the file of the pin rec shows, if it is a pin's
// float whose pin id is one InOut made.
func removePinFile(rec store.TabRecord) {
	if validPinID(rec.Pin) {
		os.Remove(pinFile(rec.Pin))
	}
}
