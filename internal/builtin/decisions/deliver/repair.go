package deliver

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Before InOut had this plugin built in, a resumed conversation could take every decision of any
// session that owned an id it had seen. InOut starting its tabs again resumes
// them all, so decisions ended up on the sessions of other tabs, sometimes by
// way of several. repair puts those back when the plugin starts. A decision's
// tab never moved with it, so that says where it belongs.
//
// The tab alone isn't enough: someone may have quit Claude there and started
// another, which knows nothing of it. So the session the tab is on now must
// have asked it, as its transcript shows, or have followed the one that did by
// /clear. One whose tab has closed, or that can't be shown to be its tab's, is
// left and listed.

// parseTime is a stored or transcript time, zero when it isn't one.
func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// span is a decisions_add call under way: from the call to its result, and the
// ids that names, none when there is no result.
type span struct {
	from, to time.Time
	ids      []string
}

// told is what a conversation shows of its own decisions.
type told struct {
	adds   []span
	reads  map[string][]sight // when it read each decision, by id
	handed map[string][]sight // when it was handed the answer to each
	asks   map[string][]sight // when it was handed a question about each
}

// sight is a decision seen in a transcript: when, and what tells it from one with
// the same id in another repository, when the transcript says.
type sight struct {
	at     time.Time
	text   string // a read's result, which has when the decision was made
	folder string // the store folder a pointer names
}

// addSlack is how far a call's times in the transcript and the plugin's clock may
// be apart, and longestAdd how long an add with no result is taken to have run.
const (
	addSlack   = 2 * time.Second
	longestAdd = time.Minute
)

var (
	addTool    = onuse.Pattern(`(^|__)decisions_add$`)
	getTool    = onuse.Pattern(`(^|__)decisions_get$`)
	aRead      = onuse.Pattern(`^(?:\S.* )?(d\d+), (?:this|another) session\b`)
	madeAt     = onuse.Pattern(`"createdAt": "([^"]+)"`)
	anID       = onuse.Pattern(`\bd\d+\b`)
	handedLine = onuse.Pattern(`(?m)^The person (?:answered|overruled) .*$`)
	asksLine   = onuse.Pattern(`(?m)^The person asked about .*$`)
	// aTitle is a decision's title as nameOf gives it: it can mention other ids.
	aTitle   = onuse.Pattern(` \("[^"]*"\)`)
	handedID = onuse.Pattern(`\b(d\d+)\b(?: in (\S+-[0-9a-f]{8})\b)?`)
)

// attachment is what Claude Code adds to a conversation other than as a message:
// a prompt queued while Claude worked, or a hook's context.
type attachment struct {
	Attachment struct {
		Prompt  json.RawMessage `json:"prompt"`
		Content json.RawMessage `json:"content"`
	} `json:"attachment"`
}

// attached is every text in an attachment's line.
func attached(line []byte) []string {
	var a attachment
	if json.Unmarshal(line, &a) != nil {
		return nil
	}
	return append(texts(a.Attachment.Prompt), texts(a.Attachment.Content)...)
}

// texts is every text in raw: a string, a list of them, or content blocks.
func texts(raw json.RawMessage) (out []string) {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	for _, b := range blocks(raw) {
		out = append(out, b.Text)
	}
	return out
}

// readTold reads the transcript at path.
func readTold(path string) (told, error) {
	k := told{reads: map[string][]sight{}, handed: map[string][]sight{}, asks: map[string][]sight{}}
	adding, getting := map[string]time.Time{}, map[string]bool{}
	pointed := func(at time.Time, text string) {
		for lines, seen := range map[*regexp.Regexp]map[string][]sight{handedLine(): k.handed, asksLine(): k.asks} {
			for _, line := range lines.FindAllString(text, -1) {
				for _, m := range handedID().FindAllStringSubmatch(aTitle().ReplaceAllString(line, ""), -1) {
					seen[m[1]] = append(seen[m[1]], sight{at: at, folder: m[2]})
				}
			}
		}
	}
	err := eachLine(path, func(line []byte) {
		var e entry
		if json.Unmarshal(line, &e) != nil || e.IsSidechain {
			return
		}
		at := parseTime(e.Timestamp)
		if at.IsZero() {
			return
		}
		if e.Type == "attachment" {
			for _, text := range attached(line) {
				pointed(at, text)
			}
			return
		}
		for _, b := range blocks(e.Message.Content) {
			switch {
			case e.Type == "assistant" && b.Type == "tool_use" && addTool().MatchString(b.Name):
				adding[b.ID] = at
			case e.Type == "assistant" && b.Type == "tool_use" && getTool().MatchString(b.Name):
				getting[b.ID] = true
			case e.Type == "user" && b.Type == "tool_result":
				if from, ok := adding[b.ToolUseID]; ok {
					k.adds = append(k.adds, span{from, at, anID().FindAllString(strings.Join(texts(b.Content), " "), -1)})
					delete(adding, b.ToolUseID)
				}
				if !getting[b.ToolUseID] {
					continue
				}
				for _, text := range texts(b.Content) {
					if m := aRead().FindStringSubmatch(text); m != nil {
						k.reads[m[1]] = append(k.reads[m[1]], sight{at: at, text: strings.Join(madeAt().FindAllString(text, -1), " ")})
					}
				}
			case e.Type == "user" && b.Type == "text":
				pointed(at, b.Text)
			}
		}
	})
	for _, from := range adding {
		k.adds = append(k.adds, span{from: from, to: from.Add(longestAdd)})
	}
	return k, err
}

// asked is whether d was added by one of the conversation's own calls: made
// while it ran, as ids repeat across repositories, and named in its result, when
// that names any, as another session can add one at the same moment.
func (k told) asked(d *store.Decision) bool {
	made := parseTime(d.CreatedAt)
	return !made.IsZero() && slices.ContainsFunc(k.adds, func(s span) bool {
		return (len(s.ids) == 0 || slices.Contains(s.ids, d.ID)) && !made.Before(s.from.Add(-addSlack)) && !made.After(s.to.Add(addSlack))
	})
}

// has is when session's conversation first had d's answer, by being handed it or
// by reading it, "" when it hasn't. dir is d's store folder.
func (r *repairRun) has(session, dir string, d *store.Decision) string {
	if d.Answer == nil {
		return ""
	}
	k := r.talk(session)
	at := r.first(append(slices.Clone(k.reads[d.ID]), k.handed[d.ID]...), parseTime(d.Answer.AnsweredAt), session, dir, d)
	if at.IsZero() {
		return ""
	}
	return stampOf(at)
}

// first is the earliest of seen, in session's conversation, that is of d, stored
// in dir, and not before since. It's zero when none is. One that doesn't say
// which repository's it is counts only when it can be no other's: an answer sent
// twice is better than one never sent.
func (r *repairRun) first(seen []sight, since time.Time, session, dir string, d *store.Decision) (at time.Time) {
	for _, x := range seen {
		if x.at.Before(since) || x.folder != "" && x.folder != filepath.Base(dir) ||
			x.text != "" && !strings.Contains(x.text, d.CreatedAt) ||
			x.folder == "" && x.text == "" && r.another(session, dir, d.ID) {
			continue
		}
		if at.IsZero() || x.at.Before(at) {
			at = x.at
		}
	}
	return at
}

// another is whether session's conversation can have been told of a decision
// with this id in another repository than dir's: one it, or one before it by
// /clear, asked, or that is or was on it. One that can't be read may be.
func (r *repairRun) another(session, dir, id string) bool {
	for _, other := range r.s.folders() {
		if other == dir {
			continue
		}
		if _, err := os.Stat(filepath.Join(other, id+".json")); os.IsNotExist(err) {
			continue
		}
		d, err := store.Open(other).Read(id)
		if err != nil || slices.Contains([]string{d.Session, d.MovedFrom, d.ToldTo}, session) ||
			d.HeldFor != nil && d.HeldFor.Session == session || r.line(other, session, d) != nil {
			return true
		}
	}
	return false
}

func stampOf(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// repairRun is one run: the transcripts it has read, by session, and what it did.
type repairRun struct {
	s       *Sender
	talks   map[string]told
	paths   map[string]string // where a session's transcript is, when InOut said
	kept    string            // this run's folder of copies, made with the first
	changed []string
	left    map[string][]string // by tab
}

// path is where session's transcript is, "" when it isn't found.
func (r *repairRun) path(session string) string {
	if path := r.paths[session]; path != "" || strings.ContainsAny(session, `*?[\/`) {
		return path
	}
	if found, _ := filepath.Glob(filepath.Join(r.s.Projects, "*", session+".jsonl")); len(found) > 0 {
		return found[0]
	}
	return ""
}

// talk is what session's transcript shows, nothing when it can't be read.
func (r *repairRun) talk(session string) told {
	if k, ok := r.talks[session]; ok {
		return k
	}
	var k told
	if path := r.path(session); path != "" {
		reading <- struct{}{}
		var err error
		k, err = readTold(path)
		<-reading
		if err != nil {
			log.Printf("repair: %s's transcript couldn't be read: %v", session, err)
			k = told{}
		}
	}
	r.talks[session] = k
	return k
}

// line is session, the one d's tab is on, and those before it back to the one
// that asked d, each following the next by /clear, which leaves continuedFrom in
// its session record. It is nil when none of them asked it.
func (r *repairRun) line(dir, session string, d *store.Decision) (line []string) {
	for session != "" && !slices.Contains(line, session) {
		line = append(line, session)
		if r.talk(session).asked(d) {
			return line
		}
		rec, err := store.ReadSession(dir, session)
		if err != nil || rec == nil {
			return nil
		}
		session = rec.ContinuedFrom
	}
	return nil
}

// waits is whether d still waits for the person or for Claude, so that where it
// is matters.
func waits(d *store.Decision) bool {
	switch d.State {
	case "open", "live", "ready", "parked", store.StateClarityCheck:
		return true
	}
	return false
}

// repair puts back the decisions older builds moved to another tab's session,
// tabs being InOut's as Start was given them. It can read long transcripts. It
// sends nothing.
func (s *Sender) repair(tabs []tabInfo) {
	if s.Projects == "" || s.DataDir == "" {
		return
	}
	current := map[string]string{}
	s.mu.Lock()
	for _, t := range tabs {
		current[t.ID] = s.sessions[t.ID]
	}
	s.mu.Unlock()
	for tab, session := range current {
		s.Awaited(tab, session)
	}
	r := s.newRun()
	r.look(current, func(string) bool { return true })
	s.mu.Lock()
	s.left = r.left
	s.listLeft()
	s.mu.Unlock()
}

// follow puts what session's line asked in another tab under tab, where its
// conversation has been resumed, so a /clear here takes it along. What it holds
// without having asked stays under the tab that says whose it is. It is whether
// anything changed.
func (s *Sender) follow(tab, session, transcriptPath string) (changed bool) {
	r := s.newRun()
	if transcriptPath != "" {
		r.paths[session] = transcriptPath
	}
	for _, dir := range s.folders() {
		ds, _, err := store.Open(dir).ForSession(session)
		if err != nil {
			log.Printf("delivery: %v", err)
			continue
		}
		for _, d := range ds {
			if d.Tab == "" || d.Tab == tab || r.line(dir, session, d) == nil {
				continue
			}
			s.mu.Lock()
			change(item{dir: dir, id: d.ID}, func(d *store.Decision) bool {
				if d.Session != session {
					return false
				}
				d.Tab, changed = tab, true
				return true
			})
			s.mu.Unlock()
		}
	}
	return changed
}

// opened is repair for one tab, now known to be on session: the decisions
// session's line asked there that are on another. It is whether anything changed.
func (s *Sender) opened(tab, session, transcriptPath string) bool {
	if s.Projects == "" || s.DataDir == "" {
		return false
	}
	s.opening <- struct{}{}
	defer func() { <-s.opening }()
	r := s.newRun()
	if transcriptPath != "" {
		r.paths[session] = transcriptPath
	}
	r.look(map[string]string{tab: session}, func(t string) bool { return t == tab })
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.left[tab], r.left[tab]) {
		s.left[tab] = r.left[tab]
		s.listLeft()
	}
	return len(r.changed) > 0
}

func (s *Sender) newRun() *repairRun {
	return &repairRun{s: s, talks: map[string]told{}, paths: map[string]string{}, left: map[string][]string{}}
}

// look goes through the decisions of the tabs in says yes to. current is the
// session each open tab is on, "" when that isn't known.
func (r *repairRun) look(current map[string]string, in func(tab string) bool) {
	for _, dir := range r.s.folders() {
		ds, _, err := store.Open(dir).All()
		if err != nil {
			log.Printf("repair: %v", err)
			continue
		}
		for _, d := range ds {
			if d.Tab == "" || d.Session == "" || !in(d.Tab) {
				continue
			}
			session, open := current[d.Tab]
			switch {
			case session == d.Session:
			case !open:
				if d.MovedFrom != "" && waits(d) {
					r.leave(dir, d, "tab "+d.Tab+notBack)
				}
			case session == "": // opened has it
			default:
				if line := r.line(dir, session, d); line != nil {
					r.putBack(dir, d.ID, d.Tab, d.Session, line)
				} else if waits(d) {
					r.leave(dir, d, "tab "+d.Tab+" is on "+session+", which didn't ask it")
				}
			}
		}
	}
	if len(r.changed) > 0 {
		log.Printf("repair: put %d decisions back on their own tab's session. Copies of them as they were are in %s", len(r.changed), r.kept)
	}
}

// notBack is why one is left when InOut hasn't given its tab, which may have
// closed, or still be coming back after a restart. Here has it when it does.
const notBack = " isn't one InOut has given"

func (r *repairRun) leave(dir string, d *store.Decision, why string) {
	r.left[d.Tab] = append(r.left[d.Tab], fmt.Sprintf("%s in %s (%s) stays on %s: %s", d.ID, filepath.Base(dir), d.State, d.Session, why))
}

// putBack moves one decision from the session it was wrongly given to the one
// its tab is on, the first of line (see line), unless it has changed hands since
// it was looked at. An answer any of line has is marked sent, and one that may be
// with the other session, or on its way there, stays: nothing the repair does can
// send an answer twice.
func (r *repairRun) putBack(dir, id, tab, from string, line []string) {
	session := line[0]
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	if r.s.sessions[tab] != session {
		return
	}
	st := store.Open(dir)
	d, err := st.Read(id)
	if err != nil {
		log.Printf("repair: %v", err)
		return
	}
	if d.Session != from || d.Tab != tab {
		return
	}
	did := "moved from " + from + " to " + session
	if h := d.HeldFor; h != nil && (h.Tab != tab || h.Session != session) {
		r.leave(dir, d, "an answer or a question is on its way there")
		return
	}
	if d.State == "ready" {
		at := actedOn(d)
		for _, was := range line {
			if at == "" {
				at = r.has(was, dir, d) // read already, for line
			}
		}
		switch {
		case at != "":
			markSent(d, at)
			d.HeldFor = nil
			did += ", and marked sent, as Claude has the answer"
		case d.ToldAt != "":
			r.leave(dir, d, "its answer was handed to "+d.ToldTo)
			return
		}
	}
	d.Session, d.MovedFrom = session, ""
	if len(line) > 1 {
		d.MovedFrom = line[1]
	}
	if err := r.keep(dir, id, did); err != nil {
		log.Printf("repair: %s in %s is left, as no copy of it could be kept: %v", id, filepath.Base(dir), err)
		return
	}
	if err := st.Write(d); err != nil {
		log.Printf("repair: %v", err)
		return
	}
	change := id + " in " + filepath.Base(dir) + " " + did
	r.changed = append(r.changed, change)
	log.Print("repair: " + change)
}

// keep copies a decision's file as it is, and notes what is about to be done to
// it beside the copies.
func (r *repairRun) keep(dir, id, did string) error {
	if r.kept == "" {
		r.kept = filepath.Join(r.s.DataDir, "session-moves", time.Now().Format("2006-01-02-150405.000"))
	}
	to := filepath.Join(r.kept, filepath.Base(dir))
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(to, id+".json"), b, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(r.kept, "changes.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s in %s %s\n", id, filepath.Base(dir), did)
	return errors.Join(err, f.Close())
}

// closedLeft has the list say tab closed, as InOut now has. Called with mu held.
func (s *Sender) closedLeft(tab string) {
	was := s.left[tab]
	var now []string
	for _, line := range was {
		line, _, _ = strings.Cut(line, ": ")
		now = append(now, line+": tab "+tab+" has closed")
	}
	if !slices.Equal(was, now) {
		s.left[tab] = now
		s.listLeft()
	}
}

// listLeft writes the list of those left where they are, and logs what wasn't on
// it. Called with mu held.
func (s *Sender) listLeft() {
	path := filepath.Join(s.DataDir, "session-moves", "left-alone.log")
	tabs := make([]string, 0, len(s.left))
	for tab := range s.left {
		tabs = append(tabs, tab)
	}
	slices.Sort(tabs)
	b, _ := os.ReadFile(path)
	was := string(b)
	text := ""
	for _, tab := range tabs {
		for _, line := range s.left[tab] {
			text += line + "\n"
			if !strings.Contains(was, line+"\n") {
				log.Print("repair: left alone: " + line)
			}
		}
	}
	if was == text {
		return
	}
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = os.WriteFile(path, []byte(text), 0o600)
	}
	if err != nil {
		log.Printf("repair: %v", err)
	}
}
