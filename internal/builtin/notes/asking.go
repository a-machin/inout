package notes

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/asks"
	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
)

// askTick is how often Asks whose time is up are closed. Swapped by tests.
var askTick = 30 * time.Second

// askList is the Asks list's id.
const askList = "notes.asks"

// askGroup is the group an Ask's tab is labelled with.
const askGroup = "Quick questions"

// askTicked is the notification handle is given when it's time to close
// the Asks whose time is up. Its name has a space, so no method of InOut's
// can have it.
const askTicked = "notes ask tick"

// maxName is how many characters of its question an Ask's tab is named.
const maxName = 30

// answer is an Ask's one-line answer, as the strip shows it.
type answer struct{ text, style string }

// verdicts are the strip's colour for each word an answer starts with, as
// the answer card colours them.
var verdicts = map[string]string{"Yes": "done", "No": "needs-you", "Here": "accent"}

var verdictWord = regexp.MustCompile(`^(Yes|No|Here):`)

// answerOf is the strip's line for an answer card's answer.
func answerOf(text string) answer {
	text = strings.Join(strings.Fields(notesfile.Clean(text)), " ")
	style := ""
	if m := verdictWord.FindStringSubmatch(text); m != nil {
		style = verdicts[m[1]]
	}
	return answer{text, style}
}

// startAsks opens the Asks' store in the data folder, reads in the
// floatterm's once, marks the Asks whose tabs closed while the built-in
// wasn't running as earlier ones, and starts the follow-ups' socket and the
// closing check. tabs are the tabs open now, or nil if they couldn't be
// read.
func (p *plugin) startAsks(tabs []tab, read bool) {
	p.mu.Lock()
	data := p.dataDir
	p.mu.Unlock()
	path := ""
	if data != "" {
		path = filepath.Join(data, "asks.json")
	}
	st, err := asks.Open(path)
	if err != nil {
		p.log.Printf("reading the Asks: %v", err)
		st, _ = asks.Open("") // kept in memory, so the file isn't overwritten
	}
	if err := asks.Import(st, p.options().FloattermAsks); err != nil {
		p.log.Printf("reading the floatterm's Asks: %v", err)
	}
	away := map[string]bool{}
	if read {
		for _, a := range st.Open() {
			if !hasTab(tabs, a.Tab) {
				away[a.Tab] = true
				st.Update(a.Tab, func(a *asks.Ask) { a.Open = false })
			}
		}
	}
	p.askMu.Lock()
	p.asks, p.away = st, away
	p.askMu.Unlock()
	go p.tickAsks(askTick)
}

// cameBack is a tab opening. InOut starts its plugins while it's still
// bringing tabs back, so one that wasn't there at the start gets its label
// and its Ask now.
func (p *plugin) cameBack(t tab) {
	p.askMu.Lock()
	st, away := p.asks, p.away[t.ID]
	delete(p.away, t.ID)
	p.askMu.Unlock()
	if away {
		st.Reopen(t.ID)
	}
	p.putLabelsBack([]tab{t})
	p.putAnswersBack([]tab{t})
}

func hasTab(tabs []tab, id string) bool {
	for _, t := range tabs {
		if t.ID == id {
			return true
		}
	}
	return false
}

// store is the Asks' store, nil before the built-in has started.
func (p *plugin) store() *asks.Store {
	p.askMu.Lock()
	defer p.askMu.Unlock()
	return p.asks
}

// askOf is the open Ask in tab id.
func (p *plugin) askOf(id string) (asks.Ask, bool) {
	st := p.store()
	if st == nil {
		return asks.Ask{}, false
	}
	return st.ByTab(id)
}

// updateAsk changes the open Ask in tab id with f, and says whether there
// was one.
func (p *plugin) updateAsk(id string, f func(*asks.Ask)) bool {
	st := p.store()
	if st == nil {
		return false
	}
	ok, err := st.Update(id, f)
	if err != nil {
		p.log.Printf("keeping the Ask in tab %s: %v", id, err)
	}
	return ok
}

// tickAsks has the Asks whose time is up closed every interval, through the
// notification queue so it's one at a time with everything else, until the
// built-in ends.
func (p *plugin) tickAsks(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-t.C:
			p.c.jobs.push(job{method: askTicked})
		}
	}
}

// askQuestion asks for a question in InOut's text field, to open an Ask
// with from tab id.
func (p *plugin) askQuestion(id string) {
	var out struct {
		Input string `json:"input"`
	}
	if err := p.c.call("input/show", map[string]string{"tab": id, "title": "Ask a quick question", "text": "", "command": "notes.ask"}, &out); err != nil {
		p.log.Printf("asking for a question on tab %s: %v", id, err)
		return
	}
	p.waitMu.Lock()
	if p.questions == nil {
		p.questions = map[string]bool{}
	}
	p.questions[out.Input] = true
	p.waitMu.Unlock()
}

// questionAnswered says whether input was a question's text field, and
// opens the Ask when it was answered.
func (p *plugin) questionAnswered(input, id, text, pick string, cancelled bool) bool {
	p.waitMu.Lock()
	question := p.questions[input]
	delete(p.questions, input)
	p.waitMu.Unlock()
	if !question {
		return false
	}
	if text = strings.TrimSpace(text); !cancelled && text != "" {
		p.openAsk(id, text, pick)
	} else {
		p.wentNowhere(pick)
	}
	return true
}

// openAsk opens an Ask for question from tab id: a Claude tab in the tab's
// folder, first among its project's tabs, and takes the window there. pick is
// the window's, which waits for it: it's told when there's none.
func (p *plugin) openAsk(id, question, pick string) {
	from, ok := p.tab(id)
	if !ok {
		p.wentNowhere(pick)
		return
	}
	now := clock().Unix()
	tab, ok := p.openAskTab(from, question, map[string]any{"cwd": from.Cwd, "prompt": question})
	if !ok {
		p.wentNowhere(pick)
		return
	}
	st := p.store()
	if st != nil {
		if err := st.Add(asks.Ask{Tab: tab.ID, Session: tab.Session, Question: question, Cwd: from.Cwd,
			AskedAt: now, AnsweredAt: now, Open: true}); err != nil {
			p.log.Printf("keeping the Ask in tab %s: %v", tab.ID, err)
		}
	}
	if !p.goToFor(tab.ID, pick) {
		p.wentNowhere(pick)
	}
	p.refresh()
}

// openAskTab opens a Claude tab for an Ask, with the Ask's system prompt
// and opened from tab from, with params (its folder, and its prompt or
// session), first among its project's tabs.
func (p *plugin) openAskTab(from tab, question string, params map[string]any) (tab, bool) {
	tabs, _ := p.tabs()
	projects, decisions := claudeDirs()
	var self *asks.Tab
	list := p.promptTabs(tabs)
	for i := range list {
		if list[i].ID == from.ID {
			self = &list[i]
		}
	}
	dirs := []string{projects}
	if decisions != "" {
		dirs = append(dirs, decisions)
	}
	params["kind"] = "claude"
	params["name"] = nameOf(question)
	params["claude"] = map[string]any{"appendSystemPrompt": asks.Prompt(question, self, list, projects, decisions), "addDirs": dirs}
	params["group"] = askGroup
	params["after"] = from.ID
	params["first"] = true
	var out struct {
		Tab string `json:"tab"`
	}
	if err := p.c.call("tab/open", params, &out); err != nil {
		p.log.Printf("opening an Ask: %v", err)
		p.say(from.ID, couldntOpen)
		return tab{}, false
	}
	if err := p.c.call("tab/update", map[string]any{"tab": out.Tab, "position": 1}, nil); err != nil {
		p.log.Printf("putting the Ask in tab %s first: %v", out.Tab, err)
	}
	if t, ok := p.tab(out.Tab); ok {
		return t, true
	}
	// Open but not read: kept without its session, which its first turn
	// gives it.
	return tab{ID: out.Tab}, true
}

// couldntOpen is the strip's line when an Ask's tab couldn't be opened.
const couldntOpen = "Couldn't open the quick question"

// goTo takes the window to tab id.
func (p *plugin) goTo(id string) { p.goToFor(id, "") }

// goToFor is goTo for a row picked in a list or a question asked, pick being
// the ask that came with it: what's typed there meanwhile is for the tab. It
// reports whether the window went.
func (p *plugin) goToFor(id, pick string) bool {
	params := map[string]string{"tab": id}
	if pick != "" {
		params["ask"] = pick
	}
	if err := p.c.call("tab/goto", params, nil); err != nil {
		p.log.Printf("going to tab %s: %v", id, err)
		return false
	}
	return true
}

// claudeDirs are where Claude Code keeps every session's transcript, and
// where the decisions are kept, or "" when there's no such folder.
func claudeDirs() (projects, decisions string) {
	home, _ := os.UserHomeDir()
	projects = filepath.Join(home, ".claude", "projects")
	decisions = filepath.Join(home, ".claude", "decisions")
	if info, err := os.Stat(decisions); err != nil || !info.IsDir() {
		decisions = ""
	}
	return projects, decisions
}

// nameOf is an Ask's tab's name: the first characters of its question.
func nameOf(question string) string {
	// Before it's cut: part of a key isn't seen to be one.
	r := []rune(strings.Join(strings.Fields(record.Redact(question)), " "))
	return string(r[:min(len(r), maxName)])
}

// promptTabs are the tabs as an Ask's system prompt lists them, each Claude
// tab with its record's title and summary and its transcript.
func (p *plugin) promptTabs(tabs []tab) []asks.Tab {
	out := make([]asks.Tab, 0, len(tabs))
	for _, t := range tabs {
		_, ask := p.askOf(t.ID)
		pt := asks.Tab{ID: t.ID, Number: t.Number, Ask: ask, Name: t.Name, Cwd: t.Cwd}
		if t.Kind == "claude" {
			if t.Project != "" && t.Note != "" {
				if r, ok := notesfile.ReadRecord(filepath.Join(p.notesDir(t.Project), t.Note+".md")); ok {
					if r.Ask {
						pt.Title = r.Card.Title
					} else {
						pt.Title, pt.Summary = r.Dossier.Title, r.Dossier.Summary
					}
				}
			}
			p.recMu.Lock()
			pt.Transcript = p.sessions[t.ID].transcript
			p.recMu.Unlock()
			if pt.Transcript == "" {
				pt.Transcript = transcriptOf(t.Session)
			}
		}
		out = append(out, pt)
	}
	return out
}

// replied takes a turn of an Ask's Claude ending: it has answered now, and
// it's unread unless a window is on it.
func (p *plugin) replied(id, session string) {
	if _, ok := p.askOf(id); !ok {
		return // not an Ask: nothing to ask InOut about
	}
	t, ok := p.tab(id)
	if !ok {
		return
	}
	now := clock().Unix()
	if !p.updateAsk(id, func(a *asks.Ask) {
		a.RepliedAt, a.AnsweredAt = now, now
		if session != "" {
			a.Session = session
		}
		if t.Shown {
			a.SeenAt = now
		}
	}) {
		return
	}
	p.refresh()
}

// focused takes a window going to tab id: an Ask there has been read.
func (p *plugin) focused(id string) {
	p.askMu.Lock()
	p.lastFocus = id
	p.askMu.Unlock()
	a, ok := p.askOf(id)
	if !ok || !a.Unread() {
		return
	}
	now := clock().Unix()
	p.updateAsk(id, func(a *asks.Ask) { a.SeenAt = max(now, a.RepliedAt) })
	p.refresh()
}

// closed takes tab id closing: an Ask in it is an earlier one now.
func (p *plugin) closed(id string) {
	p.askMu.Lock()
	delete(p.answers, id)
	p.askMu.Unlock()
	p.updateAsk(id, func(a *asks.Ask) { a.Open = false })
}

// toggleKeep keeps the Ask in tab id from closing, or lets it close again,
// hours from now, and says which in the strip.
func (p *plugin) toggleKeep(id string) {
	var kept bool
	now := clock().Unix()
	if !p.updateAsk(id, func(a *asks.Ask) {
		if a.Kept {
			a.Kept, a.AnsweredAt = false, now
		} else {
			a.Kept = true
		}
		kept = a.Kept
	}) {
		return
	}
	if kept {
		p.say(id, "Keeping this quick question open")
	} else {
		p.say(id, "This quick question closes in "+asks.FormatLeft(time.Duration(p.options().AskHours)*time.Hour))
	}
	p.refresh()
}

// closeDue closes the Asks whose time is up, except one a window is on or
// was last on, one whose Claude isn't done (working, waiting on A, or not
// yet heard from), and kept ones. As on the card and in the floatterm, an
// Ask counts down only once its Claude is done.
func (p *plugin) closeDue() {
	st := p.store()
	if st == nil {
		return
	}
	tabs, ok := p.tabs()
	if !ok {
		return
	}
	p.askMu.Lock()
	last := p.lastFocus
	p.askMu.Unlock()
	hours, now := p.options().AskHours, clock()
	for _, a := range st.Open() {
		for _, t := range tabs {
			if t.ID != a.Tab || t.Shown || t.ID == last {
				continue
			}
			if left, ok := asks.TimeLeft(a, t.State == "done", hours, now); ok && left <= 0 {
				if err := p.c.call("tab/close", map[string]string{"tab": t.ID}, nil); err != nil {
					p.log.Printf("closing the Ask in tab %s: %v", t.ID, err)
				}
			}
		}
	}
}

// showAnswer puts an Ask's answer in its strip, unless the strip is showing
// that its record is refreshing.
func (p *plugin) showAnswer(id, text string) {
	a := answerOf(text)
	p.askMu.Lock()
	if p.answers == nil {
		p.answers = map[string]answer{}
	}
	p.answers[id] = a
	p.askMu.Unlock()
	p.recMu.Lock()
	refreshing := p.refreshing[id]
	p.recMu.Unlock()
	if !refreshing {
		p.decorate(id, "strip", a.text, a.style)
	}
}

// stripOf is what the tab's strip shows when nothing else is: an Ask's
// answer, or nothing.
func (p *plugin) stripOf(id string) answer {
	p.askMu.Lock()
	defer p.askMu.Unlock()
	return p.answers[id]
}

// putAnswersBack puts each open Ask's answer back in its strip, from its
// record, as InOut starts.
func (p *plugin) putAnswersBack(tabs []tab) {
	for _, t := range tabs {
		if _, ok := p.askOf(t.ID); !ok || t.Project == "" || t.Note == "" {
			continue
		}
		if r, ok := notesfile.ReadRecord(filepath.Join(p.notesDir(t.Project), t.Note+".md")); ok && r.Ask && r.Card.Answer != "" {
			p.showAnswer(t.ID, r.Card.Answer)
		}
	}
}

// unread says whether tab id is an open Ask with an answer not yet read.
func (p *plugin) unread(id string) bool {
	a, ok := p.askOf(id)
	return ok && a.Unread()
}
