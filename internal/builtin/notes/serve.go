package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// apiLevel is the plugin API level the built-in speaks.
const apiLevel = 1

// subscriptions are the events the built-in asks for in initialize.
var subscriptions = []string{"tab/opened", "tab/changed", "tab/closed", "claude/sessionStart", "claude/stop"}

// clock is the time lines and blocks are stamped with. Swapped by tests.
var clock = time.Now

// refreshAfter is how long a tab changing waits before the picker and the
// badges are read again, so a burst of changes reads the notes once.
const refreshAfter = 100 * time.Millisecond

// maxRows is the most rows a list holds.
const maxRows = 500

// notesSpace is the ✎ Notes space tab's id.
const notesSpace = "notes.notes"

// pickerList is the notes picker's id.
const pickerList = "notes.picker"

// openRefusal is the strip's line when the picker won't swap or delete a
// note because it's open in nvim, which could have unsaved changes.
const openRefusal = "Close the Notes tab first (prefix x)"

// options are the built-in's settings, from plugins.notes in settings.json.
// Claude is the claude program the small Claude runs (tests point it at a
// fake one); it has no row on the settings page.
type options struct {
	Record   bool
	Model    string
	AskHours int
	Claude   string
}

func defaultOptions() options {
	return options{Record: true, Model: "haiku", AskHours: 4, Claude: "claude"}
}

// plugin is the built-in's main process, `inout builtin notes`.
type plugin struct {
	c   *client
	log *log.Logger

	mu      sync.Mutex
	opts    options
	optsSet bool

	// Held while the picker and badges are read and sent, and guarding
	// the fields after it.
	refreshMu sync.Mutex
	rows      []row           // the picker's rows as last sent
	picks     map[string]pick // each row's note, by row id
	badged    map[string]bool // tabs showing ✎

	// Guarding the fields after it.
	waitMu  sync.Mutex
	soon    *time.Timer     // a refresh waiting, or nil
	lines   map[string]bool // text fields open for a line, by id
	deletes map[string]pick // delete questions open, by popup id

	// Claude's record: runs end when ctx does, at shutdown.
	ctx   context.Context
	stop  context.CancelFunc
	sched *record.Scheduler

	// Guarding the fields after it.
	recMu      sync.Mutex
	sessions   map[string]session // each tab's Claude's transcript, as its last hook said
	flagged    map[string]string  // the line last flagged for each tab
	refreshing map[string]bool    // tabs showing refreshing in the strip
	running    int                // runs going now
	ending     bool               // InOut is stopping: no run starts
	ended      chan struct{}      // closed when the last run going ends
}

// Main is `inout builtin notes`: it speaks the plugin API over stdin and
// stdout, and logs to stderr, which is its log in InOut.
func Main(stdin io.Reader, stdout, stderr io.Writer) int {
	p := &plugin{log: log.New(stderr, "", 0)}
	ctx, stop := context.WithCancel(context.Background())
	p.stop = stop
	p.startRecords(ctx)
	// A run going when InOut stops is killed, and waited for, so its
	// claude doesn't outlive the built-in.
	defer p.endRecords()
	p.c = newClient(stdout, p.handle, p.answer)
	if err := p.c.read(stdin); err != nil {
		p.log.Printf("reading from InOut: %v", err)
		return 1
	}
	return 0
}

// answer answers a request of InOut's. It runs on the reading loop, so it
// never calls InOut.
func (p *plugin) answer(method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var in struct {
			Settings json.RawMessage `json:"settings"`
		}
		json.Unmarshal(params, &in)
		p.setOptions(in.Settings)
		return map[string]any{"api": apiLevel, "subscribe": subscriptions}, nil
	case "shutdown":
		p.stop() // a run going now is killed, not waited for
		return nil, nil
	}
	return nil, errNoMethod(method)
}

// handle takes one notification from InOut, one at a time in the order
// they came.
func (p *plugin) handle(method string, params json.RawMessage) {
	switch method {
	case initialized:
		if tabs, ok := p.tabs(); ok {
			p.putLabelsBack(tabs)
		}
		p.refresh()
	case "tab/opened", "tab/changed":
		p.refreshSoon()
	case "tab/closed":
		var in struct {
			ID string `json:"id"`
		}
		json.Unmarshal(params, &in)
		p.forgetTab(in.ID)
		p.refreshSoon()
	case "claude/sessionStart", "claude/stop":
		var in struct {
			Tab        string `json:"tab"`
			Cwd        string `json:"cwd"`
			Transcript string `json:"transcriptPath"`
			Float      string `json:"float"`
		}
		json.Unmarshal(params, &in)
		p.heard(in.Tab, in.Transcript, in.Cwd, in.Float, method == "claude/stop")
	case "input/answered":
		var in struct {
			Input     string `json:"input"`
			Text      string `json:"text"`
			Cancelled bool   `json:"cancelled"`
			Tab       string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		p.answered(in.Input, in.Tab, in.Text, in.Cancelled)
	case "list/chosen":
		var in struct {
			List string `json:"list"`
			Row  string `json:"row"`
			Key  string `json:"key"`
			Tab  string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		if in.List == pickerList {
			p.picked(in.Row, in.Key, in.Tab)
		}
	case "popup/answered":
		var in struct {
			Popup  string `json:"popup"`
			Choice string `json:"choice"`
			Tab    string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		p.popupAnswered(in.Popup, in.Choice, in.Tab)
	case "settings/changed":
		var in struct {
			Settings json.RawMessage `json:"settings"`
		}
		json.Unmarshal(params, &in)
		p.setOptions(in.Settings)
	case "command/run":
		var in struct {
			Command string `json:"command"`
			Tab     string `json:"tab"`
			Text    string `json:"text"`
			Source  string `json:"source"`
		}
		json.Unmarshal(params, &in)
		p.command(in.Command, in.Tab, in.Text, in.Source)
	}
}

// command runs one of the manifest's commands. notes.open, notes.record,
// notes.picker and notes.asks never come here: the window opens their
// space tab or list itself. A selection key's command comes with the
// selection as text and where it came from as source.
func (p *plugin) command(id, tab, text, source string) {
	switch id {
	case "notes.line":
		p.askLine(tab)
	case "notes.selection":
		p.addSelection(tab, text, source)
	case "notes.refresh":
		p.refreshRecord(tab)
	default:
		// notes.ask and notes.keep come with the parts they belong to.
	}
}

// setOptions reads the settings InOut gave: a setting left out is its
// default, and so is one of the wrong type, without losing the rest.
func (p *plugin) setOptions(raw json.RawMessage) {
	o := defaultOptions()
	var in map[string]json.RawMessage
	json.Unmarshal(raw, &in)
	setIf(in["record"], &o.Record)
	setIf(in["model"], &o.Model)
	setIf(in["askHours"], &o.AskHours)
	setIf(in["claude"], &o.Claude)
	p.mu.Lock()
	p.opts, p.optsSet = o, true
	p.mu.Unlock()
}

// setIf decodes raw into v, leaving v as it was if raw is missing or
// doesn't fit.
func setIf[T any](raw json.RawMessage, v *T) {
	var x T
	if len(raw) > 0 && json.Unmarshal(raw, &x) == nil {
		*v = x
	}
}

// options are the settings now, their defaults before initialize.
func (p *plugin) options() options {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.optsSet {
		return defaultOptions()
	}
	return p.opts
}

// tab is a tab record as InOut gives it, the parts the built-in reads.
// Project is the tab's git root, where its notes are.
type tab struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Cwd     string   `json:"cwd"`
	Project string   `json:"project"`
	Session string   `json:"session"`
	Note    string   `json:"note"`
	Look    string   `json:"look"`
	Spaces  []string `json:"spaces"`
}

// notesOpen says whether the tab's ✎ Notes tab is open.
func (t tab) notesOpen() bool { return slices.Contains(t.Spaces, notesSpace) }

// notesDir is the notes folder of a project (a git root), as InOut makes
// it for a tab's notes.
func notesDir(project string) string { return filepath.Join(project, ".nvim", "fterm", "notes") }

// row is one row of a list, as list/set takes it.
type row struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Detail  string `json:"detail"`
	When    int64  `json:"when"`
	Style   string `json:"style"`
	Project string `json:"project"`
}

// pick is the note a picker row or a question is about.
type pick struct {
	project, id, title string
}

// tabs is every tab in the bar, or nil and the reason logged.
func (p *plugin) tabs() ([]tab, bool) {
	var tabs []tab
	if err := p.c.call("tabs/list", nil, &tabs); err != nil {
		p.log.Printf("reading the tabs: %v", err)
		return nil, false
	}
	return tabs, true
}

// tab is one tab's record.
func (p *plugin) tab(id string) (tab, bool) {
	var t tab
	if err := p.c.call("tab/get", map[string]string{"tab": id}, &t); err != nil {
		p.log.Printf("reading tab %s: %v", id, err)
		return tab{}, false
	}
	return t, true
}

// notesPath is the tab's notes file, made if it isn't there.
func (p *plugin) notesPath(id string) (string, bool) {
	var out struct {
		Path string `json:"path"`
	}
	if err := p.c.call("tab/notes", map[string]string{"tab": id}, &out); err != nil || out.Path == "" {
		p.log.Printf("finding tab %s's notes: %v", id, err)
		return "", false
	}
	return out.Path, true
}

// say puts a line in the strip of the windows on the tab, as InOut's own
// "Pinned 1 line" is, until their next key.
func (p *plugin) say(id, text string) {
	if err := p.c.call("strip/say", map[string]string{"tab": id, "text": text}, nil); err != nil {
		p.log.Printf("saying %q on tab %s: %v", text, id, err)
	}
}

// decorate sets one of a tab's slots.
func (p *plugin) decorate(id, slot, text, style string) bool {
	err := p.c.call("tab/decorate", map[string]string{"tab": id, "slot": slot, "text": text, "style": style}, nil)
	if err != nil {
		p.log.Printf("showing %s on tab %s: %v", slot, id, err)
	}
	return err == nil
}

// askLine asks for a line to add to the tab's notes, in InOut's text field.
func (p *plugin) askLine(id string) {
	t, ok := p.tab(id)
	if !ok {
		return
	}
	var out struct {
		Input string `json:"input"`
	}
	if err := p.c.call("input/show", map[string]string{"tab": id, "title": "Note for " + t.Name, "text": ""}, &out); err != nil {
		p.log.Printf("asking for a line for tab %s: %v", id, err)
		return
	}
	p.waitMu.Lock()
	if p.lines == nil {
		p.lines = map[string]bool{}
	}
	p.lines[out.Input] = true
	p.waitMu.Unlock()
}

// answered takes a text field's answer: a line for the tab's notes.
func (p *plugin) answered(input, id, text string, cancelled bool) {
	p.waitMu.Lock()
	line := p.lines[input]
	delete(p.lines, input)
	p.waitMu.Unlock()
	if !line || cancelled || strings.TrimSpace(text) == "" {
		return
	}
	path, ok := p.notesPath(id)
	if !ok {
		return
	}
	if err := notesfile.AddLine(path, text, clock()); err != nil {
		p.log.Printf("adding a line to %s: %v", path, err)
		return
	}
	p.refresh()
}

// addSelection adds what was selected in copy mode to the tab's notes, as
// a block under where it came from, and says so in the strip.
func (p *plugin) addSelection(id, text, source string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	t, ok := p.tab(id)
	if !ok {
		return
	}
	path, ok := p.notesPath(id)
	if !ok {
		return
	}
	if err := notesfile.AddBlock(path, source, text, clock()); err != nil {
		p.log.Printf("adding the selection to %s: %v", path, err)
		return
	}
	p.say(id, "Added to notes for "+t.Name)
	p.refresh()
}

// picked takes a key on one of the picker's rows: Enter attaches the note
// to the tab the person is on, d asks to delete it. Neither touches a note
// open in a Notes tab, as nvim could have unsaved changes.
func (p *plugin) picked(rowID, key, on string) {
	p.refreshMu.Lock()
	note, ok := p.picks[rowID]
	p.refreshMu.Unlock()
	if !ok {
		return
	}
	switch key {
	case "enter":
		t, ok := p.tab(on)
		if !ok {
			return
		}
		if t.Project != note.project {
			return // a row left from before the tab's folder changed
		}
		if t.notesOpen() {
			p.say(on, openRefusal)
			return
		}
		if err := p.c.call("tab/update", map[string]string{"tab": on, "note": note.id}, nil); err != nil {
			p.log.Printf("attaching note %s to tab %s: %v", note.id, on, err)
			return
		}
		p.refresh()
	case "d":
		if open, ok := p.noteOpen(note); !ok || open {
			if open {
				p.say(on, openRefusal)
			}
			return
		}
		var out struct {
			Popup string `json:"popup"`
		}
		err := p.c.call("popup/show", map[string]any{"tab": on, "title": fmt.Sprintf("Delete the notes %s?", note.title), "body": "",
			"choices": []map[string]string{{"key": "y", "label": "Delete them"}, {"key": "n", "label": "Keep them"}}}, &out)
		if err != nil {
			p.log.Printf("asking to delete note %s: %v", note.id, err)
			return
		}
		p.waitMu.Lock()
		if p.deletes == nil {
			p.deletes = map[string]pick{}
		}
		p.deletes[out.Popup] = note
		p.waitMu.Unlock()
	}
}

// noteOpen says whether a tab with the note has its Notes tab open. ok is
// false when the tabs can't be read.
func (p *plugin) noteOpen(note pick) (open, ok bool) {
	tabs, ok := p.tabs()
	if !ok {
		return false, false
	}
	for _, t := range tabs {
		if t.notesOpen() && t.Project == note.project && t.Note == note.id {
			return true, true
		}
	}
	return false, true
}

// popupAnswered takes the answer to a delete question: y deletes the note
// and Claude's record of it, after checking again that it isn't open, and
// leaves the tabs that had it with none.
func (p *plugin) popupAnswered(popup, choice, on string) {
	p.waitMu.Lock()
	note, ok := p.deletes[popup]
	delete(p.deletes, popup)
	p.waitMu.Unlock()
	if !ok || choice != "y" {
		return
	}
	if open, ok := p.noteOpen(note); !ok || open {
		if open {
			p.say(on, openRefusal)
		}
		return
	}
	tabs, _ := p.tabs()
	for _, t := range tabs {
		if t.Project == note.project && t.Note == note.id {
			if err := p.c.call("tab/update", map[string]string{"tab": t.ID, "note": ""}, nil); err != nil {
				p.log.Printf("taking note %s off tab %s: %v", note.id, t.ID, err)
			}
		}
	}
	if err := notesfile.Delete(notesDir(note.project), note.id); err != nil {
		p.log.Printf("deleting note %s: %v", note.id, err)
	}
	p.refresh()
}

// refreshSoon reads the picker and badges again shortly, once for a burst
// of tab changes.
func (p *plugin) refreshSoon() {
	p.waitMu.Lock()
	defer p.waitMu.Unlock()
	if p.soon != nil {
		return
	}
	p.soon = time.AfterFunc(refreshAfter, func() {
		p.waitMu.Lock()
		p.soon = nil
		p.waitMu.Unlock()
		p.refresh()
	})
}

// refresh reads every project's notes and sends the picker's rows and the
// ✎ badges again, each only when it changed.
func (p *plugin) refresh() {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	tabs, ok := p.tabs()
	if !ok {
		return
	}

	// The tab that has each note, and the projects in the bar, in order.
	type held struct{ project, id string }
	holder := map[held]string{}
	var projects []string
	for _, t := range tabs {
		if t.Project == "" {
			continue
		}
		if !slices.Contains(projects, t.Project) {
			projects = append(projects, t.Project)
		}
		if t.Note != "" {
			holder[held{t.Project, t.Note}] = t.Name
		}
	}

	type found struct {
		project string
		note    notesfile.Note
	}
	var all []found
	for _, project := range projects {
		notes, err := notesfile.List(notesDir(project))
		if err != nil {
			p.log.Printf("reading the notes in %s: %v", project, err)
		}
		for _, n := range notes {
			all = append(all, found{project, n})
		}
	}
	// Newest first across projects, so a long list loses the oldest.
	slices.SortStableFunc(all, func(a, b found) int { return b.note.Changed.Compare(a.note.Changed) })
	if len(all) > maxRows {
		all = all[:maxRows]
	}
	rows := make([]row, 0, len(all))
	picks := map[string]pick{}
	for _, f := range all {
		id := filepath.Join(notesDir(f.project), f.note.ID+".md")
		var detail []string
		if f.note.ClaudeTitle != "" {
			detail = append(detail, f.note.ClaudeTitle)
		}
		if name, ok := holder[held{f.project, f.note.ID}]; ok {
			detail = append(detail, "● "+name)
		}
		rows = append(rows, row{ID: id, Text: f.note.Title, Detail: strings.Join(detail, " · "),
			When: f.note.Changed.Unix(), Project: f.project})
		picks[id] = pick{f.project, f.note.ID, f.note.Title}
	}
	p.picks = picks
	if p.rows == nil || !slices.Equal(rows, p.rows) {
		if err := p.c.call("list/set", map[string]any{"list": pickerList, "rows": rows}, nil); err != nil {
			p.log.Printf("setting the picker's rows: %v", err)
		} else {
			p.rows = rows
		}
	}

	if p.badged == nil {
		p.badged = map[string]bool{}
	}
	want := map[string]bool{}
	for _, t := range tabs {
		if t.Project != "" && t.Note != "" && notesfile.HasContent(filepath.Join(notesDir(t.Project), t.Note+".md")) {
			want[t.ID] = true
		}
	}
	for id := range want {
		if !p.badged[id] && p.decorate(id, "tab.badge", "✎", "muted") {
			p.badged[id] = true
		}
	}
	for id := range p.badged {
		if want[id] {
			continue
		}
		if !slices.ContainsFunc(tabs, func(t tab) bool { return t.ID == id }) || p.decorate(id, "tab.badge", "", "") {
			delete(p.badged, id) // a closed tab's badge goes with it
		}
	}
}
