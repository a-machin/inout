package server

// This file works out what is left to do in a session, so that whoever looks
// after it can close it without going in first. It only ever says: nothing is
// closed for looking finished.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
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
	// lookWait is how long looking goes on for once nobody waits for it, so
	// that asking again finds what there wasn't time for.
	lookWait = time.Minute
	// mostFolders is how many folders a session changed files in are looked at.
	mostFolders = 12
	// timerDue is the longest a timer of Claude's can be set for.
	timerDue = time.Hour
	// cronDue is how long a cron job of Claude's can last, and a day to spare.
	cronDue = 8 * 24 * time.Hour
)

// noTime is what isn't known of a session when the time to look ran out.
const noTime = "InOut ran out of time to check it, so ask again"

// finishedMisses is what InOut can't see of a session it calls finished.
const finishedMisses = "files a shell command wrote in a folder where the session never used git"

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
	before := map[string]string{}
	for _, id := range ids {
		t := s.tabs.Get(id)
		if t == nil || !s.closable(t.Record) {
			continue
		}
		l := leftover{}
		l.Holds, l.Unsure = s.leftInTab(t)
		out[id] = l
		if len(l.Holds) == 0 {
			further, before[id] = append(further, t), seenAs(t.Record)
		}
	}
	for id, l := range s.lookUntil(ctx, further, fresh) {
		o := out[id]
		// Looking can take seconds, and it may have been given something
		// meanwhile.
		t := s.tabs.Get(id)
		if t == nil {
			delete(out, id)
			continue
		}
		o.Holds, o.Unsure = s.leftInTab(t)
		if seenAs(t.Record) != before[id] {
			o.Unsure = append(o.Unsure, "it did something while InOut was looking, so ask again")
		}
		o.Holds, o.Unsure = append(o.Holds, l.holds...), append(o.Unsure, slices.DeleteFunc(slices.Clone(l.unsure), func(why string) bool { return slices.Contains(o.Unsure, why) })...)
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
	case c != nil && (c.Pending != "" || !c.SentBack.IsZero()):
		holds = append(holds, "it's working") // or it isn't known yet that it isn't
	case c != nil && (c.State == claude.Error || c.State == claude.Paused):
		holds = append(holds, "it stopped part way through")
	case c == nil && !r.Asleep:
		holds = append(holds, "it hasn't started")
	}
	hold(s.answering(r), "it's giving its closing answers")
	hold(s.waits.any(id), "it's waiting for something, which InOut wakes it for")
	hold(s.calledFor()[id] || r.Claude != nil && (r.Claude.Look != "" || r.Claude.LookFlagged || r.Claude.InChat() != "") || asking(t), "it's waiting on the user")
	typed := halfTyped(t)
	hold(typed, "something is half typed in it")
	if len(holds) == 0 && !r.Asleep && !atRest(s.screen(id)) {
		// Its box may say something is running, or text is put aside, or it may
		// be drawn in a way InOut doesn't know.
		unsure = append(unsure, "its screen doesn't show an empty prompt with nothing running")
	}
	if c := r.Claude; c != nil && c.ID != "" && !r.Asleep && (!firstConversation(r) || c.PID != 0 && r.SwitchedPID == c.PID) {
		unsure = append(unsure, movedOn)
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
	if l := looseEndsOf(r); l.Count() > 0 {
		first := l.NotTested
		if len(l.Ends) > 0 {
			first = l.Ends[0]
		}
		first = "\"" + clip(first, 60) + "\""
		if l.Count() > 1 {
			first = "the first " + first
		}
		hold(true, counted(l.Count(), "loose end")+" it says it left, "+first)
	}
	// A post only to all isn't for it in particular.
	unseen, err := s.readUnseen(id)
	if err != nil {
		unsure = append(unsure, "its project's forum can't be read")
	}
	posts := slices.DeleteFunc(unseen, func(p work.Post) bool {
		return !slices.ContainsFunc(p.Affects, func(to string) bool { return to != "all" })
	})
	hold(len(posts) > 0, counted(len(posts), "forum post")+" for it that it hasn't been given")
	hold(s.deliveries.hasVisible(id), "an answer for it that it hasn't been given")
	for _, path := range recordFiles(decisionsDir(), r.Conversation()) {
		rec, err := readRecord(path)
		if err != nil {
			unsure = append(unsure, "its own plan can't be read")
			break
		}
		if rec.PlanDone < rec.PlanTotal {
			hold(true, fmt.Sprintf("its own plan has %d of %d steps not done", rec.PlanTotal-rec.PlanDone, rec.PlanTotal))
			break
		}
	}
	return holds, unsure
}

const (
	floatRuns = "something is running in its float"
	hasUnder  = "a session under it is still open"
	movedOn   = "it moved to another conversation, and InOut looks only at the one it's in"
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
	title   string
	from    string // the tab it was raised in, when it has been moved since
	parked  bool   // put off by the user
}

// openIn is what's said of the decisions open in the session of a tab. The
// plugin can move one to another session, so one raised in some other tab may
// not be this session's to wait for.
func openIn(open []decisionFile, tab string) (own string, maybe []string) {
	named := func(of []decisionFile) string {
		if len(of) == 0 {
			return ""
		}
		title := "\"" + clip(of[0].title, 60) + "\""
		if len(of) > 1 {
			title = "the first " + title
		}
		return counted(len(of), "decision") + " still open for the user, " + title
	}
	var mine, others, parked []decisionFile
	for _, d := range open {
		switch {
		case d.from != "" && d.from != tab:
			others = append(others, d)
		case d.parked:
			parked = append(parked, d)
		default:
			mine = append(mine, d)
		}
	}
	if text := named(others); text != "" {
		maybe = append(maybe, text+", moved here from another session so may not be its own")
	}
	if text := named(parked); text != "" {
		maybe = append(maybe, text+", which they put off")
	}
	return named(mine), maybe
}

func clip(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}

// openDecisions is the decisions that wait in each session, for the user to
// answer or for their answer to be sent. One the agent took itself, or that
// was settled already, doesn't. There can be thousands of files, so each is
// read again only once it has changed. One raised outside a session goes by
// its tab. unread is a file that couldn't be read, "" for none. lookFurther
// has the turn.
func (s *Server) openDecisions(ctx context.Context, dir string) (out map[string][]decisionFile, unread string) {
	out = map[string][]decisionFile{}
	if dir == "" {
		return out, ""
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*", "d*.json"))
	known := make(map[string]decisionFile, len(files))
	for _, path := range files {
		f, ok := s.decisionFiles[path]
		if ctx.Err() != nil {
			if ok {
				known[path] = f
			}
			continue
		}
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			unread = path
			continue
		}
		if !ok || f.size != info.Size() || !f.at.Equal(info.ModTime()) {
			f = decisionFile{at: info.ModTime(), size: info.Size()}
			var d struct{ Session, State, Section, Title, Tab, MovedFrom string }
			data, err := os.ReadFile(path)
			if err == nil {
				err = json.Unmarshal(data, &d)
			}
			if err != nil {
				unread = path // and read again next time
				continue
			}
			// live is one the user is talking over with the agent.
			if d.State == "ready" || d.State == "live" || (d.State == "open" || d.State == "parked") && (d.Section == "" || d.Section == "needs-you") {
				f.session, f.title, f.parked = d.Session, d.Title, d.State == "parked"
				if d.Session == "" && d.Tab != "" {
					f.session = "tab " + d.Tab
				}
				if d.MovedFrom != "" {
					f.from = d.Tab
				}
			}
		}
		known[path] = f
		if f.session != "" {
			out[f.session] = append(out[f.session], f)
		}
	}
	s.decisionFiles = known
	return out, unread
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

// lookUntil is what lookFurther finds of tabs before ctx ends. The rest say
// there wasn't time, and are still looked at, for whoever asks next.
func (s *Server) lookUntil(ctx context.Context, tabs []*Tab, fresh bool) map[string]looked {
	type one struct {
		id string
		looked
	}
	out, found := map[string]looked{}, make(chan one, len(tabs))
	for _, t := range tabs {
		out[t.Record.ID] = looked{unsure: []string{noTime}}
	}
	if len(tabs) == 0 || ctx.Err() != nil {
		return out
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookWait)
		defer cancel()
		s.lookFurther(ctx, tabs, fresh, func(id string, l looked) { found <- one{id, l} })
	}()
	for range tabs {
		select {
		case o := <-found:
			out[o.id] = o.looked
		case <-ctx.Done():
			return out
		}
	}
	return out
}

// lookFurther is what the processes, conversations and folders of tabs say is
// left, given to found as each is known. One caller looks at a time, and they take turns by the tab, so a long
// list for a window doesn't use up another caller's time.
func (s *Server) lookFurther(ctx context.Context, tabs []*Tab, fresh bool, found func(string, looked)) {
	var procs []process
	var procsErr error
	listed, open, unread := false, map[string][]decisionFile{}, ""
	folders := map[string]folderState{} // two sessions in one folder share a look
	look := func(t *Tab) looked {
		select {
		case s.looking <- struct{}{}:
			defer func() { <-s.looking }()
		case <-ctx.Done():
			return looked{unsure: []string{noTime}}
		}
		r, id, as := t.Record, t.Record.ID, seenAs(t.Record)
		if l, ok := s.lookedAt[id]; ok && !fresh && l.as == as && time.Since(l.at) < lookedFor {
			return l
		}
		if ctx.Err() != nil {
			return looked{unsure: []string{noTime}}
		}
		if !listed {
			for id := range s.didFiles {
				if s.tabs.Get(id) == nil {
					delete(s.didFiles, id)
					delete(s.lookedAt, id)
				}
			}
			procs, procsErr = listProcesses()
			open, unread = s.openDecisions(ctx, decisionsDir())
			listed = true
		}
		var l looked
		own, maybe := openIn(append(open[r.Conversation()], open["tab "+id]...), id)
		if own != "" {
			l.holds = []string{own}
		} else {
			l = s.look1(ctx, t, procs, procsErr, folders)
		}
		l.unsure = append(l.unsure, maybe...)
		if unread != "" {
			l.unsure = append(l.unsure, "a decision's file can't be read: "+unread)
		}
		if ctx.Err() != nil {
			return looked{unsure: []string{noTime}}
		}
		l.at, l.as = time.Now(), as
		s.lookedAt[id] = l
		return l
	}
	for _, t := range tabs {
		found(t.Record.ID, look(t))
	}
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
	case err != nil || !s.reopens(r):
		l.holds = append(l.holds, "its conversation can't be read, so it couldn't be opened again")
		return l
	}
	l.last = d.last
	if d.cleared {
		l.unsure = append(l.unsure, movedOn)
	}
	if d.failed || d.cutShort && claudeState(r) != claude.Done {
		l.holds = append(l.holds, "it stopped part way through")
	}
	switch {
	case d.asks:
		l.holds = append(l.holds, "the last thing it said asks something")
	case d.mayAsk:
		l.unsure = append(l.unsure, "the last thing it said may ask something")
	case d.asked:
		l.unsure = append(l.unsure, "it asked something earlier that nobody typed an answer to")
	}
	if timersLeft(d.timers, began) {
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

// reopens reports whether r, once closed, opens again in its conversation. A
// closed tab doesn't keep where that was, so it's looked for by its id.
func (s *Server) reopens(r store.TabRecord) bool {
	r.Claude = nil
	return resumable(r) && r.ClaudeSession != "" && s.tabs.hasConversation(r)
}

// timer is a call that set or ended a timer or watch.
type timer struct {
	at   time.Time
	name string // the tool's
}

// timersLeft reports whether something of timers may still wake a session
// whose Claude began then, zero for one asleep.
func timersLeft(timers []timer, began time.Time) bool {
	crons, watches := 0, 0
	for _, t := range timers {
		live := !began.IsZero() && t.at.After(began)
		switch {
		case strings.HasPrefix(t.name, "Cron"):
			// Claude can bring these back as it opens a conversation again.
			if time.Since(t.at) >= cronDue {
			} else if t.name == "CronCreate" {
				crons++
			} else {
				crons = max(crons-1, 0)
			}
		case strings.HasSuffix(t.name, "__watch"):
			if live {
				watches++
			}
		case strings.HasSuffix(t.name, "__unwatch"):
			watches = max(watches-1, 0)
		case live && time.Since(t.at) < timerDue:
			return true
		}
	}
	return crons+watches > 0
}

// deeds is what a conversation shows its session did.
type deeds struct {
	first, last time.Time
	cwd         string
	edited      map[string]bool // the files it changed with its edit tools
	timers      []timer
	asks        bool            // the last thing it said ends with a question
	endsAsking  bool            // it ends with the question itself
	mayAsk      bool            // it has one further up, or waits for a word
	asked       bool            // an earlier one did, and only programs have written since
	sat         map[place]bool  // where it was, and the branch that was on
	went        map[string]bool // the folders its commands used git to change
	made        map[string]bool // the branches its commands made
	cleared     bool            // it began with a /clear, so there's a conversation before it
	entries     int
	stashed     bool // it used git stash
	failed      bool // it ends with a request that failed, as at a usage limit
	cutShort    bool // it ends with something the agent hadn't answered
}

// place is a folder a session was in and the branch checked out there then.
type place struct{ cwd, branch string }

// didFile is deeds for one file, as far as it has been read.
type didFile struct {
	next conversation.Cursor
	deeds
}

var (
	// asksIn finds a question in the last paragraph an agent wrote.
	asksIn = onUse("\\?[*_)\"'`]*(\\s|$)")
	// mayAskIn finds a line further up that ends with one, or words that wait
	// for the user.
	mayAskIn = onUse("(?m)\\?[*_)\"'`]*[ \t]*$|(?i:say the word|waiting (for|on) you|your go-ahead|your call\\b|needs? your)")
	// changesGit finds a command that has git change something.
	changesGit = onUse(`\bgit\b[^\n;|&]*\b(commit|merge|rebase|cherry-pick|revert|am|apply|add|stash|switch|checkout|worktree)\b`)
	usesStash  = onUse(`\bgit\b[^\n;|&]*\bstash\b`)
	// goesTo finds the folders a command goes to, or has git work in.
	goesTo = onUse("(?:\\b(cd|pushd)|\\bgit -C|\\bworktree add(?: -[bB] [^\\s;|&]+| -q| --quiet)*)\\s+(?:\"([^\"]+)\"|'([^']+)'|([^\\s\"';|&)]+))")
	// makesBranch finds the branches one makes.
	makesBranch = onUse("\\bgit\\b[^\\n;|&]*\\b(?:switch|checkout|worktree add)\\b[^\\n;|&]*?\\s(?:-q?[bBcC]|--create)\\s+([^\\s;|&)]+)")
	endsAsking  = onUse("\\?[*_)\"'`]*$")
)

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
	out.edited, out.sat, out.went = maps.Clone(all.edited), maps.Clone(all.sat), maps.Clone(all.went)
	out.made, out.timers = maps.Clone(all.made), slices.Clone(all.timers)
	for _, sub := range subs {
		got, err := readDid(ctx, reader, sub.Path, files)
		if err != nil {
			return deeds{}, err
		}
		maps.Copy(out.edited, got.edited)
		maps.Copy(out.sat, got.sat)
		maps.Copy(out.went, got.went)
		maps.Copy(out.made, got.made)
		out.stashed = out.stashed || got.stashed
		out.timers = append(out.timers, got.timers...)
	}
	return out, nil
}

// readDid is didIn for one file. files has what was read of each before.
func readDid(ctx context.Context, reader conversation.Reader, path string, files map[string]*didFile) (*didFile, error) {
	f := files[path]
	if f == nil {
		f = &didFile{deeds: deeds{edited: map[string]bool{}, sat: map[place]bool{}, went: map[string]bool{}, made: map[string]bool{}}}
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
	// InOut starting again forgets that a session was cleared, but the new
	// conversation starts with the command.
	if d.entries++; d.entries <= 20 && e.Role == conversation.RoleUser {
		d.cleared = d.cleared || bytes.Contains(e.Raw, []byte("<command-name>/clear<"))
	}
	if e.Cwd != "" {
		d.sat[place{e.Cwd, e.Branch}] = true
	}
	// Claude Code writes these itself, whatever the session had said before.
	if bytes.Contains(e.Raw, []byte(`"isApiErrorMessage":true`)) && e.Role == conversation.RoleAgent {
		d.failed = true
		return
	}
	for _, p := range e.Parts {
		switch {
		case p.Call != nil:
			d.cutShort = true // until the agent says something after it
			if name := p.Call.Name; p.Call.Kind == conversation.Timer || name == "CronDelete" || strings.HasSuffix(name, "__unwatch") {
				d.timers = append(d.timers, timer{e.Time, name})
			}
			if c := p.Call.Command; p.Call.Kind == conversation.Shell && changesGit().MatchString(c) {
				d.stashed = d.stashed || usesStash().MatchString(c)
				d.follow(c)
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
			// One asked before it went on working is easy to lose sight of.
			d.asked = d.asked || d.endsAsking
			d.endsAsking = endsAsking().MatchString(strings.TrimSpace(p.Text))
			d.failed = false
			d.asks, d.cutShort = asksIn().MatchString(paragraphs[len(paragraphs)-1]), false
			d.mayAsk = mayAskIn().MatchString(p.Text)
		case p.Kind == conversation.Message && p.Origin == conversation.Person:
			d.asks, d.mayAsk, d.endsAsking, d.asked, d.cutShort = false, false, false, false, true
		case p.Kind == conversation.Message && (p.Origin == conversation.InOut || p.Origin == conversation.Session || p.Origin == conversation.TaskNotice):
			// It isn't the user's answer to what was asked.
			d.asks, d.mayAsk, d.endsAsking, d.asked, d.cutShort = false, false, false, d.asked || d.asks || d.mayAsk, true
		}
	}
}

// follow notes the folders command c goes to and the branches it makes.
func (d *deeds) follow(c string) {
	at := d.cwd
	for _, m := range goesTo().FindAllStringSubmatch(c, -1) {
		dir := cmp.Or(m[2], m[3], m[4])
		if strings.ContainsAny(dir, "$`") || strings.HasPrefix(dir, "-") {
			continue
		}
		if rest, ok := strings.CutPrefix(dir, "~"); ok {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(at, dir)
		}
		if m[1] == "cd" || m[1] == "pushd" {
			at = dir
		}
		d.went[dir] = true
	}
	for _, m := range makesBranch().FindAllStringSubmatch(c, -1) {
		if b := strings.Trim(m[1], `"'`); !strings.ContainsAny(b, "$`") {
			d.made[b] = true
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
