package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/asks"
	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/spend"
	"github.com/AaronMachin/inout/internal/unseen"
)

// apiLevel is the plugin API level the built-in speaks.
const apiLevel = 1

// subscriptions are the events the built-in asks for in initialize.
var subscriptions = []string{"tab/opened", "tab/changed", "tab/closed", "window/focus", "claude/sessionStart", "claude/userPromptSubmit", "claude/stop"}

// clock is the time lines and blocks are stamped with. Swapped by tests.
var clock = time.Now

// refreshAfter is how long a tab changing waits before the picker and the
// badges are read again, so a burst of changes reads the notes once.
const refreshAfter = 100 * time.Millisecond

// maxRows is the most rows a list holds.
const maxRows = 500

// notesSpace is the space of a ✎ Notes tab from before the notes were the
// project's, which has its tab's note open in nvim. The project's notes are
// a tab of InOut's own, not a space.
const notesSpace = "notes.notes"

// pickerList is the notes picker's id.
const pickerList = "notes.picker"

// attachRefusal and deleteRefusal are the strip's lines when the picker
// won't swap or delete a note because it's open in nvim, which could have
// unsaved changes. Nothing shows that old tab now, so it only closes with
// the session it belongs to.
const (
	attachRefusal = "This session's note is still open in the old editor. It closes with the session."
	deleteRefusal = "That note is still open in the old editor. It closes with its session."
)

// options are the built-in's settings, from plugins.notes in settings.json.
// Claude is the claude program the small Claude runs (tests point it at a
// fake one), and FloattermAsks the floatterm's remembered Asks, read once;
// neither has a row on the settings page.
type options struct {
	Record        bool
	Model         string
	AskHours      int
	Claude        string
	FloattermAsks string
}

func defaultOptions() options {
	home, _ := os.UserHomeDir()
	return options{Record: true, Model: "haiku", AskHours: 4, Claude: "claude",
		FloattermAsks: filepath.Join(home, ".local", "share", "nvim", "floatterm-asks.json")}
}

// plugin is the built-in's main process, `inout builtin notes`.
type plugin struct {
	c   *client
	log *log.Logger

	mu      sync.Mutex
	opts    options
	optsSet bool
	dataDir string // the built-in's data folder, from initialize

	// Held while the picker and badges are read and sent, and guarding
	// the fields after it.
	refreshMu sync.Mutex
	notes     notesfile.Lister  // under refreshMu
	rows      []row             // the picker's rows as last sent
	askRowsAt []row             // the Asks list's rows as last sent
	askNoteAt string            // and the note after its title
	picks     map[string]pick   // each row's note, by row id
	badged    map[string]string // the badge each tab shows (✎, or ● for an unread Ask)

	// Guarding the fields after it.
	waitMu    sync.Mutex
	soon      *time.Timer     // a refresh waiting, or nil
	gone      bool            // InOut has gone: no refresh waits
	lines     map[string]bool // text fields open for a line, by id
	questions map[string]bool // text fields open for an Ask's question, by id
	deletes   map[string]pick // delete questions open, by popup id

	// Claude's record: runs end when ctx does, at shutdown.
	ctx   context.Context
	stop  context.CancelFunc
	sched *record.Scheduler
	spend *spend.Gate // asked before each run

	// Guarding the fields after it.
	recMu      sync.Mutex
	sessions   map[string]session // each tab's Claude's transcript, as its last hook said
	turns      map[string]turn    // each tab's last turn the user began
	flagged    map[string]flagged // the line last flagged for each tab
	refreshing map[string]bool    // tabs showing refreshing in the strip
	running    int                // runs going now
	ending     bool               // InOut is stopping: no run starts
	ended      chan struct{}      // closed when the last run going ends

	// Asks. Guarding the fields after it.
	askMu     sync.Mutex
	asks      *asks.Store       // nil until the built-in has started
	lastFocus string            // the tab a window last went to
	answers   map[string]answer // each open Ask's answer, as its strip shows it
	away      map[string]bool   // the Asks startAsks closed as their tab wasn't there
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
	// A refresh waiting doesn't start once InOut has gone, and one going is
	// waited for.
	defer p.endRefreshes()
	if err := p.c.read(stdin); err != nil {
		p.log.Printf("reading from InOut: %v", err)
		return 1
	}
	return 0
}

// endRefreshes stops a refresh waiting from starting, and waits for one
// going to end.
func (p *plugin) endRefreshes() {
	p.waitMu.Lock()
	p.gone = true
	if p.soon != nil {
		p.soon.Stop()
		p.soon = nil
	}
	p.waitMu.Unlock()
	p.refreshMu.Lock()
	p.refreshMu.Unlock()
}

// answer answers a request of InOut's. It runs on the reading loop, so it
// never calls InOut.
func (p *plugin) answer(method string, params json.RawMessage) (any, error) {
	switch method {
	case "initialize":
		var in struct {
			Settings json.RawMessage `json:"settings"`
			DataDir  string          `json:"dataDir"`
			TokenUse spend.Level     `json:"tokenUse"` // "" from an older InOut
		}
		json.Unmarshal(params, &in)
		p.setOptions(in.Settings)
		p.spend.Log = paths.TokenUseFrom(in.DataDir) // nothing has asked yet
		p.setTokenUse(in.TokenUse)
		p.mu.Lock()
		p.dataDir = in.DataDir
		p.mu.Unlock()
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
		tabs, ok := p.tabs()
		p.startAsks(tabs, ok)
		if ok {
			p.putLabelsBack(tabs)
			p.putAnswersBack(tabs)
		}
		p.refresh()
	case askTicked:
		p.closeDue()
		p.refresh()
	case "window/focus":
		var in struct {
			Tab string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		p.focused(in.Tab)
	case "tab/opened":
		var in struct {
			Tab tab `json:"tab"`
		}
		json.Unmarshal(params, &in)
		p.cameBack(in.Tab)
		p.refreshSoon()
	case "tab/changed":
		p.refreshSoon()
	case "tab/closed":
		var in struct {
			ID string `json:"id"`
		}
		json.Unmarshal(params, &in)
		p.forgetTab(in.ID)
		p.closed(in.ID)
		p.refreshSoon()
	case "claude/userPromptSubmit":
		var in struct {
			Tab    string `json:"tab"`
			Prompt string `json:"prompt"`
			Float  string `json:"float"`
		}
		json.Unmarshal(params, &in)
		if in.Float == "" {
			p.prompted(in.Tab, in.Prompt)
		}
	case "claude/sessionStart", "claude/stop":
		var in struct {
			Tab        string `json:"tab"`
			Session    string `json:"session"`
			Cwd        string `json:"cwd"`
			Transcript string `json:"transcriptPath"`
			Float      string `json:"float"`
		}
		json.Unmarshal(params, &in)
		if method == "claude/stop" && in.Float == "" {
			p.replied(in.Tab, in.Session)
		}
		p.heard(in.Tab, in.Transcript, in.Cwd, in.Float, method == "claude/stop")
	case "input/answered":
		var in struct {
			Input     string `json:"input"`
			Text      string `json:"text"`
			Cancelled bool   `json:"cancelled"`
			Tab       string `json:"tab"`
			Ask       string `json:"ask"`
		}
		json.Unmarshal(params, &in)
		p.answered(in.Input, in.Tab, in.Text, in.Ask, in.Cancelled)
	case "list/chosen":
		var in struct {
			List string `json:"list"`
			Row  string `json:"row"`
			Key  string `json:"key"`
			Tab  string `json:"tab"`
			Ask  string `json:"ask"`
		}
		json.Unmarshal(params, &in)
		switch in.List {
		case pickerList:
			p.picked(in.Row, in.Key, in.Tab)
		case askList:
			p.askChosen(in.Row, in.Key, in.Tab, in.Ask)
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
	case "tokenUse/changed":
		var in struct {
			TokenUse spend.Level `json:"tokenUse"`
		}
		json.Unmarshal(params, &in)
		p.setTokenUse(in.TokenUse)
		p.refresh() // the Asks list says when an answer isn't written up
	case "command/run":
		var in struct {
			Command string `json:"command"`
			Tab     string `json:"tab"`
			Text    string `json:"text"`
			Source  string `json:"source"`
			Ask     string `json:"ask"`
		}
		json.Unmarshal(params, &in)
		p.command(in.Command, in.Tab, in.Text, in.Source, in.Ask)
	}
}

// command runs one of the manifest's commands. notes.picker and notes.asks
// never come here: the window opens their list itself. A selection key's command comes with the
// selection as text and where it came from as source. pick is the window's,
// when it waits for the Ask.
func (p *plugin) command(id, tab, text, source, pick string) {
	switch id {
	case "notes.line":
		if line := unseen.TypedLine(text); line != "" {
			p.addLine(tab, line)
			return
		}
		p.askLine(tab)
	case "notes.selection":
		p.addSelection(tab, text, source)
	case "notes.refresh":
		p.refreshRecord(tab)
	case "notes.ask":
		// From the palette's typed row the question comes as text, so
		// the Ask opens without asking for it again.
		q := strings.TrimSpace(text)
		if q != "" && source == recordSource {
			p.followUp(tab, q)
			return
		}
		if q != "" {
			p.openAsk(tab, q, pick)
			return
		}
		p.wentNowhere(pick) // not until it's answered
		p.askQuestion(tab)
	case "notes.keep":
		p.toggleKeep(tab)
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
	setIf(in["floattermAsks"], &o.FloattermAsks)
	// As the settings page shows them, from inout-plugin.toml.
	if o.Model != "haiku" && o.Model != "sonnet" {
		o.Model = defaultOptions().Model
	}
	o.AskHours = min(max(o.AskHours, 1), 48)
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
	Number  int      `json:"number"`
	Kind    string   `json:"kind"`
	State   string   `json:"state"`
	Shown   bool     `json:"shown"`
	Name    string   `json:"name"`
	Cwd     string   `json:"cwd"`
	Project string   `json:"project"`
	Session string   `json:"session"`
	Note    string   `json:"note"`
	Look    string   `json:"look"`
	Asked   string   `json:"asked"`
	Spaces  []string `json:"spaces"`
}

// notesOpen says whether the tab has an old ✎ Notes tab, with its note in nvim.
func (t tab) notesOpen() bool { return slices.Contains(t.Spaces, notesSpace) }

// notesDir is the notes folder of a project (a git root), as InOut makes
// it for a tab's notes.
func (p *plugin) notesDir(project string) string {
	p.mu.Lock()
	data := p.dataDir
	p.mu.Unlock()
	return paths.NotesFrom(data, project)
}

// row is one row of a list, as list/set takes it.
type row struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Detail  string `json:"detail"`
	When    int64  `json:"when"`
	Style   string `json:"style"`
	Project string `json:"project"`
	New     bool   `json:"new,omitempty"`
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
	if err := p.c.call("input/show", map[string]string{"tab": id, "title": "Note for " + t.Name, "text": "", "command": "notes.line"}, &out); err != nil {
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

// answered takes a text field's answer: an Ask's question, or a line for
// the tab's notes. pick is the window's, when it waits for the Ask.
func (p *plugin) answered(input, id, text, pick string, cancelled bool) {
	if p.questionAnswered(input, id, text, pick, cancelled) {
		return
	}
	p.wentNowhere(pick) // a question from before the plugin started again
	p.waitMu.Lock()
	line := p.lines[input]
	delete(p.lines, input)
	p.waitMu.Unlock()
	if !line || cancelled || strings.TrimSpace(text) == "" {
		return
	}
	p.addLine(id, text)
}

// addLine adds text to tab id's notes as a line of its own.
func (p *plugin) addLine(id, text string) {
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
			p.say(on, attachRefusal)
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
				p.say(on, deleteRefusal)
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
			p.say(on, deleteRefusal)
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
	if err := notesfile.Delete(p.notesDir(note.project), note.id); err != nil {
		p.log.Printf("deleting note %s: %v", note.id, err)
	}
	p.refresh()
}

// refreshSoon reads the picker and badges again shortly, once for a burst
// of tab changes.
func (p *plugin) refreshSoon() {
	p.waitMu.Lock()
	defer p.waitMu.Unlock()
	if p.soon != nil || p.gone {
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
	dirs := map[string]string{} // once each, so one refresh has one answer
	for _, project := range projects {
		dir := p.notesDir(project)
		same := slices.Contains(slices.Collect(maps.Values(dirs)), dir)
		dirs[project] = dir
		if same {
			continue // a link to one that's listed: a note is listed once
		}
		notes, err := p.notes.List(dirs[project])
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
		id := filepath.Join(dirs[f.project], f.note.ID+".md")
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

	if askRows, note := p.askRows(tabs); askRows != nil && (p.askRowsAt == nil || !slices.Equal(askRows, p.askRowsAt) || note != p.askNoteAt) {
		if err := p.c.call("list/set", map[string]any{"list": askList, "rows": askRows, "note": note}, nil); err != nil {
			p.log.Printf("setting the Asks list's rows: %v", err)
		} else {
			p.askRowsAt, p.askNoteAt = askRows, note
		}
	}

	// An unread Ask's ● takes the badge's place over ✎.
	if p.badged == nil {
		p.badged = map[string]string{}
	}
	want := map[string]string{}
	for _, t := range tabs {
		switch {
		case p.unread(t.ID):
			want[t.ID] = "●"
		case t.Project != "" && t.Note != "" && notesfile.HasContent(filepath.Join(dirs[t.Project], t.Note+".md")):
			want[t.ID] = "✎"
		}
	}
	for id, text := range want {
		style := "muted"
		if text == "●" {
			style = "accent"
		}
		if p.badged[id] != text && p.decorate(id, "tab.badge", text, style) {
			p.badged[id] = text
		}
	}
	for id := range p.badged {
		if want[id] != "" {
			continue
		}
		if !slices.ContainsFunc(tabs, func(t tab) bool { return t.ID == id }) || p.decorate(id, "tab.badge", "", "") {
			delete(p.badged, id) // a closed tab's badge goes with it
		}
	}
}
