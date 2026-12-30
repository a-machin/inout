// Package settingslog is the list of changes made to settings, and undoing
// them. The settings page, the server and the agents it changes settings for
// all add to the one list, so each can undo what another did.
package settingslog

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/keyname"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/setupfile"
)

// kept is how many changes the list keeps.
const kept = 200

// stepsWithin is how soon after another the person's change to the same setting
// is a step of the same change, as when an arrow is pressed a few times.
const stepsWithin = 5 * time.Second

// Change is one change to one setting. A whole table, such as keys, is one.
type Change struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`      // the name of the agent's tab, "" for the person
	Tab     string    `json:"tab,omitempty"`     // the agent's tab, "" for the person
	Project string    `json:"project,omitempty"` // whose settings, "" for the main ones
	settings.Move
	// With is what went with it, in the same step: the model that was chosen
	// for the agent that changed.
	With   []settings.Move `json:"with,omitempty"`
	Hidden bool            `json:"hidden,omitempty"` // a value could be a password or key, so it has no values
	Undoes string          `json:"undoes,omitempty"` // the change this one undid

	Recorded bool `json:"recorded,omitempty"` // it isn't in a settings file (see Record)

	// Declared is what the plugins here declare: a value of a plugin's is only
	// kept when it says that may be shown.
	Declared settings.PluginSettings `json:"-"`

	// Backable is a change that says it can be undone. Make refuses it when undo
	// couldn't bring back every value it takes, and nothing is changed.
	Backable bool `json:"-"`

	Undone bool `json:"-"` // it has been undone, and that hasn't been undone
}

var (
	// ErrUndone is Undo's error for a change that has been undone already.
	ErrUndone = errors.New("it has been undone already")
	// ErrHidden is Undo's error for a change whose values weren't kept.
	ErrHidden = errors.New("a value in it could be a password or key, so it wasn't kept to put back")
	// ErrRecorded is Undo's error for a change that isn't in a settings file.
	ErrRecorded = errors.New("it isn't in the settings, so it can't be put back from here")
	// ErrStepped is UndoSeen's error for a change that a later step was joined to.
	ErrStepped = errors.New("it has just been changed again, so look at it before undoing it")
	// ErrNotNoted is wrapped by the error for a change that was made and
	// couldn't be added to the list, so it can't be undone.
	ErrNotNoted = errors.New("saved, but it can't be undone")
)

// Since is Undo's error when the setting Name has been changed again. Change
// is the change that did it, nil when it was made in the file itself.
type Since struct {
	Name   string
	Change *Change
}

func (s *Since) Error() string {
	switch {
	case s.Change == nil:
		return s.Name + " has been changed since, in its file"
	case s.Change.By == "":
		return s.Name + " has been changed since, by you"
	}
	return fmt.Sprintf("%s has been changed since, by %s", s.Name, s.Change.By)
}

// moves is all that c changed.
func (c Change) moves() []settings.Move { return append([]settings.Move{c.Move}, c.With...) }

// setMoves makes ms all that c changed.
func (c *Change) setMoves(ms []settings.Move) { c.Move, c.With = ms[0], slices.Clone(ms[1:]) }

// Make gives c's setting its To in the settings file (or takes it out, when To
// is nil), with whatever is in With, and adds the change to the list in log,
// From being what the file had just before. The caller has checked the value.
// When the file has it already nothing is written or noted, and the Change
// has no ID. A project's agent takes the model chosen for the one before it
// out, unless With has a model.
func Make(file, log string, c Change) (Change, error) {
	ms := c.moves()
	for i := range ms {
		if err := named(&ms[i]); err != nil {
			return c, err
		}
	}
	agent := c.Project != "" && ms[0].Name == "agent"
	given := slices.ContainsFunc(ms, isModel)
	if agent && !given {
		ms = append(ms, settings.Move{Name: "model"})
	}
	err := locked(log, func() error {
		now, err := settings.RawValue(file, ms[0].Name)
		if err != nil {
			return err
		}
		if agent && !given && settings.SameValue(now, ms[0].To) {
			return nil // the model is still that agent's
		}
		var made []settings.Move
		if c.Backable {
			made, err = settings.PutBackable(file, ms, func(m settings.Move, had []json.RawMessage) bool { return Returns(m, had, c.Declared) })
		} else {
			made, err = settings.Put(file, ms)
		}
		if err != nil || len(made) == 0 {
			return err
		}
		if agent && !slices.ContainsFunc(made, isModel) {
			// Noted as it was, so the agent isn't put back under a model
			// chosen since.
			m := ms[slices.IndexFunc(ms, isModel)]
			made = append(made, settings.Move{Name: m.Name, From: m.To, To: m.To})
		}
		c.setMoves(made)
		c, err = noted(log, c)
		if err != nil && c.Backable {
			// It isn't in the list, so there's no undo: it goes back now.
			if settings.Swap(file, backwards(made)) == nil {
				return fmt.Errorf("undo couldn't bring it back, so nothing was changed: %v", err)
			}
		}
		return err
	})
	return c, err
}

// backwards is moves from what each is to back to what it was from.
func backwards(moves []settings.Move) []settings.Move {
	back := slices.Clone(moves)
	for i, m := range back {
		back[i].From, back[i].To = m.To, m.From
	}
	return back
}

// Keeps reports whether the list keeps m's values, so that m can be undone:
// none could be a password or key. declared is as in Change.
func Keeps(m settings.Move, declared settings.PluginSettings) bool {
	if m.Name == "plugins" || strings.HasPrefix(m.Name, "plugins.") {
		return declared.Shows(m.Name, m.From) && declared.Shows(m.Name, m.To)
	}
	return keeps(m.Name, m.From) && keeps(m.Name, m.To)
}

// keeps is Keeps for one value of a setting that isn't a plugin's. A shortcut,
// or a slip in one, and a model's size can't be a password, whatever words are
// in the name it's for. Anything else in those tables may be one. So may a
// name that is itself like a real key.
func keeps(name string, raw json.RawMessage) bool {
	plain := map[string]func(json.RawMessage) bool{"keys": isShortcut, "contextWindows": isSize}[name]
	if plain == nil {
		return !setupfile.LooksSecret(name, raw)
	}
	all, table := everyEntry(raw, func(of string, v json.RawMessage) bool { return !secretName(of) && plain(v) })
	return table && all
}

func isShortcut(v json.RawMessage) bool {
	var text *string
	return json.Unmarshal(v, &text) == nil && text != nil && keyname.Nearly(*text)
}

func isSize(v json.RawMessage) bool {
	var n *int
	return json.Unmarshal(v, &n) == nil && n != nil
}

// secretName reports whether a table's entry is called something like a real
// key, as one pasted there by mistake would be.
func secretName(name string) bool {
	text, err := json.Marshal(name)
	return err != nil || setupfile.LooksSecret("", text)
}

// everyEntry reports whether ok is true of every entry of the table raw, both
// of two with one name included, as the list keeps raw as it's written. table
// is false when it isn't one. No value at all is an empty one.
func everyEntry(raw json.RawMessage, ok func(name string, value json.RawMessage) bool) (all, table bool) {
	if len(raw) == 0 {
		return true, true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return false, false
	}
	all = true
	for dec.More() {
		name, err := dec.Token()
		of, isName := name.(string)
		var v json.RawMessage
		if err != nil || !isName || dec.Decode(&v) != nil {
			return false, false
		}
		all = all && ok(of, v)
	}
	return all, true
}

// Returns reports whether an undo of m would bring back all of had, which is
// every value the file has for its setting (see settings.File's Taken).
func Returns(m settings.Move, had []json.RawMessage, declared settings.PluginSettings) bool {
	return !slices.ContainsFunc(had, func(v json.RawMessage) bool {
		m.From = v
		return !Keeps(m, declared) || !settings.SameValue(v, had[0]) // it brings back one
	})
}

func isModel(m settings.Move) bool { return m.Name == "model" }

// named gives m the name its setting has in the list, and nil for a null To.
func named(m *settings.Move) error {
	if s, ok := settings.Named(m.Name); ok {
		m.Name = s.Name
	}
	for _, s := range settings.List() {
		if s.Kind == settings.Table && s.Name != "plugins" && strings.HasPrefix(m.Name, s.Name+".") {
			return fmt.Errorf("%s is changed as a whole", s.Name)
		}
	}
	if string(bytes.TrimSpace(m.To)) == "null" {
		m.To = nil
	}
	return nil
}

// Record adds c to the list in log, for a change that isn't in a settings
// file, such as a project's name. It is c with its ID and time. Undo can't put
// it back: whoever recorded it does, and records that with Undoes set.
func Record(log string, c Change) (Change, error) {
	c.Recorded = true
	err := locked(log, func() (err error) {
		c, err = noted(log, c)
		return err
	})
	return c, err
}

// noted adds c to the list, less its values when one could be a password or
// key. The list must be locked.
func noted(log string, c Change) (Change, error) {
	id := make([]byte, 8)
	rand.Read(id)
	c.ID, c.At, c.Undone = hex.EncodeToString(id), time.Now(), false
	put := add
	ms := c.moves()
	secret := slices.ContainsFunc(ms, func(m settings.Move) bool { return !Keeps(m, c.Declared) })
	if !secret && !c.Backable { // joined, either would lose the values just before it
		if one, ok := joined(log, c); ok {
			c, put = one, replace
		}
	}
	if secret {
		c.Hidden = true
		for i := range ms {
			ms[i].From, ms[i].To = nil, nil
		}
		c.setMoves(ms)
	}
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	enc.SetEscapeHTML(false) // an undo writes the text as it was
	err := enc.Encode(c)
	if err == nil {
		err = put(log, line.Bytes())
	}
	if err != nil {
		return c, fmt.Errorf("%w: %w", ErrNotNoted, err)
	}
	return c, nil
}

// table reports whether the setting called name holds several separate things,
// so two quick changes to it aren't steps of one: two shortcuts, two standing
// projects, or two of a plugin's settings when all it has is saved at once.
func table(name string) bool {
	if id, ok := strings.CutPrefix(name, "plugins."); ok {
		return !strings.Contains(id, ".")
	}
	set, ok := settings.Named(name)
	return ok && set.Kind == settings.Table
}

// orDefault is raw, a value of the main setting called name, or its default for
// one that isn't in the file. declared has the plugins' own.
func orDefault(name string, raw json.RawMessage, declared settings.PluginSettings) json.RawMessage {
	usual := declared[name].Default
	if set, ok := settings.Named(name); ok {
		usual = set.Default()
	}
	if raw != nil || usual == nil {
		return raw
	}
	raw, _ = settings.Raw(usual)
	return raw
}

// joined is c as one change with the last in the list, when it's the person's
// next step from there: the earlier one's ID, from what that was from to what c
// is to. One that comes back to where it started is a change by itself, so
// there's always something to undo.
func joined(log string, c Change) (Change, bool) {
	data, err := os.ReadFile(log)
	if err != nil {
		return c, false
	}
	var last Change
	data = bytes.TrimRight(data, "\n")
	if json.Unmarshal(data[bytes.LastIndexByte(data, '\n')+1:], &last) != nil || last.ID == "" {
		return c, false
	}
	person := c.By == "" && c.Tab == "" && last.By == "" && last.Tab == ""
	if ago := c.At.Sub(last.At); !person || ago < 0 || ago >= stepsWithin || c.Project != last.Project || c.Recorded != last.Recorded ||
		c.Undoes != "" || last.Undoes != "" || last.Hidden {
		return c, false
	}
	was, is := last.moves(), c.moves()
	if len(was) != len(is) {
		return c, false
	}
	for i := range is {
		if was[i].Name != is[i].Name || table(is[i].Name) || !settings.SameValue(was[i].To, is[i].From) {
			return c, false
		}
		is[i].From = was[i].From
	}
	if settings.SameValue(is[0].From, is[0].To) || c.Project == "" && settings.SameValue(orDefault(is[0].Name, is[0].From, c.Declared), orDefault(is[0].Name, is[0].To, c.Declared)) {
		return c, false
	}
	c.ID = last.ID
	c.setMoves(is)
	return c, true
}

// replace puts line in place of the last in the list.
func replace(log string, line []byte) error {
	data, err := os.ReadFile(log)
	if err != nil {
		return err
	}
	data = bytes.TrimRight(data, "\n")
	return write(log, append(data[:bytes.LastIndexByte(data, '\n')+1], line...))
}

// write makes data the whole list, or leaves it as it was.
func write(log string, data []byte) error {
	tmp := log + ".tmp" // the lock keeps it to one writer
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, log)
}

// add puts line at the end of the list, and drops the oldest over kept.
func add(log string, line []byte) error {
	data, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		line = append([]byte{'\n'}, line...) // one cut short mustn't take this one with it
	}
	if lines := slices.Collect(bytes.Lines(append(data, line...))); len(lines) > kept {
		return write(log, bytes.Join(lines[len(lines)-kept:], nil))
	}
	f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(line)
	return errors.Join(err, f.Close())
}

// Changes is the last n changes in log, newest first, or all there are for 0.
func Changes(log string, n int) ([]Change, error) {
	data, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var out []Change
	for line := range bytes.Lines(data) {
		var c Change
		if json.Unmarshal(line, &c) == nil && c.ID != "" {
			out = append(out, c)
		}
	}
	slices.Reverse(out)
	// Newest first, so whether an undo still counts is known before the
	// change it undid is met.
	undone := map[string]bool{}
	for i := range out {
		out[i].Undone = undone[out[i].ID]
		if out[i].Undoes != "" && !out[i].Undone {
			undone[out[i].Undoes] = true
		}
	}
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// ToUndo is the change an undo takes: the newest that isn't undone, isn't an
// undo itself, has its values and isn't in skip, the ids of those Undo has
// refused. ok is false when there is none.
func ToUndo(newestFirst []Change, skip ...string) (c Change, ok bool) {
	for _, c := range newestFirst {
		if !c.Undone && c.Undoes == "" && !c.Hidden && !slices.Contains(skip, c.ID) {
			return c, true
		}
	}
	return Change{}, false
}

// Undo puts back in the settings file what the change in log with ask's ID
// changed, for the agent called ask's By in its Tab, or for the person when
// both are "". Its Declared is as for Make, so that the undo can be undone. file
// is the one the change was made in. It does nothing when any of it has been changed
// since, and says so with a *Since. The undo is a change in the list as any
// other, and is what it returns.
func Undo(file, log string, ask Change) (undo Change, err error) {
	err = locked(log, func() error {
		undo, err = undone(file, log, Change{ID: ask.ID, By: ask.By, Tab: ask.Tab, Declared: ask.Declared})
		return err
	})
	return undo, err
}

// UndoSeen is the person's Undo of c as they saw it: when a step has been
// joined to it since, which they didn't see, it's ErrStepped. The settings in
// leave stay as they are, and aren't in the undo.
func UndoSeen(file, log string, c Change, leave ...string) (undo Change, err error) {
	err = locked(log, func() error {
		undo, err = undone(file, log, Change{ID: c.ID, At: c.At, Declared: c.Declared}, leave...)
		return err
	})
	return undo, err
}

// undone is Undo with the list locked: of the change with ask's ID, as it was
// at ask's time unless that's zero, for ask's By and Tab, but for the settings in leave.
func undone(file, log string, ask Change, leave ...string) (Change, error) {
	id, seen := ask.ID, ask.At
	changes, err := Changes(log, 0)
	if err != nil {
		return Change{}, err
	}
	at := slices.IndexFunc(changes, func(c Change) bool { return c.ID == id })
	if at < 0 {
		return Change{}, fmt.Errorf("there is no change %s to undo", id)
	}
	c := changes[at]
	switch {
	case c.Undone:
		return Change{}, ErrUndone
	case !seen.IsZero() && !c.At.Equal(seen):
		return Change{}, ErrStepped
	case c.Hidden:
		return Change{}, ErrHidden
	case c.Recorded:
		return Change{}, ErrRecorded
	}
	if c.Project != "" {
		if _, err := os.Stat(filepath.Dir(file)); err != nil {
			return Change{}, errors.New("its project has gone")
		}
	}
	back := slices.DeleteFunc(backwards(c.moves()), func(m settings.Move) bool { return slices.Contains(leave, m.Name) })
	if len(back) == 0 {
		return Change{}, errors.New("none of it can be put back")
	}
	if err := settings.Swap(file, back); err != nil {
		var moved *settings.MovedOn
		if errors.As(err, &moved) {
			return Change{}, &Since{moved.Name, lastOf(changes[:at], c.Project, moved)}
		}
		return Change{}, err
	}
	u := Change{By: ask.By, Tab: ask.Tab, Project: c.Project, Undoes: id, Declared: ask.Declared}
	u.setMoves(back)
	return noted(log, u)
}

// lastOf is the newest of changes that left project's setting as moved says it
// is now, by itself or in a table with others, nil when the file was changed
// after it.
func lastOf(changes []Change, project string, moved *settings.MovedOn) *Change {
	for _, c := range changes {
		if c.Project != project {
			continue
		}
		for _, m := range c.moves() {
			switch {
			case m.Name == moved.Name:
				if !c.Hidden && !settings.SameValue(m.To, moved.Now) {
					return nil
				}
				return &c
			case strings.HasPrefix(m.Name, moved.Name+".") || strings.HasPrefix(moved.Name, m.Name+"."):
				return &c
			}
		}
	}
	return nil
}

// locked runs do with the list in log, and the settings files changed through
// it, to itself: one at a time across every window and the server.
func locked(log string, do func() error) error {
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(log+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := settings.Lock(f); err != nil {
		return err
	}
	return do()
}
