package tools

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/unseen"
)

// What the user does on the pane's decision screen, which serve applies with these.
// An answer from the
// pane is ready to send, not sent: Claude hasn't got it yet.

// PaneInput is an answer from the pane: an option, the option with a
// condition (HasCondition, for the condition box), the user's own words (an edit's
// text among them), or an order.
type PaneInput struct {
	Option       int
	Text         string
	Condition    string
	HasCondition bool
	// Order is an order's items as the user left them.
	Order []int
	// Kept is what the user had typed or moved when they sent Claude's own instead.
	Kept string
	// Reason is why the user went against Claude's pick, "" when the user skipped it or
	// took the pick.
	Reason string
}

// Answer records the user's answer from the pane and makes the decision ready.
// When it replaces a different earlier answer, the decisions that depend on
// it reopen, and notice says so for the pane ("" otherwise). onWrite, when
// not nil, gets each decision written.
func Answer(st *store.Store, id string, in PaneInput, onWrite func(*store.Decision)) (d *store.Decision, notice string, err error) {
	d, err = st.Read(id)
	if err != nil {
		return nil, "", fmt.Errorf("%s: no such decision", id)
	}
	if contains([]string{"sent", "superseded", "withdrawn", store.StateClarityCheck}, d.State) {
		return nil, "", fmt.Errorf("%s %s", d.ID, settledWord(d.State))
	}
	answer := &store.Answer{AnsweredAt: now(), OverruleReason: unseen.Typed(in.Reason)}
	switch {
	case in.Option != 0:
		found := false
		for _, o := range d.Options {
			found = found || o.ID == in.Option
		}
		if !found {
			return nil, "", fmt.Errorf("option %d is not one of %s's options", in.Option, d.ID)
		}
		answer.Option = &in.Option
		if in.HasCondition || in.Condition != "" {
			if strings.TrimSpace(in.Condition) == "" {
				return nil, "", errors.New("the condition is empty")
			}
			answer.Condition = strings.TrimSpace(in.Condition)
		}
	default:
		if err := ownAnswer(answer, d, in.Text, in.Order); err != nil {
			return nil, "", err
		}
		answer.Kept = in.Kept
	}
	previous := lastAnswer(d)
	d.State = "ready"
	d.Answer, d.TakenBack = answer, nil
	if err := st.Write(d); err != nil {
		return nil, "", err
	}
	if onWrite != nil {
		onWrite(d)
	}
	if previous == nil || sameAnswer(previous, answer) {
		return d, "", nil
	}
	r, err := reopenDependents(st, d.Session, d, previous, onWrite)
	if err != nil {
		return d, "", err
	}
	return d, reopenNotice(d.ID, r), nil
}

// lastAnswer is what a new answer to d replaces: its answer, or the one the user took
// back, which others may have been answered on. nil for neither.
func lastAnswer(d *store.Decision) *store.Answer {
	if d.Answer != nil {
		return d.Answer
	}
	return d.TakenBack
}

// TakeBack is u on an answer that hasn't gone: the decision waits for the user again,
// with the answer kept in TakenBack. An overrule stays as it is, as the call is
// settled without it, unless the call had reopened. So does one that isn't ready. back says whether it
// waits again.
func TakeBack(st *store.Store, id string) (d *store.Decision, back bool, err error) {
	d, err = st.Read(id)
	if err != nil {
		return nil, false, fmt.Errorf("%s: no such decision", id)
	}
	if d.State != "ready" || d.HeldFor != nil || d.ToldAt != "" || d.Answer == nil || d.Overruled && d.ReopenedBy == nil {
		return d, false, nil
	}
	d.TakenBack, d.Answer = d.Answer, nil
	d.State = "open"
	for _, e := range d.Thread {
		if e.Who == "person" {
			d.State = "live"
		}
	}
	// Answered, it was the user's: neither a check still running nor an outcome settles
	// it as Claude's call.
	d.Section, d.AddedAs, d.Checking = "needs-you", "needs-you", false
	return d, true, st.Write(d)
}

// Ask records the user's question about a decision in its thread, for the main
// session to answer. An open decision becomes live; any other keeps its
// state. The caller delivers it.
func Ask(st *store.Store, id, text string, onWrite func(*store.Decision)) (*store.Decision, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("the question is empty")
	}
	d, err := st.Read(id)
	if err != nil {
		return nil, fmt.Errorf("%s: no such decision", id)
	}
	at := now()
	// Each question's time is its own: a reply finds its question by it.
	for taken := true; taken; {
		taken = false
		for _, e := range d.Thread {
			if e.At == at {
				taken = true
				at = later(at)
			}
		}
	}
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "person", Text: text, At: at})
	if d.State == "open" {
		d.State = "live"
	}
	if err := st.Write(d); err != nil {
		return nil, err
	}
	if onWrite != nil {
		onWrite(d)
	}
	return d, nil
}

// later is a thread time one millisecond on.
func later(at string) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return at + "1"
	}
	return t.Add(time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
}

// ParkReason is the reason p gives: the user marking a decision as not needing
// them, with no reason box.
const ParkReason = "Not needed"

// Park is p on the pane. It parks a decision, as the mod's
// parkDecision does, with ParkReason, so it no longer waits for the user; or, on a
// parked one, unparks it to open, as the mod's unparkDecision does. parked
// says which. A decision on its way to Claude, or already sent or gone, is
// refused.
func Park(st *store.Store, id string) (d *store.Decision, parked bool, err error) {
	d, err = st.Read(id)
	if err != nil {
		return nil, false, fmt.Errorf("%s: no such decision", id)
	}
	if d.State == "parked" {
		d.State = "open"
		d.ParkedReason, d.ParkedAt = "", ""
		return d, false, st.Write(d)
	}
	if contains([]string{"sent", "superseded", "withdrawn", store.StateClarityCheck}, d.State) {
		return nil, false, fmt.Errorf("%s %s, so it can't be parked", d.ID, settledWord(d.State))
	}
	if d.HeldFor != nil || d.ToldAt != "" {
		return nil, false, fmt.Errorf("%s is on its way to Claude, so it can't be parked", d.ID)
	}
	d.State = "parked"
	d.ParkedReason, d.ParkedAt = ParkReason, now()
	// Parked, it isn't taken as Claude's call either.
	d.Checking = false
	return d, true, st.Write(d)
}
