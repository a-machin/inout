package tools

import (
	"fmt"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// addedAsCall is whether d was added as Claude's own call. One from before
// AddedAs was kept is, when it is in claudes-call still: in needs-you it can't be
// told from one added there, and that is the person's to answer. One the
// person overruled or answered, open again since an answer it depends on
// changed, is theirs too.
func addedAsCall(d *store.Decision) bool {
	if d.Overruled || d.ReopenedBy != nil {
		return false
	}
	if d.AddedAs != "" {
		return d.AddedAs == "claudes-call"
	}
	return d.Section == "claudes-call"
}

// isHighImpact is whether d can't be taken back once done, or reaches past this
// machine: one of those is never settled by Claude having done it.
func isHighImpact(d *store.Decision) bool {
	return d.Impact == "hard-to-undo" || d.Impact == "leaves-machine"
}

// notAsked is whether d was added as settled already, so the person was never
// asked it.
func notAsked(d *store.Decision) bool {
	return d.Section == "already-decided" && (d.AddedAs == "" || d.AddedAs == "already-decided")
}

// outcomeRefusal is why an outcome can't be recorded on d, "" when it can. An
// open decision that is the person's to answer isn't settled by Claude acting.
func outcomeRefusal(d *store.Decision) string {
	switch {
	case d.State == store.StateClarityCheck, d.State == "open" && d.Checking:
		return fmt.Sprintf("decisions_outcome refused: %s is still being checked. Wait for the result, then call again.", d.ID)
	case !Waiting(d.State) || notAsked(d) || addedAsCall(d) && !isHighImpact(d) && !d.Checking:
		return ""
	case addedAsCall(d) && d.Section == "claudes-call":
		return fmt.Sprintf("decisions_outcome refused: %s is %s, so it is the person's to answer. Ask them: decisions_update with section needs-you. If it isn't needed any more, withdraw it: decisions_update with withdraw set to the reason.", d.ID, d.Impact)
	}
	if doneUnchecked(d) != "" {
		return fmt.Sprintf("decisions_outcome refused: %s is the person's to answer and they haven't yet. Wait for their answer.", d.ID)
	}
	return fmt.Sprintf("decisions_outcome refused: %s is the person's to answer and they haven't yet. Wait for their answer, or if it isn't needed any more withdraw it: decisions_update with withdraw set to the reason.", d.ID)
}

// impactPassed is whether a check found the impact d has to be right. Claude's
// word for it isn't enough to settle one without the person: the check may have
// failed, found it higher, or never run.
func impactPassed(d *store.Decision) bool {
	return d.Impact != "" && d.ImpactChecked == d.Impact
}

// doneUnchecked is why d can't be moved off the person's list, "" when it can:
// Claude acted on it with no check having passed its impact, so they answer it.
// Handing it to them (section needs-you) doesn't change that.
func doneUnchecked(d *store.Decision) string {
	if !Waiting(d.State) && d.State != "parked" || len(d.Outcomes) == 0 || d.ReopenedBy != nil || d.Overruled || d.Section == "already-decided" || impactPassed(d) {
		return ""
	}
	return fmt.Sprintf("you have done something on %s and no check passed its impact, so it stays with the person until they answer.", d.ID)
}

// StaysWithPerson is whether d can't be replaced, as Claude has acted on it
// unchecked (see doneUnchecked).
func StaysWithPerson(d *store.Decision) bool { return doneUnchecked(d) != "" }

// outcome is decisions_outcome: it adds an entry to what came of one of this
// session's decisions. Earlier entries stay. An open one that was added as
// Claude's own call is settled as that once a check has passed its impact.
// Until then it waits for the person, with what Claude did on it.
func (c *call) outcome() (string, bool) {
	d, instead := c.find()
	if instead != "" {
		return instead, true
	}
	if d == nil {
		return fmt.Sprintf("decisions_outcome refused: %s: no such decision in this session. decisions_get reads one by its id.", jsString(c.in["id"], c.in.has("id"))), true
	}
	if isBlank(c.in["did"]) {
		return "decisions_outcome refused: did is required. Say what you did in one line.", true
	}
	if reason := outcomeRefusal(d); reason != "" {
		return reason, true
	}
	o := store.Outcome{At: now(), Did: trimmed(c.in["did"])}
	for _, f := range []string{"commits", "files"} {
		if !c.in.has(f) {
			continue
		}
		list, ok := c.in[f].([]any)
		for _, e := range list {
			if _, isText := e.(string); !isText {
				ok = false
			}
		}
		if !ok {
			return "decisions_outcome refused: " + f + " must be a list of text.", true
		}
		var texts []string
		for _, e := range list {
			if s := trimmed(e); s != "" {
				texts = append(texts, s)
			}
		}
		if f == "commits" {
			o.Commits = texts
		} else {
			o.Files = texts
		}
	}
	d.Outcomes = append(d.Outcomes, o)
	if d.State == "parked" && !impactPassed(d) && !notAsked(d) {
		if d.AddedAs == "" {
			d.AddedAs = d.Section // from before it was kept, as in update
		}
		d.Section = "needs-you" // where the person finds it once they unpark it
	}
	call := addedAsCall(d) && (Waiting(d.State) || d.State == "parked" && !impactPassed(d))
	closes := call && impactPassed(d)
	switch {
	case call && !closes:
		// Theirs to answer from here, and Claude can still add to it.
		d.Section, d.AddedAs = "needs-you", "claudes-call"
	case !closes:
	case d.Recommendation != nil:
		Take(d, c.step())
	default:
		take(d, c.step(), store.Answer{Text: o.Did})
	}
	if err := c.st.Write(d); err != nil {
		return c.failed(err)
	}
	c.changed(d)
	if closes {
		return "Recorded what came of " + d.ID + ", and closed it as your call. The person can overrule it.", false
	}
	if call && d.State == "parked" {
		return "Recorded what came of " + d.ID + ". No check has passed the impact you gave it, so it isn't closed as your call. The person has it parked, and it's theirs to answer.", false
	}
	if call {
		return "Recorded what came of " + d.ID + ". No check has passed the impact you gave it, so it isn't closed as your call and waits for the person.", false
	}
	return "Recorded what came of " + d.ID + ".", false
}
