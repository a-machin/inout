// Package digest turns a week of Claude Code transcripts into one short
// markdown file: what kept going wrong, counted and grouped, with a few
// redacted excerpts of what the user typed. It runs on this machine, uses no AI
// and sends nothing anywhere.
package digest

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/repos"
)

const (
	// maxExcerpts is the most excerpts a pattern shows.
	maxExcerpts = 3
	// A command counts as repeated from this many times, in this many
	// sessions. One the user types with ! is worth a line sooner.
	minRepeats, minRepeatSessions = 5, 2
	minOwnRepeats                 = 2
	// manyCompactions is how often a session can compact before it is listed.
	manyCompactions = 2
)

// Options says what to digest.
type Options struct {
	Reader     conversation.Reader
	Outputs    string // Claude Code's projects folder, where it saves tool outputs too
	Since, Now time.Time
	Excerpts   bool   // whether the user's words may be quoted, redacted
	Skip       string // a folder whose sessions are left out: the improver's own
	MaxBytes   int    // the most the markdown can be; 0 is 40 KB
}

// Digest is a week, counted.
type Digest struct {
	options     Options
	sessions    int
	subagents   int
	messages    int
	toolResults int
	badLines    int
	unreadable  int
	sections    []signal
	projects    []project
}

// signal is one signal's patterns, most frequent first.
type signal struct {
	title, about string
	rows         []row
}

// row is one pattern.
type row struct {
	count    int
	what     string // "wording, inout (2 sessions)"
	excerpts []string
}

// project is one project's line in the last table.
type project struct {
	name     string
	sessions map[string]bool
	counts   [compaction + 1]int
}

// Build reads the week's transcripts and counts what is in them. A
// transcript that can't be read is counted as such and left out; only a
// projects folder that can't be read, or ctx ending, is an error.
func Build(ctx context.Context, o Options) (*Digest, error) {
	files, err := findFiles(o.Reader, o.Outputs, o.Since)
	if err != nil {
		return nil, err
	}
	// In order, so a record in two transcripts is always counted for the same
	// one.
	slices.SortFunc(files.files, func(a, b source) int { return strings.Compare(a.path, b.path) })
	d := &Digest{options: o, unreadable: files.unreadable}
	results := make([]scanned, len(files.files))
	failed := make([]bool, len(files.files))
	each(len(files.files), func(i int) {
		if ctx.Err() != nil {
			return
		}
		var err error
		results[i], err = scan(o.Reader, files.files[i], o.Since)
		failed[i] = err != nil
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var events []event
	seen := map[string]bool{}
	sessions := map[string]string{} // each session's first folder
	skipped := map[string]bool{}
	for i, r := range results {
		if o.Skip != "" && (r.cwd == o.Skip || strings.HasPrefix(r.cwd, o.Skip+string(filepath.Separator))) {
			skipped[files.files[i].session] = true
		}
	}
	for i, r := range results {
		f := files.files[i]
		if skipped[f.session] {
			continue
		}
		if failed[i] {
			d.unreadable++
		}
		d.badLines += r.badLines
		if r.cwd == "" {
			continue // touched this week, with nothing from it
		}
		if f.subagent {
			d.subagents++
		} else {
			sessions[f.session] = r.cwd
		}
		for _, e := range r.events {
			id := string(rune('a'+e.kind)) + e.id
			if !seen[id] {
				seen[id] = true
				events = append(events, e)
			}
		}
	}
	d.sessions = len(sessions)
	for session, n := range files.toolResults {
		if !skipped[session] {
			d.toolResults += n
		}
	}
	d.count(events, sessions)
	return d, nil
}

// each runs f for 0 to n-1, as many at once as there are processors.
func each(n int, f func(int)) {
	var wg sync.WaitGroup
	next := make(chan int)
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := range next {
				f(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	wg.Wait()
}

// tally counts one signal by label and project.
type tally struct {
	order []string
	by    map[string]*pattern
}

type pattern struct {
	label    string
	projects map[string]bool
	sessions map[string]bool
	count    int
	texts    []string
}

func (t *tally) add(key, label, project string, e event) {
	p := t.by[key]
	if p == nil {
		if t.by == nil {
			t.by = map[string]*pattern{}
		}
		p = &pattern{label: label, projects: map[string]bool{}, sessions: map[string]bool{}}
		t.by[key] = p
		t.order = append(t.order, key)
	}
	p.count++
	p.projects[project] = true
	p.sessions[e.session] = true
	if e.text != "" {
		p.texts = append(p.texts, e.text)
	}
}

// rows is the patterns seen at least min times in at least minSessions
// sessions, most frequent first.
func (t *tally) rows(minCount, minSessions int, quote bool) []row {
	var out []row
	for _, key := range t.order {
		p := t.by[key]
		if p.count < minCount || len(p.sessions) < minSessions {
			continue
		}
		r := row{count: p.count, what: p.label + ", " + listed(p.projects) + " (" + plural(len(p.sessions), "session") + ")"}
		if quote {
			r.excerpts = excerpts(p.texts)
		}
		out = append(out, r)
	}
	sortRows(out)
	return out
}

func sortRows(rows []row) {
	slices.SortFunc(rows, func(a, b row) int {
		return cmp.Or(cmp.Compare(b.count, a.count), strings.Compare(a.what, b.what))
	})
}

// listed is the names in set in order, the first few of a long list.
func listed(set map[string]bool) string {
	const most = 4
	names := slices.Sorted(maps.Keys(set))
	if more := len(names) - most; more > 0 {
		names = append(names[:most], fmt.Sprintf("%d more", more))
	}
	return strings.Join(names, ", ")
}

// excerpts is the first few different excerpts that can be shown of texts.
func excerpts(texts []string) []string {
	var out []string
	for _, t := range texts {
		if e := excerpt(t); e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
		if len(out) == maxExcerpts {
			break
		}
	}
	return out
}

func (d *Digest) count(events []event, sessions map[string]string) {
	names := projectNames(events, sessions)
	projects := map[string]*project{}
	of := func(name string) *project {
		if projects[name] == nil {
			projects[name] = &project{name: name, sessions: map[string]bool{}}
		}
		return projects[name]
	}
	for session, cwd := range sessions {
		of(names[cwd]).sessions[session] = true
	}
	var tallies [compaction + 1]tally
	var asked []event
	compactions := map[string]int{}
	compactedIn := map[string]string{}
	pushback := map[string]bool{}
	for _, e := range events {
		name := names[e.cwd]
		of(name).counts[e.kind]++
		switch e.kind {
		case typed:
			d.messages++
			asked = append(asked, e)
		case compaction:
			compactions[e.session]++
			compactedIn[e.session] = name
		default:
			if e.kind == correction {
				pushback[e.text] = true
			}
			key := e.label + "\x00" + name
			if e.kind == command || e.kind == ownCommand {
				key = e.label // the same work by hand, wherever it is
			}
			tallies[e.kind].add(key, e.label, name, e)
		}
	}

	quote := d.options.Excerpts
	d.sections = []signal{
		{"Corrections", "The user pushing back on what Claude just did, by what it was about.", tallies[correction].rows(1, 1, quote)},
		{"Interruptions", "The user stopping Claude, by what it was doing. One that came with a rejected call is under those.", tallies[interruption].rows(1, 1, false)},
		{"Rejected tool calls", "Calls the user turned down.", tallies[rejection].rows(1, 1, false)},
		{"Tool errors", "Calls that failed, subagents' included.", tallies[toolError].rows(1, 1, false)},
		{"Hook errors", "Hooks that blocked a step or failed. A blocked call can be under Tool errors too.", tallies[hookError].rows(1, 1, false)},
		{"Repeated requests", "Messages asking for much the same thing in more than one session: a skill or a rule might save them.", repeated(asked, pushback, names, quote)},
		{"Repeated commands (Claude)", "Run at least 5 times in at least 2 sessions, subagents' included.", tallies[command].rows(minRepeats, minRepeatSessions, false)},
		{"The user's own ! commands", "Run by hand at least twice.", tallies[ownCommand].rows(minOwnRepeats, 1, false)},
		{"Sessions that compacted more than twice", "Long sessions that ran out of room.", manyTimes(compactions, compactedIn)},
	}
	for _, p := range projects {
		d.projects = append(d.projects, *p)
	}
	slices.SortFunc(d.projects, func(a, b project) int {
		return cmp.Or(cmp.Compare(b.weight(), a.weight()), strings.Compare(a.name, b.name))
	})
}

// weight orders projects by how much went on in them.
func (p project) weight() int { return len(p.sessions) + p.counts[typed] }

// repeated is the requests made in more than one session. Push back is left
// out, as it has a section of its own.
func repeated(asked []event, pushback map[string]bool, names map[string]string, quote bool) []row {
	asked = slices.DeleteFunc(slices.Clone(asked), func(e event) bool { return pushback[e.text] })
	texts := make([]string, len(asked))
	for i, e := range asked {
		texts[i] = e.text
	}
	var t tally
	for n, group := range similar(texts) {
		for _, i := range group {
			t.add(string(rune(n)), "a similar request", names[asked[i].cwd], asked[i])
		}
	}
	return t.rows(2, 2, quote)
}

func manyTimes(compactions map[string]int, in map[string]string) []row {
	var out []row
	for session, n := range compactions {
		if n > manyCompactions {
			out = append(out, row{count: n, what: "compacted in one session, " + in[session]})
		}
	}
	sortRows(out)
	return out
}

// projectNames is the name of the project each folder belongs to.
func projectNames(events []event, sessions map[string]string) map[string]string {
	names := map[string]string{}
	for _, e := range events {
		names[e.cwd] = ""
	}
	for _, cwd := range sessions {
		names[cwd] = ""
	}
	folders := make([]string, 0, len(names))
	for f := range names {
		folders = append(folders, f)
	}
	found := make([]string, len(folders))
	home, _ := os.UserHomeDir()
	each(len(folders), func(i int) { found[i] = projectName(folders[i], home) })
	for i, f := range folders {
		names[f] = found[i]
	}
	return names
}

// projectName is what the project in folder cwd is called: its git repo's
// main folder, so a worktree counts with its repo, or the folder itself.
// The home folder's own name is a person's, so it isn't used.
func projectName(cwd, home string) string {
	if cwd == "" {
		return "[folder]"
	}
	folder := filepath.Clean(cwd)
	if repo, _, ok := strings.Cut(folder, "/.claude/worktrees/"); ok {
		folder = repo
	}
	if strings.EqualFold(folder, home) || underUsers(folder) {
		return "home folder"
	}
	// git asks nothing of a folder that has gone.
	if info, err := os.Stat(folder); err == nil && info.IsDir() {
		root, answered := repos.Root(folder)
		for try := 0; !answered && try < 5; try++ { // git was too slow: the machine is busy
			root, answered = repos.Root(folder)
		}
		if root != "" && !same(root, home) && !underUsers(root) {
			folder = root
		}
	}
	for _, tmp := range []string{"/tmp", "/private/tmp"} {
		if folder == tmp || strings.HasPrefix(folder, tmp+"/") {
			return "temporary folder"
		}
	}
	return safeName(filepath.Base(folder), "[folder]")
}

// same is whether a and b are one folder, through links.
func same(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return a == b
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
