package decisions

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/unseen"
)

// What the user does on a decision and in Claude's calls, applied by serve with the
// tools' and the calls' own code: the pane never writes a decision file.
// Sending waits for InOut, so it runs on a goroutine of its own and its
// result reaches the pane as a notice in a later snapshot.

// sender is delivery as the panes use it (deliver.Sender).
type sender interface {
	Send(tab, session string, answered, asked, overruled []*store.Decision) (idle, watching bool, err error)
	Withdrawn(tab, session string, d *store.Decision) (watching bool, err error)
}

// paneDeps is what the panes need from serve to apply the user's answers.
type paneDeps struct {
	root   string      // ~/.claude/decisions; every action's folder is in it
	lock   *sync.Mutex // the lock the tools run under
	sender sender
	seen   *calls.Seen
	// looked keeps when the user last looked at each session, nil for not kept.
	looked *Looked
	// changed is told after a decision is written, so badges and panes
	// look again.
	changed func()
	// tabs is the tabs InOut has, by id.
	tabs func() map[string]tabRecord
	// projects is ~/.claude/projects, where a closed session's
	// conversation is looked for to reopen it.
	projects string
	// holds is the sends waiting out their undo window, nil for none.
	holds *deliver.Holds
	// held keeps what holds has on disk, for a restart. nil for not kept.
	held *heldFile
	// socket is told InOut's socket by each pane that says hello, nil for no
	// one to tell.
	socket func(path string)
	// settings is told where InOut's settings file is, "" by a pane that
	// doesn't say, nil for no one to tell.
	settings func(path string)
	// check has a model check a decision that none did, as the user asked, and tells
	// told how it came out.
	check func(folder, id string, told func(string))
	// settled is told of a decision the user settled with nothing sent to Claude, nil
	// for no one to tell.
	settled func(d *store.Decision, shared bool)
}

// check is the user asking for the check that InOut's low token use left out.
func (h *panes) check(window string, a pane.Action) {
	st, ok := h.openStore(window, a.Folder)
	if !ok || a.ID == "" || h.deps.check == nil {
		return
	}
	h.Notice(window, "Checking "+a.ID+" once.")
	h.deps.check(st.Dir(), a.ID, func(text string) { h.Notice(window, text) })
}

// tabs is the tabs InOut has, without reading every decision.
func (h *panes) tabs() map[string]tabRecord {
	if h.deps.tabs != nil {
		return h.deps.tabs()
	}
	return h.build().tabs
}

// claim marks decisions as being sent, so a second s or an overrule's
// delivery while the first is on its way leaves them out. It returns
// whether d was free.
func (h *panes) claim(dir, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	k := dir + "/" + id
	if h.sending[k] {
		return false
	}
	h.sending[k] = true
	return true
}

// release is a delivery done: what it held is in the store now.
func (h *panes) release(keys []string) {
	h.deps.held.drop(keys)
	h.mu.Lock()
	for _, k := range keys {
		delete(h.sending, k)
	}
	h.didOver(keys...)
	h.mu.Unlock()
}

// didNow is what the user did with a decision. over is when serve was through with it:
// zero while it's being stored, held to be taken back or sent.
type didNow struct {
	pane.Done
	over time.Time
}

// didLasts is how long did is kept: longer than any pane goes by it.
const didLasts = time.Minute

// didIt is the user doing something that takes the decisions of keys away.
func (h *panes) didIt(keys ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	if h.did == nil {
		h.did = map[string]didNow{}
	}
	maps.DeleteFunc(h.did, func(_ string, x didNow) bool { return now.Sub(x.At) > didLasts })
	for _, k := range keys {
		h.did[k] = didNow{Done: pane.Done{At: now}}
	}
}

// notDone is what the user did with the decisions of keys being taken back, or not
// having worked: they wait again, so their going later isn't the user's doing.
func (h *panes) notDone(keys ...string) {
	h.mu.Lock()
	for _, k := range keys {
		delete(h.did, k)
	}
	h.mu.Unlock()
}

// didOver is serve being through with the decisions of keys. Called with mu held.
func (h *panes) didOver(keys ...string) {
	now := time.Now()
	for _, k := range keys {
		if x, ok := h.did[k]; ok {
			x.over = now
			h.did[k] = x
		}
	}
}

// didAsOf is did for a round of snapshots of w, which was read from from on. One
// that waits again, whatever put it back, is no longer the user's doing. Only one that
// was over before w was read, as w may not have the rest yet.
func (h *panes) didAsOf(w world, from time.Time) map[string]pane.Done {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.did) == 0 {
		return nil
	}
	for _, l := range w.every {
		k := holdKey(w.root, l)
		x, ok := h.did[k]
		if !ok || h.sending[k] || w.held[k] || x.over.IsZero() || !x.over.Before(from) {
			continue
		}
		switch {
		case waitsForUser(l.Decision):
			delete(h.did, k)
		case readyToSend(l.Decision) && !x.Saved:
			x.Saved = true
			h.did[k] = x
		}
	}
	out := map[string]pane.Done{}
	for k, x := range h.did {
		out[k] = x.Done
	}
	return out
}

// takesAway is the key of the decision a takes away, "" for none.
func (h *panes) takesAway(a pane.Action) string {
	dir := filepath.Clean(a.Folder)
	if !a.TakesAway() || h.deps.root == "" || filepath.Dir(dir) != filepath.Clean(h.deps.root) {
		return ""
	}
	return dir + "/" + a.ID
}

// didOrNot is the end of do on key's decision. One that is as it was before
// was refused, or was parked and is back.
func (h *panes) didOrNot(key, do string) {
	h.mu.Lock()
	going := h.sending[key]
	h.mu.Unlock()
	if going {
		return // release says when it's over
	}
	asBefore := false
	h.locked(func() {
		d, err := store.Open(filepath.Dir(key)).Read(filepath.Base(key))
		asBefore = err != nil || waitsForUser(d) ||
			(do == "agree" || do == "overrule") && d.DecidedBy == "claude" && d.AgreedAt == "" && !d.Overruled
	})
	if asBefore {
		h.notDone(key)
	} else {
		h.mu.Lock()
		h.didOver(key)
		h.mu.Unlock()
	}
	h.Request()
}

// sessionReady is every decision of a session, in every repository, that
// s would send (see pane.ReadyToSend).
func (h *panes) sessionReady(session string) []store.Located {
	entries, err := os.ReadDir(h.deps.root)
	if err != nil {
		return nil
	}
	var out []store.Located
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "tmp-") || strings.HasPrefix(e.Name(), "replay-") {
			continue
		}
		ds, _, err := store.Open(filepath.Join(h.deps.root, e.Name())).ForSession(session)
		if err != nil {
			continue
		}
		for _, d := range ds {
			if readyToSend(d) {
				out = append(out, store.Located{Repo: e.Name(), Decision: d})
			}
		}
	}
	return out
}

// store opens the folder an action names, refusing one that isn't a
// repository's decisions folder.
func (h *panes) openStore(window, folder string) (*store.Store, bool) {
	clean := filepath.Clean(folder)
	base := filepath.Base(clean)
	if h.deps.root == "" || folder == "" || filepath.Dir(clean) != filepath.Clean(h.deps.root) ||
		strings.HasPrefix(base, "tmp-") || strings.HasPrefix(base, "replay-") {
		h.Notice(window, "That decision isn't in a decisions folder.")
		return nil, false
	}
	return store.Open(clean), true
}

func (h *panes) changed() {
	if h.deps.changed != nil {
		h.deps.changed()
	}
	h.Request()
}

// locked runs f under the tools' lock, so a tool and the pane never change
// the same decision at once.
func (h *panes) locked(f func()) {
	if h.deps.lock != nil {
		h.deps.lock.Lock()
		defer h.deps.lock.Unlock()
	}
	f()
}

// answerAgain is tools.Answer. The words of an answer the user had taken back were kept
// as the decision's draft, and go now it has another.
func answerAgain(st *store.Store, id string, in tools.PaneInput) (*store.Decision, string, error) {
	was, _ := st.Read(id)
	d, reopened, err := tools.Answer(st, id, in, nil)
	if err == nil && was != nil && was.TakenBack != nil {
		text, reason, option := wordsOf(was.TakenBack)
		pane.DropWords(st.Dir(), id, text, reason, option)
	}
	return d, reopened, err
}

// wordsOf is what the user typed in an answer, and the option the reason is for, 0 for
// the user's own words.
func wordsOf(a *store.Answer) (text, reason string, option int) {
	if a.Option != nil {
		option = *a.Option
	}
	if a.Says != "" {
		// An edit or an order opens on the answer taken back, so its words are no
		// draft of their own.
		return "", a.OverruleReason, option
	}
	return a.Text, a.OverruleReason, option
}

// answer is choose, condition and text: an answer saved, ready to send.
func (h *panes) answer(window string, a pane.Action, byUser func() bool) {
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	in := tools.PaneInput{Option: a.Option}
	switch a.Do {
	case "condition":
		in.Condition, in.HasCondition = a.Text, true
	case "text":
		in = tools.PaneInput{Text: a.Text, Order: a.Order, Kept: a.Kept}
	}
	in.Reason = a.Reason
	var d *store.Decision
	var reopened string
	var err error
	yes := h.mayRaise(st, a, byUser)
	h.locked(func() {
		if d, reopened, err = answerAgain(st, a.ID, in); err == nil {
			h.saidYes(st.Dir(), d, yes)
		}
	})
	if err != nil {
		h.Notice(window, "Couldn't save that: "+err.Error()+".")
		return
	}
	h.changed()
	text := ""
	switch a.Do {
	case "text":
		if d.Kind == "question" || d.Answer.Says != "" {
			text = "Saved " + d.ID + " · " + d.Answer.InBrief() + " · s sends it"
		} else {
			text = "Saved " + d.ID + " · Something else: " + d.Answer.Text + " · s sends it"
		}
	case "condition":
		text = fmt.Sprintf("Saved %s · %d %s, if %s · s sends it", d.ID, a.Option, label(d, a.Option), d.Answer.Condition)
	}
	if reopened != "" {
		if text != "" {
			text += " · "
		}
		text += reopened
	}
	if text != "" {
		h.Notice(window, text)
	}
}

func label(d *store.Decision, option int) string {
	for _, o := range d.Options {
		if o.ID == option {
			return o.Label
		}
	}
	return ""
}

// tabFor is the tab a pane says it is on, as long as that tab's session is
// still the one the pane says.
func (h *panes) tabFor(window string, a pane.Action) (tabRecord, bool) {
	if h.deps.sender == nil {
		h.Notice(window, "Sending isn't set up in this serve.")
		return tabRecord{}, false
	}
	t, ok := h.tabs()[a.Tab]
	if ok && t.Session == "" {
		h.Notice(window, "This tab has no Claude session, so there's nowhere to send.")
		return tabRecord{}, false
	}
	if !ok || a.Session == "" || t.Session != a.Session {
		h.Notice(window, "This tab's Claude session has changed, so nothing was sent.")
		return tabRecord{}, false
	}
	return t, true
}

// where is how a notice names the tab an idle Claude is in.
func where(t tabRecord) string {
	if l := tabLabel(t); l != "" {
		return l
	}
	return "its tab"
}

// tabName is how a notice names the tab answers went to.
func tabName(t tabRecord) string {
	if l := tabLabel(t); l != "" {
		return l
	}
	return "its tab"
}

func answerCount(n int) string {
	if n == 1 {
		return "1 answer"
	}
	return strconv.Itoa(n) + " answers"
}

// sendNotice is what the pane says once answers went.
func sendNotice(n int, t tabRecord, idle, watching bool, err error) string {
	one := n == 1
	pick := func(single, many string) string {
		if one {
			return single
		}
		return many
	}
	switch {
	case errors.Is(err, deliver.ErrNoAnswer):
		return answerCount(n) + " may not have gone: InOut didn't answer. " + pick("It stays held and goes", "They stay held and go") + " again when the plugin restarts."
	case err != nil:
		return "Couldn't send: " + err.Error() + "."
	case watching:
		// The prompt in that tab is the confirmation.
		return "Sent " + answerCount(n) + " to " + tabName(t) + "."
	case idle:
		return "Sent " + answerCount(n) + ". " + pick("It goes", "They go") + " with your next message in " + where(t) + "."
	}
	return "Sent " + answerCount(n) + ". Claude reads " + pick("it", "them") + " now."
}

// askNotice is what the user reads once a question about a decision was handed to
// InOut. A watching Claude already has it as a prompt in the tab.
func askNotice(id string, t tabRecord, idle, watching bool) string {
	switch {
	case watching:
		return "Asked Claude about " + id + " in " + tabName(t) + "."
	case idle:
		return "Asked about " + id + ". It goes with your next message in " + where(t) + "."
	}
	return "Asked about " + id + ". Claude hears at once."
}

// overruleNotice is askNotice for an overrule.
func overruleNotice(id string, t tabRecord, idle, watching bool) string {
	switch {
	case watching:
		return "Overruled " + id + ". Sent to " + tabName(t) + "."
	case idle:
		return "Overruled " + id + ". It goes with your next message in " + where(t) + "."
	}
	return "Overruled " + id + ". Claude hears at once."
}

// sendAnswers is s: every ready answer and overrule of the tab's session,
// in one delivery. They are claimed here, before the delivery starts, so a
// second s while it is on its way sends nothing again. With no tab (s on a
// session in every session) they go to the session's tab, or, when it has
// none open, to a new tab that resumes it. The decisions tab's s holds them for
// deliver.HoldFor first, so u can put them back; the docked pane's goes at
// once.
func (h *panes) sendAnswers(window string, a pane.Action) {
	var t tabRecord
	open := true
	if a.Tab == "" {
		if h.deps.sender == nil {
			h.Notice(window, "Sending isn't set up in this serve.")
			return
		}
		if a.Session == "" {
			return
		}
		open = false
		if !h.isReopening(a.Session) {
			t, open = bySession(h.tabs())[a.Session]
		}
	} else {
		var ok bool
		if t, ok = h.tabFor(window, a); !ok {
			return
		}
	}
	var ready []toSend
	var claimed []string
	if a.Do == "strip-send" {
		if h.deps.holds == nil || a.Tab == "" {
			return
		}
		ready, claimed = h.claimStrip(a)
	} else {
		ready, claimed = h.claimReady(a.Session)
	}
	if len(ready) == 0 {
		h.Notice(window, h.nothingToSend(window, a.Session, t, open))
		return
	}
	h.didIt(claimed...)
	if (isTab(window) || a.Do == "strip-send") && h.deps.holds != nil {
		h.mu.Lock()
		owner := h.windows[window]
		h.mu.Unlock()
		ids := make([]string, len(ready))
		for i, x := range ready {
			ids[i] = x.d.ID
		}
		tab := ""
		if open {
			tab = t.ID
		}
		h.deps.held.add(ready...)
		// The countdown in the decisions tab and the strip is the message.
		h.deps.holds.Hold(owner, tab, a.Session, claimed, ids, func(hd deliver.Hold) {
			h.sendHeld(window, hd, ready, claimed)
		})
		h.changed()
		return
	}
	if !open {
		h.reopen(window, "", a.Session, ready, claimed, "")
		return
	}
	go h.deliverReady(window, t, a.Session, ready, claimed)
}

// deliverReady sends claimed answers and overrules to a session's open
// tab and says how it went. It reports whether they went.
func (h *panes) deliverReady(window string, t tabRecord, session string, ready []toSend, claimed []string) bool {
	answered, overruled := split(ready)
	idle, watching, err := h.deps.sender.Send(t.ID, session, answered, nil, overruled)
	return h.sentReady(window, t, len(ready), claimed, idle, watching, err)
}

// sentReady is n claimed answers' Send having returned: it says how it went, and
// reports whether they went.
func (h *panes) sentReady(window string, t tabRecord, n int, claimed []string, idle, watching bool, err error) bool {
	h.release(claimed)
	if err != nil && !errors.Is(err, deliver.ErrNoAnswer) {
		log.Printf("panes: sending: %v", err)
	}
	h.Notice(window, sendNotice(n, t, idle, watching, err))
	h.changed()
	return err == nil
}

// sendHeld is a hold's time up. Five seconds is long enough for things to
// change, so each answer is read again and only those still ready go, to
// wherever the session is now: its tab, a reopening already under way, or
// a new tab. A hold whose send didn't go is forgotten as fired, so u
// doesn't say it went.
func (h *panes) sendHeld(window string, hd deliver.Hold, ready []toSend, claimed []string) {
	var still []toSend
	var keep, dropped, changedIDs []string
	h.locked(func() {
		for i, x := range ready {
			d, err := store.Open(x.dir).Read(x.d.ID)
			if err != nil || !readyToSend(d) || (!isTab(window) && (x.d.Answer == nil || !sameAnswer(d.Answer, *x.d.Answer))) {
				dropped = append(dropped, claimed[i])
				changedIDs = append(changedIDs, x.d.ID)
				continue
			}
			still = append(still, toSend{x.dir, d})
			keep = append(keep, claimed[i])
		}
	})
	h.release(dropped)
	if len(still) == 0 {
		h.deps.holds.ForgetFired(hd.ID)
		h.Notice(window, "Nothing sent: "+strings.Join(changedIDs, ", ")+" changed while it was held.")
		h.changed()
		return
	}
	h.sendStill(window, hd, still, keep)
}

// sendStill is a hold's answers, read again and still ready, going to the
// session that has each now, as /clear moves them to a new one.
func (h *panes) sendStill(window string, hd deliver.Hold, still []toSend, keep []string) {
	waited := false
	for len(still) > 0 {
		session := still[0].d.Session
		if !waited && h.astray(hd, session) {
			// /clear came since the hold's time was up.
			waited = true
			h.wait(func() bool { return h.astray(hd, session) })
			still, keep = h.readAgain(still, keep)
			if len(still) == 0 {
				h.nothingSent(window, hd)
			}
			continue
		}
		var now, later []toSend
		var nowKeys, laterKeys []string
		for i, x := range still {
			if x.d.Session == session {
				now, nowKeys = append(now, x), append(nowKeys, keep[i])
			} else {
				later, laterKeys = append(later, x), append(laterKeys, keep[i])
			}
		}
		h.sendTo(window, hd, session, now, nowKeys)
		still, keep = later, laterKeys
	}
}

// readAgain is a hold's answers as they are now, without those that aren't ready
// any more.
func (h *panes) readAgain(still []toSend, keep []string) (now []toSend, keys []string) {
	var dropped []string
	h.locked(func() {
		for i, x := range still {
			if d, err := store.Open(x.dir).Read(x.d.ID); err == nil && readyToSend(d) {
				now, keys = append(now, toSend{x.dir, d}), append(keys, keep[i])
			} else {
				dropped = append(dropped, keep[i])
			}
		}
	})
	h.release(dropped)
	return now, keys
}

// sendTo is sendStill for the answers of one session, going to wherever it is:
// its tab, a reopening already under way, or a new tab.
func (h *panes) sendTo(window string, hd deliver.Hold, session string, still []toSend, keep []string) {
	t, open := h.sessionTab(session)
	ids := make([]string, len(still))
	for i, x := range still {
		ids[i] = x.d.ID
	}
	if !open {
		h.deps.holds.FiredAs(hd.ID, "", ids)
		if !h.reopen(window, "", session, still, keep, hd.ID) {
			h.deps.holds.ForgetFired(hd.ID)
		}
		return
	}
	h.deps.holds.FiredAs(hd.ID, t.ID, ids)
	answered, overruled := split(still)
	idle, watching, err := h.deps.sender.Send(t.ID, session, answered, nil, overruled)
	if errors.Is(err, deliver.ErrMoved) {
		// /clear moved them since they were read.
		if still, keep = h.readAgain(still, keep); len(still) > 0 {
			h.sendStill(window, hd, still, keep)
			return
		}
		h.nothingSent(window, hd)
		return
	}
	if !h.sentReady(window, t, len(still), keep, idle, watching, err) {
		h.deps.holds.ForgetFired(hd.ID)
	}
}

// nothingSent is a hold whose answers all changed before they could go.
func (h *panes) nothingSent(window string, hd deliver.Hold) {
	h.deps.holds.ForgetFired(hd.ID)
	h.Notice(window, "Nothing sent: "+strings.Join(hd.IDs, ", ")+" changed while it was held.")
	h.changed()
}

// tabOn is the tab a window is on, for the decisions tab the one the user is on.
func (h *panes) tabOn(window string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.windows[window]
}

// sessionTab is the tab a session is open in, unless it is being reopened.
func (h *panes) sessionTab(session string) (tabRecord, bool) {
	if session == "" || h.isReopening(session) {
		return tabRecord{}, false
	}
	if t, ok := bySession(h.tabs())[session]; ok {
		return t, true
	}
	return h.startedEarly(session)
}

// answerSend is enter on an answer on a decision in the decisions tab: the
// answer is saved, then this one decision is held for deliver.HoldFor and
// sent, so u can put it back, to wait for the user again (putBack).
// The strip sends it as strip-answer. The docked pane doesn't: its s sends.
func (h *panes) answerSend(window string, a pane.Action, byUser func() bool) {
	if !isTab(window) && a.Do != "strip-answer" {
		h.Notice(window, "Use s to send from here.")
		return
	}
	if h.deps.sender == nil || h.deps.holds == nil {
		h.Notice(window, "Sending isn't set up in this serve.")
		return
	}
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	in := tools.PaneInput{Option: a.Option}
	switch {
	case a.Option > 0 && a.Condition != "":
		in.Condition, in.HasCondition = a.Condition, true
	case a.Text != "" || a.Option == 0:
		// The user's own words, whatever option they were typed on, as text does.
		in = tools.PaneInput{Text: a.Text, Order: a.Order, Kept: a.Kept}
	}
	in.Reason = a.Reason
	key := st.Dir() + "/" + a.ID
	var d *store.Decision
	var reopened string
	var err error
	claimed := false
	yes := h.mayRaise(st, a, byUser)
	h.locked(func() {
		// Claimed before saving, so an answer already on its way isn't
		// changed under it.
		if claimed = h.claim(st.Dir(), a.ID); !claimed {
			return
		}
		was := ""
		if d, err := st.Read(a.ID); err == nil && d.Answer != nil {
			was = d.Answer.AnsweredAt
		}
		h.deps.held.saving(key, was)
		if d, reopened, err = answerAgain(st, a.ID, in); err != nil {
			h.release([]string{key})
			return
		}
		h.saidYes(st.Dir(), d, yes)
	})
	if !claimed {
		h.Notice(window, a.ID+" is already on its way.")
		return
	}
	if err != nil {
		h.Notice(window, "Couldn't save that: "+err.Error()+".")
		return
	}
	if d.Session == "" {
		h.release([]string{key})
		h.changed()
		h.Notice(window, "Saved "+d.ID+". It has no session, so there's nowhere to send it.")
		return
	}
	held := *d.Answer
	tab := ""
	if t, open := h.sessionTab(d.Session); open {
		tab = t.ID
	}
	if on := h.tabOn(window); tab == "" && a.Do == "strip-answer" {
		// At /clear the strip's tab is on no session for a moment.
		if t, open := h.tabs()[on]; open && t.Session == "" {
			tab = t.ID
		}
	}
	dir := st.Dir()
	h.deps.held.add(toSend{dir, d})
	// The countdown in the decisions tab and the strip is the message.
	h.deps.holds.HoldKind("", h.tabOn(window), tab, d.Session, []string{key}, []string{d.ID}, func(hd deliver.Hold) {
		h.sendAnswerHeld(window, hd, dir, held)
	})
	h.changed()
	if reopened != "" {
		h.Notice(window, reopened)
	}
}

// sendAnswerHeld is an answer-send's time up: the decision is read again,
// and goes only if it is still ready with the answer that was held. If it
// isn't, the notice says whether its answer changed or it isn't ready.
func (h *panes) sendAnswerHeld(window string, hd deliver.Hold, dir string, held store.Answer) {
	id, key := hd.IDs[0], hd.Keys[0]
	var d *store.Decision
	ready, still := false, false
	h.locked(func() {
		var err error
		d, err = store.Open(dir).Read(id)
		ready = err == nil && readyToSend(d)
		still = ready && sameAnswer(d.Answer, held)
	})
	if !still {
		h.release([]string{key})
		h.deps.holds.ForgetFired(hd.ID)
		if ready {
			h.Notice(window, id+"'s answer changed, so it wasn't sent. s sends the new one.")
		} else {
			h.Notice(window, id+" isn't ready any more, so it wasn't sent.")
		}
		h.changed()
		return
	}
	h.sendStill(window, hd, []toSend{{dir, d}}, []string{key})
}

// sameAnswer is whether a stored answer is the one held: the same option,
// words and condition.
func sameAnswer(a *store.Answer, held store.Answer) bool {
	if a == nil || a.Text != held.Text || a.Condition != held.Condition {
		return false
	}
	if a.Option == nil || held.Option == nil {
		return a.Option == nil && held.Option == nil
	}
	return *a.Option == *held.Option
}

// withdraw is x on a decision in the decisions tab or a session's strip: the decision is held for
// deliver.HoldFor, then marked not needed by the person and Claude is told,
// so u can put it back first. The store doesn't change until then.
func (h *panes) withdraw(window string, a pane.Action) {
	if h.deps.holds == nil {
		h.Notice(window, "Sending isn't set up in this serve.")
		return
	}
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	var d *store.Decision
	var err error
	claimed := false
	h.locked(func() {
		if d, err = st.Read(a.ID); err != nil || !stillOpen(d) {
			return
		}
		claimed = h.claim(st.Dir(), a.ID)
	})
	switch {
	case err != nil:
		h.Notice(window, "Couldn't mark that not needed: "+a.ID+" can't be read.")
		return
	case !stillOpen(d):
		h.Notice(window, d.ID+" isn't open, so it wasn't marked not needed.")
		return
	case !claimed:
		h.Notice(window, d.ID+" is already on its way.")
		return
	}
	key := st.Dir() + "/" + d.ID
	tab := ""
	if t, open := h.sessionTab(d.Session); open {
		tab = t.ID
	}
	h.deps.holds.HoldKind(deliver.HoldWithdraw, h.tabOn(window), tab, d.Session, []string{key}, []string{d.ID}, func(hd deliver.Hold) {
		h.withdrawHeld(window, hd, st, unseen.Typed(a.Reason))
	})
	h.changed()
}

// stillOpen is whether a decision can still be marked not needed.
func stillOpen(d *store.Decision) bool { return d.State == "open" || d.State == "live" }

// withdrawHeld is a withdraw's time up. The withdrawal is stored first, if
// the decision is still open, and then Claude is told, in its session's
// tab; a closed session isn't reopened for it.
func (h *panes) withdrawHeld(window string, hd deliver.Hold, st *store.Store, reason string) {
	id := hd.IDs[0]
	var d *store.Decision
	var err error
	open := false
	h.locked(func() {
		if d, err = st.Read(id); err != nil || !stillOpen(d) {
			return
		}
		open = true
		d.State, d.WithdrawnBy, d.WithdrawnReason = "withdrawn", store.WithdrawnByPerson, reason
		err = st.Write(d)
	})
	h.release(hd.Keys)
	if !open || err != nil {
		h.deps.holds.ForgetFired(hd.ID)
		if open {
			h.Notice(window, "Couldn't mark "+id+" not needed: "+err.Error()+".")
		} else {
			note := id + " changed while it was held, so it wasn't marked not needed."
			if err == nil && readyToSend(d) {
				note += " s sends its answer."
			}
			h.Notice(window, note)
		}
		h.changed()
		return
	}
	h.changed()
	if h.deps.sender == nil {
		h.deps.holds.FiredAs(hd.ID, "", hd.IDs)
		h.Notice(window, "Marked "+id+" not needed. Claude wasn't told: sending isn't set up in this serve.")
		return
	}
	t, isOpen := h.sessionTab(d.Session)
	if !isOpen {
		h.deps.holds.FiredAs(hd.ID, "", hd.IDs)
		h.Notice(window, "Marked "+id+" not needed. Claude wasn't told: its session has closed.")
		return
	}
	h.deps.holds.FiredAs(hd.ID, t.ID, hd.IDs)
	_, err = h.deps.sender.Withdrawn(t.ID, d.Session, d)
	switch {
	case errors.Is(err, deliver.ErrNoAnswer):
		h.Notice(window, "Marked "+id+" not needed. Telling Claude may not have gone: InOut didn't answer.")
	case err != nil:
		log.Printf("panes: telling Claude %s isn't needed: %v", id, err)
		h.Notice(window, "Marked "+id+" not needed. Claude wasn't told: "+err.Error()+".")
	default:
		h.Notice(window, "Marked "+id+" not needed and told "+tabName(t)+".")
	}
	h.changed()
}

// forgetFired forgets holds as fired: what they sent didn't go.
func (h *panes) forgetFired(holds []string) {
	if h.deps.holds == nil {
		return
	}
	for _, id := range holds {
		h.deps.holds.ForgetFired(id)
	}
}

// nothingToSend is what s says when a session has nothing ready. The
// decisions tab's also says what is left there; the docked pane's is as it
// always was.
func (h *panes) nothingToSend(window, session string, t tabRecord, open bool) string {
	if !isTab(window) {
		return "Nothing to send."
	}
	in := "in that session"
	if open {
		in = "in " + tabName(t)
	}
	waiting, checking := 0, 0
	h.locked(func() {
		for _, d := range h.sessionAll(session) {
			switch {
			case beingChecked(d):
				checking++
			case waitsForUser(d):
				waiting++
			}
		}
	})
	var left []string
	switch {
	case waiting == 1:
		left = append(left, "1 still needs an answer")
	case waiting > 1:
		left = append(left, strconv.Itoa(waiting)+" still need an answer")
	}
	if checking > 0 {
		left = append(left, strconv.Itoa(checking)+" being checked")
	}
	if len(left) == 0 {
		return "Nothing to send " + in + "."
	}
	return "Nothing to send " + in + ": " + strings.Join(left, ", ") + "."
}

// sessionAll is every decision of a session, in every repository.
func (h *panes) sessionAll(session string) []*store.Decision {
	entries, err := os.ReadDir(h.deps.root)
	if err != nil {
		return nil
	}
	var out []*store.Decision
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "tmp-") || strings.HasPrefix(e.Name(), "replay-") {
			continue
		}
		ds, _, err := store.Open(filepath.Join(h.deps.root, e.Name())).ForSession(session)
		if err == nil {
			out = append(out, ds...)
		}
	}
	return out
}

// putBack is a hold u has stopped: its answers are taken back, so their
// decisions wait for the user again, with the words typed as their drafts. One to be
// marked not needed never changed.
func (h *panes) putBack(window string, hd deliver.Hold) {
	defer h.changed()
	defer h.release(hd.Keys)
	h.notDone(hd.Keys...)
	if hd.Kind == deliver.HoldWithdraw {
		h.Notice(window, "Put back "+strings.Join(hd.IDs, ", ")+". It wasn't marked not needed.")
		return
	}
	var failed, kept []string
	for i, key := range hd.Keys {
		dir := filepath.Dir(key)
		var back bool
		var err error
		h.locked(func() { back, err = takeBack(store.Open(dir), hd.IDs[i]) })
		if err != nil {
			log.Printf("panes: taking back %s: %v", key, err)
			failed = append(failed, hd.IDs[i])
		} else if !back {
			kept = append(kept, hd.IDs[i])
		}
	}
	switch {
	case len(failed) > 0:
		h.Notice(window, "Not sent, but "+strings.Join(failed, ", ")+" couldn't be put back to waiting: it's still answered.")
	case len(kept) > 0:
		h.Notice(window, "Not sent. "+strings.Join(kept, ", ")+" is still answered.")
	case len(hd.IDs) == 1:
		h.Notice(window, "Put back "+hd.IDs[0]+". It hasn't been sent.")
	default:
		h.Notice(window, "Put back "+answerCount(len(hd.IDs))+". They haven't been sent.")
	}
}

// undo is u in the decisions tab: the newest hold is put back (putBack).
func (h *panes) undo(window string) {
	if h.deps.holds != nil {
		if hd, ok := h.deps.holds.Newest(); ok {
			if hd, ok = h.deps.holds.Undo(hd.ID); ok {
				h.putBack(window, hd)
				return
			}
		}
		if hd, ok := h.deps.holds.Fired(); ok {
			if hd.Kind == deliver.HoldWithdraw {
				h.Notice(window, "Too late: "+strings.Join(hd.IDs, ", ")+" is marked not needed.")
				return
			}
			to := "a new tab"
			if hd.Tab != "" {
				t, ok := h.tabs()[hd.Tab]
				if !ok {
					t = tabRecord{ID: hd.Tab}
				}
				to = tabName(t)
			}
			if len(hd.IDs) == 1 {
				h.Notice(window, "Too late: "+hd.IDs[0]+" has gone to "+to+".")
			} else {
				h.Notice(window, "Too late: "+answerCount(len(hd.IDs))+" have gone to "+to+".")
			}
			return
		}
	}
	h.Notice(window, "Nothing to undo.")
}

// openInPane is enter on a Claude's call in the decisions tab, and p on an open
// decision there: the decision opens in the decisions pane.
func (h *panes) openInPane(window string, a pane.Action) {
	if _, ok := h.openStore(window, a.Folder); !ok || a.ID == "" {
		return
	}
	h.showPane(window, "decision:"+filepath.Clean(a.Folder)+"/"+a.ID)
}

// showPane shows view in the decisions panel and opens it, in the window the
// decisions tab was last shown in, else the one last focused. With no window
// known yet, the first one heard of gets it.
func (h *panes) showPane(window, view string) {
	h.mu.Lock()
	switch {
	case h.shown.window != "":
		h.views[h.shown.window] = view
	case h.focused != "":
		h.views[h.focused] = view
	default:
		h.openNext = view
	}
	h.mu.Unlock()
	h.Request()
	if err := h.host.Call("panel/show", map[string]any{"panel": panelID, "focus": true}, nil); err != nil {
		h.Notice(window, "The pane didn't open: "+err.Error())
	}
}

// unfocus is esc in the docked pane: the pane stays where it is and the
// keys go back to the tab's own terminal.
func (h *panes) unfocus(window string) {
	if err := h.host.Call("panel/focus", map[string]any{"panel": panelID, "focused": false}, nil); err != nil {
		h.Notice(window, "The pane didn't give the keys back: "+err.Error())
	}
}

// ask records the user's question and sends it at once to the session in this
// tab, the decision's own. The decisions tab isn't a session's, so from
// there it goes to the tab the decision's session is open in.
func (h *panes) ask(window string, a pane.Action) {
	var t tabRecord
	var st *store.Store
	var ok bool
	if isTab(window) {
		if h.deps.sender == nil {
			h.Notice(window, "Sending isn't set up in this serve.")
			return
		}
		if st, ok = h.openStore(window, a.Folder); !ok {
			return
		}
		d, err := st.Read(a.ID)
		if err != nil {
			h.Notice(window, "Couldn't ask: "+a.ID+" can't be read.")
			return
		}
		if t, ok = h.sessionTab(d.Session); !ok {
			h.Notice(window, "That session has closed, so there's no Claude to ask. s in the decisions tab reopens it.")
			return
		}
		a.Session = d.Session
	} else {
		if t, ok = h.tabFor(window, a); !ok {
			return
		}
		if st, ok = h.openStore(window, a.Folder); !ok {
			return
		}
		if d, err := st.Read(a.ID); err != nil || d.Session != a.Session {
			h.Notice(window, "Ask about "+a.ID+" from the tab its session is in.")
			return
		}
	}
	var d *store.Decision
	var err error
	h.locked(func() { d, err = tools.Ask(st, a.ID, a.Text, nil) })
	if err != nil {
		h.Notice(window, "Couldn't ask: "+err.Error()+".")
		return
	}
	h.changed()
	go func() {
		idle, watching, err := h.deps.sender.Send(t.ID, a.Session, nil, []*store.Decision{d}, nil)
		var text string
		switch {
		case errors.Is(err, deliver.ErrNoAnswer):
			text = "The question about " + d.ID + " may not have gone: InOut didn't answer. It stays held and goes again when the plugin restarts."
		case err != nil:
			text = "Couldn't send: " + err.Error() + "."
		default:
			text = askNotice(d.ID, t, idle, watching)
		}
		h.Notice(window, text)
		h.changed()
	}()
}

// looked is Claude's calls opened: the window goes on listing the calls
// since the user last looked, and that look is now.
func (h *panes) looked(window string) {
	if h.deps.seen == nil {
		return
	}
	last, err := h.deps.seen.Look(time.Now())
	if err != nil {
		h.Notice(window, "Couldn't keep when you looked: "+err.Error()+".")
		return
	}
	h.mu.Lock()
	h.since[window] = last
	if isTab(window) {
		// One look is for both of its lists, so they show the same calls.
		h.since[tabKey], h.since[tabBoardKey] = last, last
	}
	h.mu.Unlock()
	h.changed()
}

// lookedAt is a list of the decisions tab hidden with these sessions'
// groups drawn, or one of their decisions opened: each is marked looked
// at now, so its heading counts what moves from here.
func (h *panes) lookedAt(window string, sessions []string) {
	if h.deps.looked == nil {
		return
	}
	if err := h.deps.looked.Mark(sessions, time.Now()); err != nil {
		h.Notice(window, "Couldn't keep when you looked: "+err.Error()+".")
		return
	}
	h.Request()
}

// leftCalls is Claude's calls closed: the window lists the calls since the
// newest look again, as the top bar and every other window do.
func (h *panes) leftCalls(window string) {
	h.mu.Lock()
	delete(h.since, window)
	h.mu.Unlock()
	h.Request()
}

// agree is a in Claude's calls.
func (h *panes) agree(window string, a pane.Action) {
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	var err error
	var d *store.Decision
	h.locked(func() {
		if err = calls.Agree(st, a.ID); err == nil {
			d, err = st.Read(a.ID)
		}
	})
	if err != nil {
		h.Notice(window, "Couldn't agree: "+err.Error()+".")
		return
	}
	h.changed()
	h.settled(st, d)
	h.Notice(window, "Agreed with "+a.ID+".")
}

// settled says d, stored in st, was settled with nothing sent to Claude.
func (h *panes) settled(st *store.Store, d *store.Decision) {
	if h.deps.settled != nil {
		h.deps.settled(d, st.Shares(d.ID, d.Session))
	}
}

// park is p on a decision: parked as not needing the user, or a parked one back
// to waiting.
func (h *panes) park(window string, a pane.Action) {
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	var d *store.Decision
	var parked bool
	var err error
	h.locked(func() { d, parked, err = tools.Park(st, a.ID) })
	if err != nil {
		h.Notice(window, "Couldn't park that: "+err.Error()+".")
		return
	}
	h.changed()
	if parked {
		h.settled(st, d)
		h.Notice(window, "Parked "+d.ID+". It no longer counts as waiting; p on it again brings it back.")
		return
	}
	h.Notice(window, "Unparked "+d.ID+". It waits for you again.")
}

// overrule is a digit or typed words in Claude's calls: the call is
// replaced with the user's answer, which goes to the call's session at once.
func (h *panes) overrule(window string, a pane.Action) {
	st, ok := h.openStore(window, a.Folder)
	if !ok {
		return
	}
	var d *store.Decision
	var err error
	claimed := false
	h.locked(func() {
		d, err = calls.Overrule(st, a.ID, a.Option, strings.TrimSpace(a.Text), a.Reason)
		// Claimed with the lock still held, so an s can't take it first.
		claimed = err == nil && h.claim(st.Dir(), d.ID)
	})
	if err != nil {
		h.Notice(window, "Couldn't overrule: "+err.Error()+".")
		return
	}
	key := st.Dir() + "/" + d.ID
	h.changed()
	if !claimed {
		h.Notice(window, d.ID+" is already on its way.")
		return
	}
	if d.Session == "" || h.deps.sender == nil {
		h.release([]string{key})
		h.Notice(window, "Overruled "+d.ID+". Its session has no tab open, so it waits as a ready answer.")
		return
	}
	var t tabRecord
	open := false
	if !h.isReopening(d.Session) {
		t, open = bySession(h.tabs())[d.Session]
	}
	if !open {
		h.reopen(window, "Overruled "+d.ID+". ", d.Session, []toSend{{st.Dir(), d}}, []string{key}, "")
		return
	}
	go func() {
		idle, watching, err := h.deps.sender.Send(t.ID, d.Session, nil, nil, []*store.Decision{d})
		h.release([]string{key})
		var text string
		switch {
		case errors.Is(err, deliver.ErrNoAnswer):
			text = "Overruled " + d.ID + ", but it may not have gone: InOut didn't answer. It stays held and goes again when the plugin restarts."
		case err != nil:
			text = "Overruled " + d.ID + ", but couldn't send it: " + err.Error() + "."
		default:
			text = overruleNotice(d.ID, t, idle, watching)
		}
		h.Notice(window, text)
		h.changed()
	}()
}

// callsFor is Claude's calls since a time, each with the number of the tab
// its session is open in.
func callsFor(w world, since time.Time) []pane.Call {
	open := bySession(w.tabs)
	out := []pane.Call{}
	for _, l := range calls.Since(w.every, since, "") {
		c := pane.Call{Decision: paneOf(w, l)}
		if t, ok := open[l.Decision.Session]; ok && l.Decision.Session != "" {
			c.TabNumber, c.TabProject = t.Number, t.ProjectName
		}
		out = append(out, c)
	}
	return out
}
