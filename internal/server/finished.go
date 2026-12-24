package server

// This file works out what is left to do in a session, so that whoever looks
// after it can close it without going in first. It only ever says: nothing is
// closed for looking finished.

import (
	"cmp"
	"context"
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

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/machine"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/roles"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/work"
)

const (
	// lookedFor is how long what was found in a session's processes,
	// conversation and folders stands while it does nothing.
	lookedFor = time.Minute
	// statusWait is how long project-status spends on finding it, less than a
	// caller waits for the answer.
	statusWait = 6 * time.Second
	// mostFolders is how many folders a session changed files in are looked at.
	mostFolders = 12
	// timerDue is the longest a timer of Claude's can be set for. A cron job
	// has no limit.
	timerDue = time.Hour
)

// noTime is what isn't known of a session when the time to look ran out.
const noTime = "InOut ran out of time to check it, so ask again"

// leftover is what is left to do in a session. With neither Holds nor Unsure
// there is nothing.
type leftover struct {
	Holds  []string // what closing it would leave undone or cut short
	Unsure []string // what may be, and can't be told from here
	Memory uint64   // what it and all it started take, in bytes
	// Last is when its conversation last gained anything, zero when that
	// wasn't looked at. A tab's own output isn't it: a redraw counts there.
	Last time.Time
}

func (l leftover) finished() bool { return len(l.Holds)+len(l.Unsure) == 0 }

// looked is what was found by looking further than the tab itself.
type looked struct {
	at            time.Time
	as            string // what the session was like then (seenAs)
	last          time.Time
	holds, unsure []string
}

// closable reports whether r is a session there's any question of closing:
// not a harness or a main agent, which stay for what comes next.
func (s *Server) closable(r store.TabRecord) bool {
	return r.Kind == "claude" && r.InBar() && !r.Closing && r.Role != roles.Harness && r.Key != "main" && s.mainOf(r.ProjectID) != r.ID
}

// leftovers is what is left to do in each of ids that is closable. It runs ps
// and git and reads conversations, so never on the way to answering a key.
// With fresh nothing found a moment ago is used again. When ctx ends, those
// not looked at yet say so.
func (s *Server) leftovers(ctx context.Context, ids []string, fresh bool) map[string]leftover {
	out := map[string]leftover{}
	var further []*Tab
	for _, id := range ids {
		t := s.tabs.Get(id)
		if t == nil || !s.closable(t.Record) {
			continue
		}
		l := leftover{}
		l.Holds, l.Unsure = s.leftInTab(t)
		out[id] = l
		if len(l.Holds) == 0 {
			further = append(further, t)
		}
	}
	for id, l := range s.lookFurther(ctx, further, fresh) {
		o := out[id]
		o.Holds, o.Unsure = append(o.Holds, l.holds...), append(o.Unsure, l.unsure...)
		o.Last = l.last
		out[id] = o
	}
	for id, n := range s.memoryOf(out) {
		o := out[id]
		o.Memory = n
		out[id] = o
	}
	return out
}

// leftInTab is what t itself, and what InOut knows of it, say is left.
func (s *Server) leftInTab(t *Tab) (holds, unsure []string) {
	r, id := t.Record, t.Record.ID
	hold := func(is bool, why string) {
		if is {
			holds = append(holds, why)
		}
	}
	facts := s.wakeFactsOf(id)
	starting := r.Waking || r.Replacing != "" || facts.Sleeping || facts.Rousing || facts.Settling || facts.Starting && facts.StartedAt.Equal(finishedAt(r, facts))
	switch c := doing(r); {
	case starting:
		holds = append(holds, "it's starting")
	case c != nil && c.State == claude.Working && c.Background > 0:
		holds = append(holds, "it's waiting on something it left running")
	case c != nil && c.State == claude.Working:
		holds = append(holds, "it's working")
	case c != nil && (c.State == claude.Error || c.State == claude.Paused):
		holds = append(holds, "it stopped part way through")
	case c == nil && !r.Asleep:
		holds = append(holds, "it hasn't started")
	}
	hold(s.calledFor()[id] || r.Claude != nil && (r.Claude.Look != "" || r.Claude.LookFlagged) || asking(t), "it's waiting on the user")
	typed := halfTyped(t)
	hold(typed, "something is half typed in it")
	if len(holds) == 0 && !r.Asleep && !atRest(s.screen(id)) {
		// Its box may say something is running, or text is put aside, or it may
		// be drawn in a way InOut doesn't know.
		unsure = append(unsure, "its screen doesn't show an empty prompt with nothing running")
	}
	if r.Claude != nil && r.Claude.ID != "" && !r.Asleep && !firstConversation(r) {
		unsure = append(unsure, "it moved to another conversation, and InOut looks only at the one it's in")
	}
	for _, o := range s.tabs.List() {
		switch or := o.Record; {
		case or.FloatOf == id && (or.Kind == "claude" || !shellAtPrompt(or, o.Term)):
			hold(!slices.Contains(holds, floatRuns), floatRuns)
		case or.FloatOf == id && halfTyped(o) && !typed:
			hold(true, "something is half typed in its float")
		case or.Parent == id && or.InBar() && !or.Closing:
			hold(!slices.Contains(holds, hasUnder), hasUnder)
		}
	}
	// A post to all isn't for it in particular, and wakes nobody.
	posts := slices.DeleteFunc(s.unseenPosts(id), func(p work.Post) bool { return slices.Contains(p.Affects, "all") })
	hold(len(posts) > 0, counted(len(posts), "forum post")+" for it that it hasn't been given")
	hold(s.deliveries.hasVisible(id), "an answer for it that it hasn't been given")
	for _, path := range recordFiles(decisionsDir(), r.Conversation()) {
		if rec, err := readRecord(path); err == nil && rec.PlanDone < rec.PlanTotal {
			hold(true, fmt.Sprintf("its own plan has %d of %d steps not done", rec.PlanTotal-rec.PlanDone, rec.PlanTotal))
			break
		}
	}
	return holds, unsure
}

const (
	floatRuns = "something is running in its float"
	hasUnder  = "a session under it is still open"
)

// counted is n things: "1 file", "3 files".
func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// decisionFile is what one of the decisions plugin's files says, as it was
// at a time and size.
type decisionFile struct {
	at      time.Time
	size    int64
	session string // the one it waits in, "" when it doesn't wait
}

// openDecisions is how many decisions wait in each session, for the user to
// answer or for their answer to be sent. One the agent took itself, or that
// was settled already, doesn't. There can be thousands of files, so each is
// read again only once it has changed. lookFurther has the turn.
func (s *Server) openDecisions(ctx context.Context, dir string) map[string]int {
	out := map[string]int{}
	if dir == "" {
		return out
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "d*.json"))
	known := make(map[string]decisionFile, len(files))
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || ctx.Err() != nil {
			continue
		}
		f, ok := s.decisionFiles[path]
		if !ok || f.size != info.Size() || !f.at.Equal(info.ModTime()) {
			f = decisionFile{at: info.ModTime(), size: info.Size()}
			var d struct{ Session, State, Section string }
			if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &d) == nil &&
				(d.State == "ready" || d.State == "open" && (d.Section == "" || d.Section == "needs-you")) {
				f.session = d.Session
			}
		}
		known[path] = f
		if f.session != "" {
			out[f.session]++
		}
	}
	s.decisionFiles = known
	return out
}

// seenAs is what a session's state and conversation were like, to tell that
// it has done something since.
func seenAs(r store.TabRecord) string {
	if r.Claude == nil {
		return ""
	}
	size := int64(-1)
	if info, err := os.Stat(r.Claude.Transcript); err == nil {
		size = info.Size()
	}
	return fmt.Sprint(r.Claude.Transcript, size, r.Claude.State, r.Claude.PID, r.Asleep)
}

// lookFurther is what the processes, conversations and folders of tabs say is
// left. One caller looks at a time.
func (s *Server) lookFurther(ctx context.Context, tabs []*Tab, fresh bool) map[string]looked {
	out := map[string]looked{}
	if len(tabs) == 0 {
		return out
	}
	select {
	case s.looking <- struct{}{}:
		defer func() { <-s.looking }()
	case <-ctx.Done():
		for _, t := range tabs {
			out[t.Record.ID] = looked{unsure: []string{noTime}}
		}
		return out
	}
	now := time.Now()
	for id, l := range s.lookedAt {
		if now.Sub(l.at) >= lookedFor {
			delete(s.lookedAt, id)
		}
	}
	for id := range s.didFiles {
		if s.tabs.Get(id) == nil {
			delete(s.didFiles, id)
		}
	}
	var procs []process
	var procsErr error
	listed, open := false, map[string]int{}
	folders := map[string]folderState{} // two sessions in one folder share a look
	for _, t := range tabs {
		id, as := t.Record.ID, seenAs(t.Record)
		if l, ok := s.lookedAt[id]; ok && !fresh && l.as == as {
			out[id] = l
			continue
		}
		if ctx.Err() != nil {
			out[id] = looked{unsure: []string{noTime}}
			continue
		}
		if !listed {
			procs, procsErr = listProcesses()
			open = s.openDecisions(ctx, decisionsDir())
			listed = true
		}
		var l looked
		if n := open[t.Record.Conversation()]; n > 0 {
			l.holds = []string{counted(n, "decision") + " still open for the user"}
		} else {
			l = s.look1(ctx, t, procs, procsErr, folders)
		}
		if ctx.Err() != nil {
			out[id] = looked{unsure: []string{noTime}}
			continue
		}
		l.at, l.as = now, as
		s.lookedAt[id], out[id] = l, l
	}
	return out
}

// look1 is lookFurther for one tab. Git is only run for one that nothing else
// holds.
func (s *Server) look1(ctx context.Context, t *Tab, procs []process, procsErr error, folders map[string]folderState) (l looked) {
	r := t.Record
	var began time.Time // its Claude, zero for one asleep
	if !r.Asleep {
		pid := 0
		if r.Claude != nil {
			pid = r.Claude.PID
		}
		if pid == 0 {
			pid = t.Term.ProgramPID()
		}
		at := slices.IndexFunc(procs, func(p process) bool { return p.pid == pid })
		switch {
		case procsErr != nil || at < 0:
			l.unsure = append(l.unsure, "InOut can't see what it's running")
		default:
			began = time.Now().Add(-procs[at].elapsed)
			if startedBySession(procs, pid) {
				l.holds = append(l.holds, "a program it started is still running")
			}
		}
	}
	d, err := s.didIn(ctx, r)
	switch {
	case ctx.Err() != nil:
		return l
	case err != nil:
		l.holds = append(l.holds, "its conversation can't be read, so it couldn't be opened again")
		return l
	}
	l.last = d.last
	if d.cutShort && claudeState(r) != claude.Done {
		l.holds = append(l.holds, "it stopped part way through")
	}
	if d.asks {
		l.holds = append(l.holds, "the last thing it said asks something")
	}
	if !began.IsZero() && slices.ContainsFunc(d.timers, func(t timer) bool {
		return t.at.After(began) && (t.lasts || time.Since(t.at) < timerDue)
	}) {
		l.holds = append(l.holds, "a timer or watch it set may not be over")
	}
	if usableDir(r.Cwd) != r.Cwd {
		l.unsure = append(l.unsure, "its folder has gone, so it may not open again in its conversation")
	}
	if len(l.holds) > 0 {
		return l
	}
	holds, unsure := leftInFolders(ctx, r.Cwd, d, folders)
	l.holds, l.unsure = append(l.holds, holds...), append(l.unsure, unsure...)
	return l
}

// timer is a timer or watch a session set. One that lasts has no end.
type timer struct {
	at    time.Time
	lasts bool
}

// deeds is what a conversation shows its session did.
type deeds struct {
	first, last time.Time
	cwd         string
	edited      map[string]bool // the files it changed with its edit tools
	timers      []timer
	asks        bool // the last thing it said has a question
	cutShort    bool // it ends with something the agent hadn't answered
}

// didFile is deeds for one file, as far as it has been read.
type didFile struct {
	next conversation.Cursor
	deeds
}

// asksIn finds a question in the last paragraph an agent wrote.
var asksIn = regexp.MustCompile("\\?[*_)\"'`]*(\\s|$)")

// didIn reads r's conversation and its subagents', only what they have
// gained since the last time. lookFurther has the turn.
func (s *Server) didIn(ctx context.Context, r store.TabRecord) (deeds, error) {
	path := ""
	if r.Claude != nil {
		path = r.Claude.Transcript
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return deeds{}, errors.New("no conversation")
	}
	reader := readers.Claude(s.tabs.homeOfClaude())
	subs, unread, err := reader.Subagents(path)
	if err != nil || unread > 0 {
		return deeds{}, cmp.Or(err, errors.New("a subagent's conversation can't be read"))
	}
	files := s.didFiles[r.ID]
	if files == nil {
		files = map[string]*didFile{}
		s.didFiles[r.ID] = files
	}
	all, err := readDid(ctx, reader, path, files)
	if err != nil {
		return deeds{}, err
	}
	out := all.deeds
	out.edited, out.timers = map[string]bool{}, slices.Clone(all.timers)
	for f := range all.edited {
		out.edited[f] = true
	}
	for _, sub := range subs {
		got, err := readDid(ctx, reader, sub.Path, files)
		if err != nil {
			return deeds{}, err
		}
		for f := range got.edited {
			out.edited[f] = true
		}
		out.timers = append(out.timers, got.timers...)
	}
	return out, nil
}

// readDid is didIn for one file. files has what was read of each before.
func readDid(ctx context.Context, reader conversation.Reader, path string, files map[string]*didFile) (*didFile, error) {
	f := files[path]
	if f == nil {
		f = &didFile{deeds: deeds{edited: map[string]bool{}}}
	}
	next, err := reader.Read(path, f.next, conversation.Messages|conversation.Calls|conversation.Results, func(e *conversation.Entry) bool {
		f.take(e)
		return ctx.Err() == nil
	})
	if errors.Is(err, conversation.ErrRewritten) && f.next != 0 {
		delete(files, path)
		return readDid(ctx, reader, path, files)
	}
	if err != nil {
		delete(files, path) // some of it may have been taken
		return nil, err
	}
	f.next = next
	files[path] = f
	return f, ctx.Err()
}

// take adds one record.
func (d *deeds) take(e *conversation.Entry) {
	if e.Bad || e.Provisional {
		return
	}
	if !e.Time.IsZero() {
		if d.first.IsZero() {
			d.first = e.Time
		}
		d.last = e.Time
	}
	d.cwd = cmp.Or(e.Cwd, d.cwd)
	for _, p := range e.Parts {
		switch {
		case p.Call != nil:
			d.cutShort = true // until the agent says something after it
			if p.Call.Kind == conversation.Timer {
				d.timers = append(d.timers, timer{e.Time, strings.HasPrefix(p.Call.Name, "Cron")})
			}
			if p.Call.Kind != conversation.EditFile {
				continue
			}
			for _, path := range append([]string{p.Call.Path}, editPaths(p.Call.Edits)...) {
				if path != "" && !filepath.IsAbs(path) {
					path = filepath.Join(d.cwd, path)
				}
				if path != "" {
					d.edited[filepath.Clean(path)] = true
				}
			}
		case p.Kind == conversation.Interruption, p.Kind == conversation.ToolResult:
			d.cutShort = true
		case p.Kind == conversation.Message && p.Origin == conversation.Agent && !e.Queued:
			paragraphs := strings.Split(strings.TrimSpace(p.Text), "\n\n")
			d.asks, d.cutShort = asksIn.MatchString(paragraphs[len(paragraphs)-1]), false
		case p.Kind == conversation.Message && (p.Origin == conversation.Person || p.Origin == conversation.InOut || p.Origin == conversation.Session || p.Origin == conversation.TaskNotice):
			d.asks, d.cutShort = false, true
		}
	}
}

func editPaths(edits []conversation.Edit) []string {
	var out []string
	for _, e := range edits {
		out = append(out, e.Path)
	}
	return out
}

// memoryOf is what each session of of takes with all it started, its holder
// included.
func (s *Server) memoryOf(of map[string]leftover) map[string]uint64 {
	if len(of) == 0 {
		return nil
	}
	list, err := machine.Processes()
	if err != nil {
		log.Printf("server: listing what's running: %v", err)
		return nil
	}
	parent := parents(list)
	roots, ids := []int{}, []string{}
	for id := range of {
		if t := s.tabs.Get(id); t != nil {
			if root := topProcess(t, parent); root != 0 {
				roots, ids = append(roots, root), append(ids, id)
			}
		}
	}
	sizes, out := machine.Trees(list, roots, machine.Memory), map[string]uint64{}
	for i, id := range ids {
		out[id] = sizes[roots[i]]
	}
	return out
}

// parents is each process's parent.
func parents(list []machine.Process) map[int]int {
	out := make(map[int]int, len(list))
	for _, p := range list {
		out[p.PID] = p.Parent
	}
	return out
}

// topProcess is the process t's program and its holder both come under: the
// holder, or the program when that has none. 0 when t runs nothing.
func topProcess(t *Tab, parent map[int]int) int {
	pid := t.Term.ProgramPID()
	if up := parent[pid]; pid != 0 && up > 1 && up != os.Getpid() {
		return up
	}
	return pid
}
