package decisions

import (
	"bufio"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// Answering a session that has no tab open: its conversation is
// opened again in a new tab with `claude --resume`, and the answers go to
// it once it has started. A resume can give the conversation a new session
// id, so they aren't queued for the old one: the tab is remembered with
// them, and once it starts they go to whichever session it has. One tab per
// session, however many decisions are sent to it.

// reopening is a session being opened again in a new tab, and what waits
// for it to start.
type reopening struct {
	session string // the session as the decisions had it
	tab     string // "" while tab/open is on its way
	first   string // the id of the first decision, which notices name it by
	window  string // where it was asked for, for its notices
	items   []reopenItem
	claimed []string // what this holds in panes.sending
	holds   []string // the holds (u's) whose sends wait on it
}

type reopenItem struct{ dir, id string }

// toSend is a decision to send and the store folder it is in.
type toSend struct {
	dir string
	d   *store.Decision
}

// claimReady claims every ready answer and overrule of session that isn't
// already on its way, as s sends them.
func (h *panes) claimReady(session string) (ready []toSend, claimed []string) {
	h.locked(func() {
		for _, l := range h.sessionReady(session) {
			dir := filepath.Join(h.deps.root, l.Repo)
			if !h.claim(dir, l.Decision.ID) {
				continue
			}
			claimed = append(claimed, dir+"/"+l.Decision.ID)
			ready = append(ready, toSend{dir, l.Decision})
		}
	})
	return ready, claimed
}

// split is ready as Send takes it: answers, then overrules.
func split(ready []toSend) (answered, overruled []*store.Decision) {
	for _, x := range ready {
		if x.d.Overruled {
			overruled = append(overruled, x.d)
		} else {
			answered = append(answered, x.d)
		}
	}
	return answered, overruled
}

// isReopening is whether session is being opened again in a new tab, which
// it is sent to rather than any tab InOut lists for it meanwhile.
func (h *panes) isReopening(session string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reopens[session] != nil
}

// waitAs is how a notice says n answers stay ready to send.
func waitAs(n int) string {
	if n == 1 {
		return "It waits as a ready answer."
	}
	return "They wait as ready answers."
}

func theAnswers(n int) string {
	if n == 1 {
		return "The answer goes"
	}
	return "The " + strconv.Itoa(n) + " answers go"
}

// reopen sends decisions (already claimed) to a session with no tab open:
// they join its reopening when there is one, otherwise a tab is opened to
// resume it. lead starts every notice ("Overruled d3. " for an overrule).
// hold is the decisions tab's hold sending them, "" for none: if the reopening
// fails later it is forgotten as fired. False is a session that can't be
// reopened, its decisions let go.
func (h *panes) reopen(window, lead, session string, ds []toSend, claimed []string, hold string) bool {
	for {
		if h.joinReopen(window, lead, session, ds, claimed, hold) {
			return true
		}
		// The conversation's folder is looked for before anything is said,
		// so a session that can't be reopened is never announced as
		// opening.
		cwd, err := transcriptCwd(h.deps.projects, session)
		why := "its conversation isn't on this machine"
		if err == nil {
			if fi, serr := os.Stat(cwd); serr != nil || !fi.IsDir() {
				why, err = "its folder "+cwd+" no longer exists", os.ErrNotExist
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Printf("panes: %v", err)
		}
		if err != nil {
			h.release(claimed)
			h.Notice(window, lead+ds[0].d.ID+"'s session can't be reopened: "+why+". "+waitAs(len(ds)))
			return false
		}
		h.mu.Lock()
		if h.reopens[session] != nil {
			// Another action opened it meanwhile: join that one, or, if its
			// tab has started since, start again.
			h.mu.Unlock()
			continue
		}
		r := &reopening{session: session, first: ds[0].d.ID, window: window}
		for _, x := range ds {
			r.items = append(r.items, reopenItem{dir: x.dir, id: x.d.ID})
		}
		r.claimed = claimed
		if hold != "" {
			r.holds = []string{hold}
		}
		h.reopens[session] = r
		h.mu.Unlock()
		h.Notice(window, lead+"Opening "+r.first+"'s session in a new tab. "+theAnswers(len(ds))+" to it when it starts.")
		go h.openTab(r, ds[0], cwd)
		return true
	}
}

// joinReopen adds decisions to the reopening of session, when there is
// one, and says so.
func (h *panes) joinReopen(window, lead, session string, ds []toSend, claimed []string, hold string) bool {
	h.mu.Lock()
	r := h.reopens[session]
	if r == nil {
		h.mu.Unlock()
		return false
	}
	for _, x := range ds {
		r.items = append(r.items, reopenItem{dir: x.dir, id: x.d.ID})
	}
	r.claimed = append(r.claimed, claimed...)
	if hold != "" {
		r.holds = append(r.holds, hold)
	}
	h.mu.Unlock()
	if lead != "" {
		h.Notice(window, lead+"It goes to "+r.first+"'s session when its new tab starts.")
	} else {
		h.Notice(window, theAnswers(len(ds))+" to "+r.first+"'s session when its new tab starts.")
	}
	return true
}

// openTab opens the tab a reopening resumes its session in, in cwd, the
// folder its conversation was in, named after it and in its decision's
// project.
func (h *panes) openTab(r *reopening, first toSend, cwd string) {
	name := tools.SessionTitle(first.dir, r.session)
	if name == "" {
		name = "Decisions: " + first.d.Title
	}
	params := map[string]any{"kind": "claude", "resume": r.session, "cwd": cwd, "name": name}
	if first.d.Project != "" {
		params["group"] = first.d.Project
	}
	var res struct {
		Tab string `json:"tab"`
	}
	if err := h.host.Call("tab/open", params, &res); err != nil || res.Tab == "" {
		if err == nil {
			err = errors.New("InOut gave no tab")
		}
		h.dropReopen(r, "Couldn't open a tab for "+r.first+"'s session: "+err.Error()+". ")
		return
	}
	h.mu.Lock()
	r.tab = res.Tab
	// The tab may have started, or closed, before the answer was read.
	session, started := h.started[res.Tab]
	closed := h.gone[res.Tab]
	if started || closed {
		delete(h.reopens, r.session)
	}
	h.pruneStarted()
	h.mu.Unlock()
	switch {
	case closed:
		h.closedEarly(r)
	case started:
		h.deliverReopened(r, session)
	}
}

// dropReopen forgets a reopening before its tab started: what it held is
// free to send again. The notice is why, then how many wait.
func (h *panes) dropReopen(r *reopening, why string) {
	h.mu.Lock()
	if h.reopens[r.session] == r {
		delete(h.reopens, r.session)
	}
	h.pruneStarted()
	h.mu.Unlock()
	// Once it is out of reopens nothing more joins it.
	h.release(r.claimed)
	h.forgetFired(r.holds)
	h.Notice(r.window, why+waitAs(len(r.items)))
	h.changed()
}

// pruneStarted forgets the tabs that started or closed while a tab/open
// was on its way, once none is. Called with h.mu held.
func (h *panes) pruneStarted() {
	for _, r := range h.reopens {
		if r.tab == "" {
			return
		}
	}
	clear(h.started)
	clear(h.gone)
}

// SessionStarted is claude/sessionStart, after delivery has carried the
// decisions of a resumed conversation over: a tab opened to reopen a
// session sends what waits for it to the session it started with. It
// sends from a goroutine, as it is called from the read loop.
func (h *panes) SessionStarted(tab, session string) {
	if session == "" {
		return
	}
	h.startedOn(tab, session)
	h.mu.Lock()
	var r *reopening
	opening := false
	for _, x := range h.reopens {
		switch {
		case x.tab == tab:
			r = x
		case x.tab == "":
			opening = true
		}
	}
	if r != nil {
		delete(h.reopens, r.session)
	} else if opening {
		h.started[tab] = session
	}
	h.mu.Unlock()
	if r != nil {
		go h.deliverReopened(r, session)
	}
}

// TabClosed is tab/closed: a reopening whose tab closed before it started
// is forgotten, and its decisions wait as ready answers again.
func (h *panes) TabClosed(tab string) {
	h.mu.Lock()
	delete(h.started, tab)
	delete(h.starts, tab)
	var r *reopening
	opening := false
	for _, x := range h.reopens {
		switch {
		case x.tab == tab:
			r = x
		case x.tab == "":
			opening = true
		}
	}
	if r != nil {
		delete(h.reopens, r.session)
	} else if opening {
		h.gone[tab] = true
	}
	h.mu.Unlock()
	if r != nil {
		h.closedEarly(r)
	}
}

// closedEarly is a reopening whose tab closed before it started.
func (h *panes) closedEarly(r *reopening) {
	h.release(r.claimed)
	h.forgetFired(r.holds)
	h.Notice(r.window, r.first+"'s new tab closed before Claude started in it. "+waitAs(len(r.items)))
	h.changed()
}

// deliverReopened sends a reopening's decisions to the session its tab
// started with. Delivery's resume has already moved them to it when it
// found them in the conversation; when it didn't, every decision of the old
// session, in every repository, is carried
// over here, as it is the same conversation.
func (h *panes) deliverReopened(r *reopening, session string) {
	var answered, overruled []*store.Decision
	h.locked(func() {
		if session != r.session {
			for _, it := range r.items {
				if d, err := store.Open(it.dir).Read(it.id); err == nil && d.Session == r.session {
					h.carryEverywhere(r.session, session, r.tab, r.items...)
					break
				}
			}
		}
		for _, it := range r.items {
			d, err := store.Open(it.dir).Read(it.id)
			if err != nil {
				log.Printf("panes: %v", err)
				continue
			}
			if d.State != "ready" || d.HeldFor != nil || d.ToldAt != "" || d.Session != session {
				continue
			}
			if d.Overruled {
				overruled = append(overruled, d)
			} else {
				answered = append(answered, d)
			}
		}
	})
	n := len(answered) + len(overruled)
	if n == 0 {
		h.release(r.claimed)
		h.forgetFired(r.holds)
		h.Notice(r.window, r.first+"'s session started, but there was nothing left to send.")
		h.changed()
		return
	}
	idle, watching, err := h.deps.sender.Send(r.tab, session, answered, nil, overruled)
	h.release(r.claimed)
	if err != nil {
		h.forgetFired(r.holds)
	}
	if err != nil && !errors.Is(err, deliver.ErrNoAnswer) {
		log.Printf("panes: sending: %v", err)
	}
	t, ok := h.tabs()[r.tab]
	if !ok {
		t = tabRecord{ID: r.tab}
	}
	h.Notice(r.window, sendNotice(n, t, idle, watching, err))
	h.changed()
}

// carryEverywhere moves the decisions session from asked, and those being sent,
// to session to, in every repository's store, and to tab, which was opened for
// that conversation. One that had been moved to from may be another tab's.
// Called with the tools' lock held.
func (h *panes) carryEverywhere(from, to, tab string, sending ...reopenItem) {
	entries, err := os.ReadDir(h.deps.root)
	if err != nil {
		log.Printf("panes: %v", err)
		return
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "tmp-") || strings.HasPrefix(e.Name(), "replay-") {
			continue
		}
		st := store.Open(filepath.Join(h.deps.root, e.Name()))
		moved, err := store.CarryOver(st, from, to, func(d *store.Decision) bool {
			return d.MovedFrom == "" || slices.Contains(sending, reopenItem{st.Dir(), d.ID})
		})
		if err != nil {
			log.Printf("panes: carrying %s over to %s: %v", from, to, err)
		}
		for _, id := range moved {
			d, err := st.Read(id)
			if err == nil {
				d.Tab = tab
				err = st.Write(d)
			}
			if err != nil {
				log.Printf("panes: carrying %s over to %s: %v", id, tab, err)
			}
		}
	}
}

// transcriptCwd is the folder a session's conversation ran in: the first
// cwd in its transcript, ~/.claude/projects/<project>/<session>.jsonl. It
// wraps os.ErrNotExist when there is no transcript, or none with a cwd.
func transcriptCwd(projects, session string) (string, error) {
	if projects == "" || !plainID(session) {
		return "", os.ErrNotExist
	}
	paths, _ := filepath.Glob(filepath.Join(projects, "*", session+".jsonl"))
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			var e struct {
				Cwd string `json:"cwd"`
			}
			if json.Unmarshal(sc.Bytes(), &e) == nil && e.Cwd != "" {
				f.Close()
				return e.Cwd, nil
			}
		}
		f.Close()
	}
	return "", os.ErrNotExist
}

// plainID is whether a session id is letters, digits and -, as InOut's
// tab/open takes for resume, and not an option.
func plainID(id string) bool {
	if id == "" || id[0] == '-' {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
