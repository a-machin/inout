package links

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
	"github.com/AaronMachin/inout/internal/readers"
)

// apiLevel is the plugin API level the built-in speaks.
const apiLevel = 1

// subscriptions are the events the built-in asks for in initialize.
var subscriptions = []string{"window/focus", "tab/closed", "tab/opened", "tab/changed"}

// listID is the links list's id.
const listID = "links.list"

// plugin is the built-in's main process, `inout builtin links`. Its
// notifications are handled one at a time on one goroutine (see client),
// so the fields after c need no lock.
type plugin struct {
	c     *client
	log   *log.Logger
	now   func() time.Time                        // the clock, swapped by tests
	start func(name string, args ...string) error // starts a program, swapped by tests
	pins  *pinStore

	transcripts *transcripts // links in Claude's transcripts, for Claude tabs

	dataDir string                      // from initialize
	seen    map[string]map[string]entry // each refreshed tab's links by id, with when each was seen, kept for a while after they go
	rows    map[string][]entry          // each refreshed tab's links as its rows show them
	recent  []string                    // refreshed tabs, the latest first
}

func newPlugin(stderr io.Writer) *plugin {
	home, _ := os.UserHomeDir() // with none there are no conversations to find
	return &plugin{
		log:   log.New(stderr, "", 0),
		now:   time.Now,
		start: startCommand,

		transcripts: &transcripts{reader: readers.Claude(home)},

		seen: map[string]map[string]entry{},
		rows: map[string][]entry{},
	}
}

// Main is `inout builtin links`: it speaks the plugin API over stdin and
// stdout, and logs to stderr, which is its log in InOut.
func Main(stdin io.Reader, stdout, stderr io.Writer) int {
	return newPlugin(stderr).serve(stdin, stdout)
}

func (p *plugin) serve(stdin io.Reader, stdout io.Writer) int {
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
			DataDir string `json:"dataDir"`
		}
		json.Unmarshal(params, &in)
		p.dataDir = in.DataDir
		return map[string]any{"api": apiLevel, "subscribe": subscriptions}, nil
	case "shutdown":
		return nil, nil
	}
	return nil, errNoMethod(method)
}

// handle takes one notification from InOut, one at a time in the order
// they came.
func (p *plugin) handle(method string, params json.RawMessage) {
	switch method {
	case initialized:
		// dataDir was set by initialize, answered before this came.
		p.pins = loadPins(p.dataDir, p.log)
	case "list/opened":
		var in struct {
			List string `json:"list"`
			Tab  string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		if in.List == listID && in.Tab != "" {
			p.refresh(in.Tab)
			p.send()
		}
	case "window/focus":
		var in focus
		json.Unmarshal(params, &in)
		// Switching tabs quickly queues a focus per tab passed through:
		// only the one the window ends up on is refreshed.
		if in.Tab != "" && !p.c.jobs.waiting(in.overtakenBy) {
			p.refresh(in.Tab)
			p.send()
		}
	case "tab/closed":
		var in struct {
			ID string `json:"id"`
		}
		json.Unmarshal(params, &in)
		p.closed(in.ID)
	case "list/chosen":
		var in struct {
			List string `json:"list"`
			Row  string `json:"row"`
			Key  string `json:"key"`
			Tab  string `json:"tab"`
		}
		json.Unmarshal(params, &in)
		if in.List == listID {
			p.chosen(in.Row, in.Key)
		}
	}
	// tab/opened and tab/changed need nothing yet: a tab's links are read
	// when a window goes to it or drops the list on it.
}

// focus is a window/focus: the window, and the tab it went to.
type focus struct {
	Window string `json:"window"`
	Tab    string `json:"tab"`
}

// overtakenBy says whether j is a later window/focus for the same window.
func (f focus) overtakenBy(j job) bool {
	if j.method != "window/focus" {
		return false
	}
	var later focus
	json.Unmarshal(j.params, &later)
	return later.Window == f.Window
}

// tab is a tab record as InOut gives it, the parts the built-in reads.
type tab struct {
	ID      string   `json:"id"`
	Cwd     string   `json:"cwd"`
	Session string   `json:"session"`
	Spaces  []string `json:"spaces"` // the built-in's space tabs it has open
}

// tabRecord is the tab's record, from tabs/list. A tab not found is one
// with no session, so its pins are kept under its id.
func (p *plugin) tabRecord(id string) tab {
	var tabs []tab
	if err := p.c.call("tabs/list", nil, &tabs); err != nil {
		p.log.Printf("reading the tabs: %v", err)
	}
	if i := slices.IndexFunc(tabs, func(t tab) bool { return t.ID == id }); i >= 0 {
		return tabs[i]
	}
	return tab{ID: id}
}

// found are the links InOut found in the tab's scrollback and screen,
// oldest first.
func (p *plugin) found(id string) []linkscan.Link {
	var out struct {
		Links []struct {
			Text string `json:"text"`
			Kind string `json:"kind"`
			Line int    `json:"line"`
		} `json:"links"`
	}
	if err := p.c.call("tab/links", map[string]string{"tab": id}, &out); err != nil {
		p.log.Printf("reading tab %s's links: %v", id, err)
		return nil
	}
	links := make([]linkscan.Link, 0, len(out.Links))
	for _, l := range out.Links {
		links = append(links, linkscan.Link{Text: l.Text, Kind: linkscan.Kind(l.Kind), Line: l.Line})
	}
	return links
}

// refresh reads the tab's links again, from its scrollback and, in a
// Claude tab, its session's transcript, and works out its rows. The tab's
// pins are added even when their link isn't found this time.
func (p *plugin) refresh(id string) {
	t := p.tabRecord(id)
	var said []entry
	if t.Session != "" {
		said = p.transcripts.links(t.Session, t.Cwd)
	}
	es, seen := seenNow(p.seen[id], p.found(id), said, p.now())
	p.seen[id] = seen
	home, _ := os.UserHomeDir()
	es = existingFiles(es, t.Cwd, home)

	for _, pin := range p.pins.pins(pinKey(t.ID, t.Session)) {
		// A pinned file stays listed even when it's gone: pins are A's.
		pin = placeFile(pin, t.Cwd, home)
		if i := slices.IndexFunc(es, func(e entry) bool { return e.id() == pin.id() }); i >= 0 {
			es[i].Pinned = pin.Pinned
			continue
		}
		// Gone from the scrollback: shown as seen when it was pinned.
		pin.Seen = pin.Pinned
		es = append(es, pin)
	}
	p.rows[id] = order(es)
	p.recent = slices.Insert(slices.DeleteFunc(p.recent, func(x string) bool { return x == id }), 0, id)
}

// maxRemembered is the most links a tab's seen times are kept for.
const maxRemembered = 2000

// seenNow works out when each of a tab's links was seen, from what was
// known before (old), the links in its scrollback, oldest first (found),
// and those in its Claude transcript (said). It returns the links found
// or said this time, and what to remember for next time.
//
// A link already known keeps its time, so one that scrolls out or is
// cleared and redrawn doesn't jump to the top when it shows again, unless
// the transcript says it later. A new link in the transcript is seen when
// it was said, even when it's on screen too, so a pull request Claude
// opened a minute ago sorts above older links still on screen. A new link
// only in the scrollback, or said on a transcript line with no time, is
// seen now, the scrollback's a millisecond apart so its order holds.
// Links that went are remembered too, but at most maxRemembered (2,000)
// of them, the oldest dropped first.
func seenNow(old map[string]entry, found []linkscan.Link, said []entry, now time.Time) ([]entry, map[string]entry) {
	known := make(map[string]entry, len(old)+len(found)+len(said))
	for id, e := range old {
		known[id] = e
	}
	var present []string
	here := map[string]bool{}
	for _, e := range said {
		if !here[e.id()] {
			here[e.id()] = true
			present = append(present, e.id())
		}
		if e.Seen.IsZero() {
			continue // no time in the transcript: dated below
		}
		if was, ok := known[e.id()]; !ok || e.Seen.After(was.Seen) {
			known[e.id()] = entry{Text: e.Text, Kind: e.Kind, Line: e.Line, Seen: e.Seen}
		}
	}
	for i, l := range found {
		e := entry{Text: l.Text, Kind: l.Kind, Line: l.Line}
		if !here[e.id()] {
			here[e.id()] = true
			present = append(present, e.id())
		}
		if _, ok := known[e.id()]; !ok {
			e.Seen = now.Add(-time.Duration(len(found)-1-i) * time.Millisecond)
			known[e.id()] = e
		}
	}
	// Said with no time and not known any other way: seen now.
	for _, e := range said {
		if _, ok := known[e.id()]; !ok {
			known[e.id()] = entry{Text: e.Text, Kind: e.Kind, Line: e.Line, Seen: now}
		}
	}

	if len(known) > maxRemembered {
		var gone []entry
		for id, e := range known {
			if !here[id] {
				gone = append(gone, e)
			}
		}
		slices.SortFunc(gone, func(a, b entry) int { return a.Seen.Compare(b.Seen) })
		for _, e := range gone[:min(len(gone), len(known)-maxRemembered)] {
			delete(known, e.id())
		}
	}

	es := make([]entry, 0, len(present))
	for _, id := range present {
		es = append(es, known[id])
	}
	return es, known
}

// send gives InOut the list's rows: the tabs refreshed most recently
// first, at most maxRows in all. Tabs whose rows no longer fit are
// forgotten until they're refreshed again.
func (p *plugin) send() {
	var rows []row
	for n, id := range p.recent {
		for _, e := range p.rows[id] {
			if len(rows) == maxRows {
				break
			}
			rows = append(rows, rowOf(id, e))
		}
		if len(rows) == maxRows {
			for _, gone := range p.recent[n+1:] {
				delete(p.rows, gone)
			}
			p.recent = p.recent[:n+1]
			break
		}
	}
	if rows == nil {
		rows = []row{}
	}
	if err := p.c.call("list/set", map[string]any{"list": listID, "rows": rows}, nil); err != nil {
		p.log.Printf("setting the links list: %v", err)
	}
}

// chosen acts on a key on a row: ctrl+p pins or unpins the link, Enter opens a
// web link in the browser and a file in the tab's floating space.
func (p *plugin) chosen(rowID, key string) {
	id, linkID, ok := strings.Cut(rowID, " ")
	if !ok {
		return
	}
	i := slices.IndexFunc(p.rows[id], func(e entry) bool { return e.id() == linkID })
	if i < 0 {
		return
	}
	e := p.rows[id][i]
	switch key {
	case "ctrl+p":
		t := p.tabRecord(id)
		p.pins.toggle(pinKey(t.ID, t.Session), e, p.now())
		p.refresh(id)
		p.send()
	case "enter":
		switch e.Kind {
		case linkscan.Web, linkscan.PR, linkscan.Artifact:
			p.openURL(e.Text)
		case linkscan.File:
			p.openFile(id, e)
		}
	}
}

// closed forgets a closed tab: its rows, when its links were seen, pins
// kept under its tab id, and the file its file space was to open.
func (p *plugin) closed(id string) {
	if id == "" {
		return
	}
	delete(p.seen, id)
	p.pins.forgetTab(id)
	if p.dataDir != "" {
		// The file its file space was to open.
		os.Remove(filepath.Join(p.dataDir, openDir, filepath.Base(id)+".json"))
	}
	had := slices.Contains(p.recent, id)
	delete(p.rows, id)
	p.recent = slices.DeleteFunc(p.recent, func(x string) bool { return x == id })
	if had {
		p.send()
	}
}
