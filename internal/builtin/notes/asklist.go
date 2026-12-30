package notes

import (
	"os"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/notes/asks"
	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	"github.com/AaronMachin/inout/internal/spend"
)

// askChosen takes a key on one of the Asks list's rows: Enter goes to an
// open Ask or reopens an earlier one, p keeps or lets go of an open one, x
// closes it. pick is the window's, which waits for the tab: it's told when
// Enter goes nowhere.
func (p *plugin) askChosen(rowID, key, on, pick string) {
	if id, ok := strings.CutPrefix(rowID, "open/"); ok {
		if _, open := p.askOf(id); !open {
			p.wentNowhere(pick)
			return
		}
		switch key {
		case "enter":
			if !p.goToFor(id, pick) {
				p.wentNowhere(pick)
			}
		case "p":
			p.toggleKeep(id)
		case "x":
			if err := p.c.call("tab/close", map[string]string{"tab": id}, nil); err != nil {
				p.log.Printf("closing the Ask in tab %s: %v", id, err)
			}
		}
		return
	}
	if session, ok := strings.CutPrefix(rowID, "earlier/"); ok && key == "enter" && !p.reopen(session, on, pick) {
		p.wentNowhere(pick)
	}
}

// reopen opens the earlier Ask with session as an Ask again, resuming its
// conversation, in the project of tab on, and reports whether the window went
// there. Picked twice, it's open already.
func (p *plugin) reopen(session, on, pick string) bool {
	st := p.store()
	if st == nil {
		return false
	}
	for _, e := range st.Open() {
		if e.Session == session {
			return p.goToFor(e.Tab, pick)
		}
	}
	var a asks.Ask
	found := false
	for _, e := range st.Earlier() {
		if e.Session == session {
			a, found = e, true
			break
		}
	}
	from, ok := p.tab(on)
	if !found || !ok {
		return false
	}
	cwd := a.Cwd
	if info, err := os.Stat(cwd); cwd == "" || err != nil || !info.IsDir() {
		cwd = from.Cwd
	}
	t, ok := p.openAskTab(from, a.Question, map[string]any{"cwd": cwd, "resume": session})
	if !ok {
		return false
	}
	now := clock().Unix()
	if _, err := st.UpdateSession(session, func(a *asks.Ask) {
		a.Tab, a.Open, a.Kept, a.AnsweredAt = t.ID, true, false, now
	}); err != nil {
		p.log.Printf("keeping the Ask in tab %s: %v", t.ID, err)
	}
	went := p.goToFor(t.ID, pick)
	p.refresh()
	return went
}

// wentNowhere tells the window that no tab comes of pick.
func (p *plugin) wentNowhere(pick string) {
	if pick != "" {
		p.goToFor("", pick)
	}
}

// askRows are the Asks list's rows: the open Asks, newest first, each with
// its answer and when it closes; then the earlier ones, newest first. As in
// InOut's notifications list, an Ask with an answer not yet read is new, so
// its whole row is in the text colour, and the rest are muted. note is what
// goes after the list's title, "2 new" while two Asks are unread, as the
// notifications list's title says.
func (p *plugin) askRows(tabs []tab) (rows []row, note string) {
	st := p.store()
	if st == nil {
		return nil, ""
	}
	unread := 0
	state := map[string]string{}
	for _, t := range tabs {
		state[t.ID] = t.State
	}
	hours, now := p.options().AskHours, clock()
	rows = []row{}
	for _, a := range st.Open() {
		r := row{ID: "open/" + a.Tab, Text: oneLine(a.Question)}
		if a.Unread() {
			unread++
			r.New = true
		} else {
			r.Style = "muted"
		}
		var detail []string
		if ans := p.stripOf(a.Tab); ans.text != "" {
			detail = append(detail, ans.text)
		} else if state[a.Tab] == "done" && p.spend.Level() == spend.Low {
			detail = append(detail, spend.Off+", open it to read the answer")
		}
		if a.Kept {
			detail = append(detail, "kept")
		} else if left, ok := asks.TimeLeft(a, state[a.Tab] == "done", hours, now); ok {
			detail = append(detail, "closes in "+asks.FormatLeft(max(left, 0)))
		}
		r.Detail = strings.Join(detail, " · ")
		rows = append(rows, r)
	}
	for _, a := range st.Earlier() {
		if a.Session != "" {
			rows = append(rows, row{ID: "earlier/" + a.Session, Text: oneLine(a.Question), When: a.AskedAt, Style: "muted"})
		}
	}
	if unread > 0 {
		note = strconv.Itoa(unread) + " new"
	}
	return rows[:min(len(rows), maxRows)], note
}

func oneLine(s string) string { return strings.Join(strings.Fields(notesfile.Clean(s)), " ") }
