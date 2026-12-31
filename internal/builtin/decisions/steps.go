package decisions

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/pane"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// stepKeeper changes steps, for the user alone, and says so: to InOut, which shows
// them, and to each session whose step it changed.
type stepKeeper struct {
	steps   *threshold.Steps
	host    deliver.Host
	tabs    func() map[string]tabRecord
	changed func()

	mu     sync.Mutex
	last   map[string]threshold.Step // each session's step as last seen, by tab
	queued map[string]string         // the id of what InOut has for each session, by tab
	// rested are the sessions whose turn has ended, by claude/stop. InOut says
	// "working" of one with work left in the background.
	rested map[string]bool
	// calls keeps the calls to InOut one at a time, so the last has what is
	// set now. off is that this InOut doesn't know of steps, and ready that the
	// tabs there were at the start are taken in, before which a session can look
	// held that isn't, and InOut would say that it went up.
	calls      sync.Mutex
	off, ready bool
}

func newStepKeeper(steps *threshold.Steps, host deliver.Host, tabs func() map[string]tabRecord, changed func()) *stepKeeper {
	return &stepKeeper{steps: steps, host: host, tabs: tabs, changed: changed,
		last: map[string]threshold.Step{}, queued: map[string]string{}, rested: map[string]bool{}}
}

// tellID is the id a session's change to step is delivered under. Each change has
// its own, as InOut doesn't hand over the same words twice under one.
func tellID(tab string, step threshold.Step) string {
	return fmt.Sprintf("step-%s-%d-%d", tab, int(step), time.Now().UnixNano())
}

// toldStep is the step the session in tab was told of by delivery id, 0 when that
// was about something else.
func toldStep(tab, id string) threshold.Step {
	rest, ok := strings.CutPrefix(id, "step-"+tab+"-")
	step, _, _ := strings.Cut(rest, "-")
	n, err := strconv.Atoi(step)
	if !ok || err != nil {
		return 0
	}
	return threshold.Step(n)
}

// tellText is what a session is told of its step.
func tellText(s threshold.Step) string {
	return fmt.Sprintf("Decisions: this session is now on step %d, %s. %s", int(s), threshold.Name(s), threshold.AllowsYou(s))
}

// Set is decides/set: the user moved a slider in InOut, for a project or for one
// session. InOut shows the value it is sent back, so it is sent one even when
// this fails. It calls InOut, so not from the read loop.
func (k *stepKeeper) Set(project, tab string, step int) {
	var err error
	if tab != "" {
		err = k.steps.SetTab(tab, threshold.Step(step))
	} else {
		err = k.steps.SetProject(project, threshold.Step(step))
	}
	if err != nil {
		log.Printf("steps: %v", err)
	}
	k.settle()
	k.push()
}

// Granted is the user's yes to the session in tab that asked for step, and the step it
// is on then: one it was put on since that is higher stays. It has the yes, so it
// isn't told again.
func (k *stepKeeper) Granted(tab string, step threshold.Step) (threshold.Step, error) {
	if now := k.steps.For(tab, k.tabs()[tab].ProjectID); now >= step {
		return now, nil
	}
	if err := k.steps.SetTab(tab, step); err != nil {
		return 0, err
	}
	k.mu.Lock()
	k.last[tab] = step
	k.mu.Unlock()
	k.known(tab)
	k.push()
	k.changed()
	return step, nil
}

// Next moves a project to its next step (4 goes back to 1), or the session in
// tab when it is in no project. It says whose it changed, and to what.
func (k *stepKeeper) Next(project, tab string) (string, error) {
	next := k.steps.For("", project)%4 + 1
	who := "This project"
	err := error(nil)
	if project != "" {
		err = k.steps.SetProject(project, next)
	} else {
		who, next = "This session", k.steps.For(tab, "")%4+1
		err = k.steps.SetTab(tab, next)
	}
	if err != nil {
		return "", err
	}
	said := fmt.Sprintf("%s is on step %d, %s. %s", who, int(next), threshold.Name(next), threshold.Allows(next))
	if own := k.steps.For(tab, project); project != "" && own != next {
		said += fmt.Sprintf(" This session keeps its own, step %d.", int(own))
	}
	k.settle()
	go k.push()
	return said, nil
}

// Start takes in the tabs there are, tells InOut every step, and tells the
// sessions that hadn't heard of a change when the plugin last stopped.
func (k *stepKeeper) Start() {
	// A session that started another comes before it.
	tabs := slices.SortedFunc(maps.Values(k.tabs()), func(a, b tabRecord) int { return cmp.Compare(a.Placed.At, b.Placed.At) })
	// One known only by an event of its Claude's says nothing of where it is.
	tabs = slices.DeleteFunc(tabs, func(t tabRecord) bool { return t.Kind == "" })
	for _, t := range tabs {
		k.steps.Seen(t.ID, t.ProjectID, t.Project, !k.steps.ByPerson(t.Placed))
	}
	k.steps.TakeIn(func() {
		// Twice, as a starter that was moved after comes after.
		for range 2 {
			for _, t := range tabs {
				k.place(t)
			}
		}
	})
	k.settle()
	k.calls.Lock()
	k.ready = true
	k.calls.Unlock()
	k.push()
	for _, tab := range k.steps.Untold() {
		k.tell(tab)
	}
}

// Seen is a tab that opened or changed, moving to another project perhaps. It,
// Stopped, Prompted and Closed don't wait for InOut, so the read loop can call
// them.
func (k *stepKeeper) Seen(t tabRecord) {
	if t.Kind == "" {
		return
	}
	moved := k.steps.Seen(t.ID, t.ProjectID, t.Project, !k.steps.ByPerson(t.Placed))
	moved = k.place(t) || moved
	// Those it started may have come first, and those they started.
	tabs, by := k.tabs(), []string{t.ID}
	for i := 0; i < len(by) && i <= len(tabs); i++ {
		for _, o := range tabs {
			if o.Kind != "" && o.Placed.How == "started" && o.Placed.By == by[i] {
				moved = k.place(o) || moved
				by = append(by, o.ID)
			}
		}
	}
	k.settle()
	if moved {
		go k.push()
	}
	k.soon(t.ID)
}

// place takes in where t is.
func (k *stepKeeper) place(t tabRecord) bool {
	if t.Kind == "shell" || t.Kind == "command" {
		return k.steps.PlaceShell(t.ID, t.ProjectID, t.Placed, t.Reopened)
	}
	return k.steps.Place(t.ID, t.ProjectID, t.Placed, t.Reopened)
}

// Closed forgets a tab that closed.
func (k *stepKeeper) Closed(tab string) {
	k.mu.Lock()
	delete(k.last, tab)
	delete(k.queued, tab)
	delete(k.rested, tab)
	k.mu.Unlock()
	if k.steps.Closed(tab) {
		go k.push()
	}
}

// Stopped is the session in tab ending its turn, or waiting for a prompt after a
// resume. Prompted is its next prompt, or it working again without one, as when a
// hook turns the stop down.
func (k *stepKeeper) Stopped(tab string) {
	k.mu.Lock()
	k.rested[tab] = true
	k.mu.Unlock()
	k.soon(tab)
}

func (k *stepKeeper) Prompted(tab string) {
	k.mu.Lock()
	delete(k.rested, tab)
	k.mu.Unlock()
}

// soon has the session in tab told of its step, if it is waiting to be and no
// turn runs.
func (k *stepKeeper) soon(tab string) {
	if _, waiting := k.steps.Told(tab); waiting && k.atRest(tab) {
		time.AfterFunc(restSoon, func() { k.tell(tab) })
	}
}

// atRest is whether no turn runs in tab. InOut knows nothing yet of a session with
// no state.
func (k *stepKeeper) atRest(tab string) bool {
	state := k.tabs()[tab].State
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.rested[tab] || state == "done" || state == "error" || state == "paused"
}

// settle looks for sessions whose step isn't what it was, and has each told.
func (k *stepKeeper) settle() {
	var tell []string
	k.mu.Lock()
	for id, t := range k.tabs() {
		if t.Kind == "" {
			continue // known only by an event of its Claude's, so not its project
		}
		now := k.steps.For(id, t.ProjectID)
		was, seen := k.last[id]
		k.last[id] = now
		if !seen || was == now || t.Session == "" {
			continue
		}
		told, waiting := k.steps.Told(id)
		if !waiting {
			told.Knows = was
		}
		told.ID = tellID(id, now)
		if told.Knows == now { // back to what it knows
			told = threshold.Told{}
		}
		k.steps.SetTold(id, told)
		tell = append(tell, id)
	}
	k.mu.Unlock()
	if len(tell) == 0 {
		return
	}
	k.changed()
	go func() {
		for _, tab := range tell {
			k.tell(tab)
		}
	}()
}

// tell leaves the session in tab a line on its step, for its next prompt, in
// place of one InOut still has for it. While a turn runs it waits: InOut would
// hand it over as the turn stops, which keeps Claude going for a turn of its own.
// It is called again as the turn ends.
func (k *stepKeeper) tell(tab string) {
	k.calls.Lock()
	defer k.calls.Unlock()
	told, waiting := k.steps.Told(tab)
	k.mu.Lock()
	old := k.queued[tab]
	k.mu.Unlock()
	if old != "" && old != told.ID {
		k.host.Call("claude/takeBack", map[string]any{"tab": tab, "id": old}, nil)
		k.unqueue(tab, old)
	}
	t := k.tabs()[tab]
	if !waiting || told.ID == "" || old == told.ID || t.Session == "" || !k.atRest(tab) {
		return
	}
	k.mu.Lock()
	k.queued[tab] = told.ID
	k.mu.Unlock()
	err := k.host.Call("claude/deliver", map[string]any{"tab": tab, "session": t.Session, "id": told.ID, "text": tellText(toldStep(tab, told.ID))}, nil)
	if err != nil {
		// Asked again at the next rest: InOut hands over the same id once.
		log.Printf("steps: telling %s: %v", tab, err)
		k.unqueue(tab, told.ID)
	}
}

// unqueue is InOut having no line with that id for tab any more.
func (k *stepKeeper) unqueue(tab, id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.queued[tab] == id {
		delete(k.queued, tab)
	}
}

// Delivered is claude/delivered: the session was told, though perhaps of a step
// that has changed again since that was written.
func (k *stepKeeper) Delivered(tab string, ids []string) {
	for _, id := range ids {
		step := toldStep(tab, id)
		if step == 0 {
			continue
		}
		k.unqueue(tab, id)
		now := k.steps.For(tab, k.tabs()[tab].ProjectID)
		if step == now {
			k.known(tab)
			continue
		}
		told, _ := k.steps.Told(tab)
		if told.Knows = step; toldStep(tab, told.ID) != now {
			told.ID = tellID(tab, now)
		}
		k.steps.SetTold(tab, told)
		k.soon(tab)
	}
}

// Undelivered is claude/undelivered: InOut gave the line back, so it is left again.
func (k *stepKeeper) Undelivered(tab string, ids []string) {
	for _, id := range ids {
		if toldStep(tab, id) != 0 {
			k.unqueue(tab, id)
			k.soon(tab)
		}
	}
}

// NewSession is a fresh conversation in tab, which never knew another step.
func (k *stepKeeper) NewSession(tab string) { k.known(tab) }

// known is the session in tab knowing its step now, so a line InOut has for it is
// taken back.
func (k *stepKeeper) known(tab string) {
	k.steps.SetTold(tab, threshold.Told{})
	k.tell(tab)
}

// push tells InOut every step that is set. An InOut from before it showed them
// refuses, and isn't asked again.
func (k *stepKeeper) push() {
	k.calls.Lock()
	defer k.calls.Unlock()
	if k.off || !k.ready {
		return
	}
	projects, tabs := k.steps.All()
	err := k.host.Call("decides/steps", map[string]any{"projects": projects, "tabs": tabs, "default": threshold.DefaultStep, "kept": k.steps.Kept()}, nil)
	if err == nil {
		return
	}
	log.Printf("steps: %v", err)
	if errors.Is(err, deliver.ErrNoAnswer) {
		time.AfterFunc(retryAfter, k.push)
		return
	}
	var refused *rpcError
	k.off = errors.As(err, &refused) && refused.Code == codeNoMethod
}

// nextStep is t in the every-session list.
func (h *panes) nextStep(window string, a pane.Action, byUser func() bool) {
	switch {
	case !byUser():
		log.Printf("steps: something InOut didn't start asked for the next step of project %q, tab %q", a.Project, a.Tab)
		h.Notice(window, "The step didn't change: only a pane InOut opened can change it, and InOut didn't say this is one.")
		return
	case a.Project == "" && a.Tab == "":
		h.Notice(window, "That session is closed and was in no project, so it has no step.")
		return
	}
	said, err := h.steps.Next(a.Project, a.Tab)
	if err != nil {
		h.Notice(window, "The step didn't change: "+err.Error()+".")
		return
	}
	h.Notice(window, said)
}

// saysYes is whether d's answer is a plain yes to the step its session asked
// for: the option the tool wrote for that, with no condition.
func saysYes(d *store.Decision) bool {
	return d.AskStep != 0 && len(d.Options) > 0 && d.Options[0].Label == tools.AskStepYes(threshold.Step(d.AskStep)) &&
		d.Answer != nil && d.Answer.Option != nil && *d.Answer.Option == d.Options[0].ID && d.Answer.Condition == ""
}

// mayRaise is whether what the user does in a pane with a decision may raise a step: it
// asks for one, and InOut opened the pane. It may ask InOut, so it is called
// without a lock.
func (h *panes) mayRaise(st *store.Store, a pane.Action, byUser func() bool) bool {
	d, err := st.Read(a.ID)
	return err == nil && d.AskStep != 0 && byUser()
}

// saidYes keeps that the user said yes to a session's ask for a higher step in a pane
// InOut opened (byUser). A session can write to the store, so what is there isn't
// enough to raise a step on.
func (h *panes) saidYes(dir string, d *store.Decision, byUser bool) {
	key := dir + "/" + d.ID
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.yes, key)
	if byUser && saysYes(d) {
		h.yes[key] = yesOf(d)
	}
}

func yesOf(d *store.Decision) string { return fmt.Sprint(d.Answer.AnsweredAt, " ", d.AskStep) }

// Given is an answer having reached the session in tab. If it is the user's yes to a
// higher step, the session has that step from now, so not before: InOut can still
// give an answer back.
func (h *panes) Given(tab, dir string, d *store.Decision) {
	if !saysYes(d) {
		return
	}
	key := dir + "/" + d.ID
	h.mu.Lock()
	yes := h.yes[key] == yesOf(d)
	delete(h.yes, key)
	h.mu.Unlock()
	step := threshold.Step(d.AskStep)
	if !yes {
		h.NoticeTab(tab, fmt.Sprintf("The session has your yes to %s, but its step didn't change, as the plugin can't be sure who gave it. Set it from the session's block.", d.ID))
		return
	}
	now, err := h.steps.Granted(tab, step)
	if err != nil {
		h.NoticeTab(tab, "The session's step didn't change: "+err.Error()+".")
		return
	}
	h.NoticeTab(tab, fmt.Sprintf("The session is on step %d now, %s.", int(now), threshold.Name(now)))
}

// restSoon is how long after a stop a session is taken to be at rest, as InOut
// is still running that stop's hooks when it says so.
var restSoon = time.Second
