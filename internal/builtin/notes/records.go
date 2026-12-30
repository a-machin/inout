package notes

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/conversation"
	"github.com/AaronMachin/inout/internal/readers"
	"github.com/AaronMachin/inout/internal/spend"
)

// settle is how long after a turn the record's run starts: Stop can come
// before the last reply is in the transcript. Swapped by tests.
var settle = time.Second

// refreshing is the strip's line while a refresh asked for by hand runs, as
// InOut's own "Reading the forum…" is while it reads.
const refreshing = "Refreshing Claude's record…"

// maxLook is the most characters a flag's line has, as the floatterm's.
const maxLook = 200

// labels are the tab's label and its style for each mark Claude gives it.
// "none" clears it; a mark that isn't here leaves the label as it is.
var labels = map[string][2]string{
	"done":    {"done", "done"},
	"review":  {"review", "accent"},
	"blocked": {"blocked", "needs-you"},
	"parked":  {"parked", "muted"},
	"none":    {"", ""},
}

// session is where a tab's Claude keeps its transcript, and its folder, as
// its last hook said.
type session struct{ transcript, cwd string }

// turn counts the turns of a tab's Claude that the user began, and says whether
// they've sent a prompt since the last one ended.
type turn struct {
	n        int
	prompted bool
}

// flagged is a line a tab was flagged with, and the turn it was for.
type flagged struct {
	line string
	turn int
}

// notUsers starts a prompt that isn't the user's: a background task or another
// session reporting back. Text an agent typed into the tab can't be told from
// theirs.
var notUsers = regexp.MustCompile(`^(<(task-notification|cross-session-message|agent-message|teammate-message|system-reminder)[\s>]|Another Claude session sent a message)`)

// prompted is a prompt sent to a tab's Claude. One of the user's makes the next
// turn to end a new one, so that a question asked again in it flags again. Only
// once it has ended: until then a record is still of the turn before.
func (p *plugin) prompted(tab, prompt string) {
	own := strings.TrimSpace(prompt)
	if tab == "" || own == "" || conversation.FromInOut(own) || notUsers.MatchString(own) {
		return
	}
	p.recMu.Lock()
	defer p.recMu.Unlock()
	if p.turns == nil {
		p.turns = map[string]turn{}
	}
	p.turns[tab] = turn{p.turns[tab].n, true}
}

// startRecords sets up the record's runs, which end when ctx does.
func (p *plugin) startRecords(ctx context.Context) {
	p.ctx = ctx
	p.sched = record.NewScheduler(settle, p.update)
	p.sched.MayWrite = p.mayWrite
	p.spend = spend.New(spend.High)
}

// setTokenUse takes the token use setting. On low the runs the user didn't ask
// for go: one waiting never starts, and one going is killed, its reply unread.
// Back on high each session gets its next after its next turn, so they never
// all come at once.
func (p *plugin) setTokenUse(l spend.Level) {
	p.spend.Set(l)
	if p.spend.Level() == spend.Low {
		p.sched.DropUnasked()
		p.recMu.Lock()
		ids := slices.Collect(maps.Keys(p.refreshing))
		p.recMu.Unlock()
		for _, id := range ids {
			if !p.sched.Running(id) { // or its own end says so
				p.doneRefreshing(id) // what was dropped may be all it waited for
			}
		}
	}
}

// endWait is the longest the built-in waits, as it ends, for a killed run.
const endWait = 2 * time.Second

// endRecords ends the record's runs: none starts, and claude is killed and
// waited for, up to endWait.
func (p *plugin) endRecords() {
	p.stop()
	p.recMu.Lock()
	p.ending = true
	if p.running == 0 {
		p.recMu.Unlock()
		return
	}
	p.ended = make(chan struct{})
	ended := p.ended
	p.recMu.Unlock()
	select {
	case <-ended:
	case <-time.After(endWait):
	}
}

// heard takes a hook of a tab's Claude: where its transcript is, and after
// a turn (stop) an update of its record when the record is on, or its
// answer card when it's an Ask. A Claude in
// the tab's floating terminal is left out, so a quick question there never
// rewrites the tab's record.
func (p *plugin) heard(tab, transcript, cwd, float string, stop bool) {
	if float != "" || tab == "" || transcript == "" {
		return
	}
	p.recMu.Lock()
	if p.sessions == nil {
		p.sessions = map[string]session{}
	}
	p.sessions[tab] = session{transcript, cwd}
	if t := p.turns[tab]; stop && t.prompted {
		p.turns[tab] = turn{t.n + 1, false}
	}
	n := p.turns[tab].n
	p.recMu.Unlock()
	// The setting covers ordinary tabs' records; an Ask always gets its
	// answer card.
	if !stop || (!p.options().Record && p.kindOf(tab) != record.KindAsk) {
		return
	}
	if p.spend.Level() == spend.Low {
		p.askedAloud(tab, transcript, n)
		return
	}
	if j, ok := p.job(tab, transcript, cwd); ok {
		p.sched.Stop(j)
	}
}

// askedAloud flags the tab when Claude's reply ends in a question, once the
// reply is in the transcript. It's what's left on low of a record's flag, as
// it takes no model: a question further up isn't seen.
func (p *plugin) askedAloud(tab, transcript string, turn int) {
	time.AfterFunc(settle, func() {
		if p.ctx.Err() != nil || p.spend.Level() != spend.Low {
			return
		}
		line, err := record.LastQuestion(reader(), transcript)
		if err != nil {
			p.log.Printf("looking for a question in tab %s: %v", tab, err)
			return
		}
		p.flag(tab, line, turn)
	})
}

// refreshRecord runs an update of the tab's record now, showing so in the
// strip until it's done. A tab whose Claude's transcript can't be found has
// nothing to update it from, and the strip says so. Asked for again before
// it's done, nothing more runs.
func (p *plugin) refreshRecord(id string) {
	p.recMu.Lock()
	s, ok := p.sessions[id]
	going := p.refreshing[id]
	p.recMu.Unlock()
	if going {
		return
	}
	if !ok {
		t, found := p.tab(id)
		if !found {
			return
		}
		if t.Kind == "agent" { // any but Claude
			p.say(id, "Only Claude sessions have a record")
			return
		}
		s = session{transcriptOf(t.Session), t.Cwd}
	}
	if s.transcript == "" {
		p.say(id, "No Claude session to read here yet")
		return
	}
	j, ok := p.job(id, s.transcript, s.cwd)
	if !ok {
		return
	}
	j.Asked = true
	// The line goes on first, then the run is queued and marked as the
	// refresh's under one hold of recMu, so a run ending meanwhile can't
	// clear the line ahead of it (doneRefreshing reads Pending under it).
	p.decorate(id, "strip", refreshing, "muted")
	if beforeRefresh != nil {
		beforeRefresh()
	}
	p.recMu.Lock()
	if p.refreshing == nil {
		p.refreshing = map[string]bool{}
	}
	p.refreshing[id] = true
	p.sched.Now(j)
	p.recMu.Unlock()
}

// beforeRefresh, when set, runs between a refresh showing its line and its
// run being queued. Set by tests to put a turn's run ending in that gap.
var beforeRefresh func()

// job is an update of the tab's record, giving the tab a note if it has
// none.
func (p *plugin) job(id, transcript, cwd string) (record.Job, bool) {
	path, ok := p.notesPath(id)
	if !ok {
		return record.Job{}, false
	}
	p.recMu.Lock()
	turn := p.turns[id].n
	p.recMu.Unlock()
	o := p.options()
	return record.Job{Turn: turn, Kind: p.kindOf(id), Tab: id, NotePath: path, Reader: reader(), Transcript: transcript,
		Cwd: cwd, Model: o.Model, Claude: o.Claude}, true
}

// kindOf is which record the tab's runs write: an Ask's answer card, or a
// tab's dossier.
func (p *plugin) kindOf(id string) record.Kind {
	if _, ok := p.askOf(id); ok {
		return record.KindAsk
	}
	return record.KindDossier
}

// update is one run of the record, on the scheduler's goroutine: written,
// the tab's label, its flag and the picker follow it. A failure is only
// logged, unless the user asked for the run: then the strip says so. No turn in
// the transcript, or shutting down, isn't one.
func (p *plugin) update(j record.Job) error {
	p.recMu.Lock()
	if p.ending {
		p.recMu.Unlock()
		return p.ctx.Err()
	}
	p.running++
	p.recMu.Unlock()
	defer func() {
		p.recMu.Lock()
		p.running--
		if p.running == 0 && p.ended != nil {
			close(p.ended)
			p.ended = nil
		}
		p.recMu.Unlock()
	}()
	leave := p.spend.Start
	if j.Asked {
		leave = p.spend.Asked
	}
	var v any
	var wrote bool
	permit, err := leave(p.ctx, j.Use())
	if err == nil {
		defer permit.Done()
		j.Permit = permit
		v, wrote, err = p.sched.Update(j)
	}
	switch {
	case err == nil, errors.Is(err, record.ErrNoTurn), errors.Is(err, spend.ErrLow), p.ctx.Err() != nil:
	default:
		p.log.Printf("updating tab %s's record: %v", j.Tab, err)
	}
	if wrote {
		p.after(j.Tab, v, j.Turn)
	}
	p.doneRefreshing(j.Tab)
	if j.Asked && err != nil && p.ctx.Err() == nil { // whoever asked is waiting for it
		if errors.Is(err, record.ErrNoTurn) {
			p.say(j.Tab, "Nothing to summarise yet: this session hasn't been asked anything")
		} else {
			p.say(j.Tab, "The summary wasn't written: "+err.Error())
		}
	}
	return err
}

// mayWrite says whether the run may write the record: its tab is still open
// and still has its note.
func (p *plugin) mayWrite(j record.Job) bool {
	t, ok := p.tab(j.Tab)
	ok = ok && t.Note != "" && filepath.Base(j.NotePath) == t.Note+".md"
	if !ok {
		p.doneRefreshing(j.Tab) // nothing more runs
	}
	return ok
}

// doneRefreshing takes the strip's line off the tab once no update of it is
// left to run.
func (p *plugin) doneRefreshing(id string) {
	p.recMu.Lock()
	done := p.refreshing[id] && !p.sched.Pending(id)
	if done {
		delete(p.refreshing, id)
	}
	p.recMu.Unlock()
	if done {
		a := p.stripOf(id) // an Ask's answer comes back
		p.decorate(id, "strip", a.text, a.style)
	}
}

// after shows a record just written: the tab's label, the purple flag with
// Claude's line for A when Claude should have flagged and didn't, and the
// picker and badges again.
func (p *plugin) after(id string, v any, turn int) {
	var mark, forYou string
	switch r := v.(type) {
	case *record.Dossier:
		mark, forYou = r.Mark, r.ForYou
	case *record.AskCard:
		mark, forYou = r.Mark, r.ForYou
		p.showAnswer(id, r.Answer)
	}
	p.label(id, mark)
	p.flag(id, forYou, turn)
	p.refresh()
}

// label puts the mark's label on the tab.
func (p *plugin) label(id, mark string) {
	if l, ok := labels[strings.TrimSpace(mark)]; ok {
		p.decorate(id, "tab.label", l[0], l[1])
	}
}

// flag lights the tab up with line, unless it's empty, the tab is lit up
// already (Claude flagged it itself), it's the line last flagged for the tab and
// the user hasn't begun a turn since, or a later turn has flagged: this one's
// record was slow.
func (p *plugin) flag(id, line string, turn int) {
	line = cleanLook(line)
	if line == "" {
		return
	}
	t, ok := p.tab(id)
	if !ok || t.Look != "" {
		return
	}
	p.recMu.Lock()
	now := flagged{line, turn}
	last := p.flagged[id]
	same := last == now || turn < last.turn
	if !same {
		if p.flagged == nil {
			p.flagged = map[string]flagged{}
		}
		p.flagged[id] = now
	}
	p.recMu.Unlock()
	if same {
		return
	}
	if err := p.c.call("tab/flag", map[string]string{"tab": id, "text": line}, nil); err != nil {
		p.log.Printf("flagging tab %s: %v", id, err)
	}
}

var lookBreaks = regexp.MustCompile(`[\t\n\v\f\r ]*\n[\t\n\v\f\r ]*`)

// cleanLook is a flag's line as the floatterm's: trimmed, on one line, and
// cut to maxLook characters with "…". One with nothing in it but quotes is
// none: told to answer "" for nothing, the model sometimes gives the quotes.
func cleanLook(line string) string {
	line = lookBreaks.ReplaceAllString(strings.Trim(line, "\t\n\v\f\r "), " ")
	if strings.Trim(line, "\"'“”` ") == "" {
		return ""
	}
	if r := []rune(line); len(r) > maxLook {
		line = string(r[:maxLook-1]) + "…"
	}
	return line
}

// forgetTab drops what's kept of a closed tab: an update still to start,
// the line last flagged, its transcript.
func (p *plugin) forgetTab(id string) {
	p.sched.Forget(id)
	p.recMu.Lock()
	delete(p.sessions, id)
	delete(p.turns, id)
	delete(p.flagged, id)
	delete(p.refreshing, id)
	p.recMu.Unlock()
}

// putLabelsBack puts each open tab's label back from its record, as InOut
// starts. A record that can't be read gives no label.
func (p *plugin) putLabelsBack(tabs []tab) {
	for _, t := range tabs {
		if t.Project == "" || t.Note == "" {
			continue
		}
		mark := notesfile.Mark(filepath.Join(notesDir(t.Project), t.Note+".md"))
		if l, ok := labels[mark]; ok && l[0] != "" {
			p.decorate(t.ID, "tab.label", l[0], l[1])
		}
	}
}

// reader reads the conversations of the tabs' agent.
func reader() conversation.Reader {
	home, _ := os.UserHomeDir() // with none there are none to find
	return readers.Claude(home)
}

// transcriptOf is the file session's conversation is kept in, or "" when
// there's none.
func transcriptOf(session string) string {
	found, err := reader().Find(session, "")
	if err != nil {
		return ""
	}
	return found.Path
}
