package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// validateUpdate is the refusal text for a malformed update, or "" when it's
// fine. d is nil when the id names none of this session's decisions.
func validateUpdate(in input, d *store.Decision, all []*store.Decision) string {
	if d == nil {
		return fmt.Sprintf("decisions_update refused: %s: no such decision in this session. decisions_list shows its open ones.", jsString(in["id"], in.has("id")))
	}
	if contains([]string{"sent", "superseded", "withdrawn", store.StateClarityCheck}, d.State) {
		return fmt.Sprintf("decisions_update refused: %s %s; add a new decision instead.", d.ID, settledWord(d.State))
	}
	if in.has("withdraw") {
		return withdrawRefusal(in, d)
	}
	if isBlank(in["summary"]) {
		return "decisions_update refused: summary is required. Say what changed in one line."
	}
	if p := validateProblem(in, "decisions_update"); p != "" {
		return p
	}
	var added []any
	if v := in["addOptions"]; v != nil {
		list, ok := v.([]any)
		if !ok {
			return "decisions_update refused: addOptions must be a list of options."
		}
		added = list
	}
	// A blank problem counts as not given, so it is no change on its own.
	hasProblem := !isBlank(in["problem"])
	if len(added) == 0 && !hasProblem && !in.has("recommendation") && !in.has("dependsOn") && !in.has("blocks") && !in.has("section") {
		return "decisions_update refused: nothing to change. Give addOptions, recommendation, dependsOn, blocks, section or problem, or withdraw on its own."
	}
	name := d.Kind
	if d.IsTask {
		name = "task"
	}
	// A finding made under the new rules takes more options; anything made
	// with fixed options (old findings, tasks, questions) does not, and a
	// go-ahead or assumption stays at exactly 2.
	notSureLast := takesNotSure(d)
	isFixed := !notSureLast && (fixedOptionsFor(d.Kind, d.IsTask) != nil || d.Kind == "question")
	if len(added) > 0 && isDraftOrItems(d.Kind) {
		return fmt.Sprintf("decisions_update refused: addOptions: %s has no options. To change what it asks, add a new one with supersedes %s.", article(name), d.ID)
	}
	if len(added) > 0 && !d.IsTask && (d.Kind == "go-ahead" || d.Kind == "assumption") {
		return fmt.Sprintf("decisions_update refused: addOptions: %s stays at exactly 2 options.", article(name))
	}
	if len(added) > 0 && isFixed {
		return fmt.Sprintf("decisions_update refused: addOptions: the options of a %s are fixed.", name)
	}
	if in.has("recommendation") && (noOptions(d.Kind) || d.IsTask) {
		who := article(d.Kind)
		if d.IsTask {
			who = "a task"
		}
		return "decisions_update refused: recommendation: " + who + " has none."
	}
	if in.has("section") {
		if !isOneOf(in["section"], sections) {
			return "decisions_update refused: " + sectionHelp
		}
		if why := asksForStep(d, "decisions_update"); why != "" && in["section"] != "needs-you" {
			return why
		}
		if d.State == "ready" {
			return fmt.Sprintf("decisions_update refused: %s is already answered, so it has left its section.", d.ID)
		}
		if d.TakenBack != nil && in["section"] != "needs-you" {
			return fmt.Sprintf("decisions_update refused: the person is answering %s, so it stays in needs-you.", d.ID)
		}
		if (d.IsTask || isDraftOrItems(d.Kind)) && in["section"] != "needs-you" {
			return fmt.Sprintf("decisions_update refused: %s is always in needs-you.", article(name))
		}
		if why := doneUnchecked(d); why != "" && in["section"] != "needs-you" {
			return "decisions_update refused: " + why
		}
		if isHighImpact(d) && d.Section == "needs-you" && in["section"] != "needs-you" {
			return fmt.Sprintf("decisions_update refused: %s is %s, so it stays in needs-you for the person to answer.", d.ID, d.Impact)
		}
	}
	if v, ok := in["blocks"]; ok {
		if _, isText := v.(string); !isText {
			return "decisions_update refused: blocks must be a sentence, or an empty string to clear it."
		}
	}
	if v, ok := in["dependsOn"]; ok {
		ids, isList := v.([]any)
		if !isList {
			return "decisions_update refused: dependsOn must be a list of decision ids."
		}
		known := map[string]*store.Decision{}
		for _, x := range all {
			known[x.ID] = x
		}
		for _, id := range ids {
			s, _ := id.(string)
			if s == d.ID {
				return fmt.Sprintf("decisions_update refused: dependsOn %s: a decision cannot depend on itself.", s)
			}
			if _, ok := known[s]; !ok {
				return fmt.Sprintf("decisions_update refused: dependsOn %s: no such decision in this session. decisions_list shows its open ones.", jsString(id, true))
			}
		}
		var reaches func(from string, seen map[string]bool) bool
		reaches = func(from string, seen map[string]bool) bool {
			if from == d.ID {
				return true
			}
			if seen[from] {
				return false
			}
			seen[from] = true
			if x := known[from]; x != nil {
				for _, next := range x.DependsOn {
					if reaches(next, seen) {
						return true
					}
				}
			}
			return false
		}
		for _, id := range ids {
			if s := id.(string); reaches(s, map[string]bool{}) {
				return fmt.Sprintf("decisions_update refused: dependsOn %s: that would make a loop, %s already depends on %s.", s, s, d.ID)
			}
		}
	}
	// The number of the first added option: before Not sure on a new finding.
	first := len(d.Options) + 1
	if notSureLast {
		first = len(d.Options)
	}
	for i, o := range added {
		if label, _ := field(o, "label"); isBlank(label) {
			return fmt.Sprintf("decisions_update refused: option %d has no label.", first+i)
		}
		// A decision made under the new rules says what each option leads to.
		if notSureLast || d.Checked != "" {
			if changes, _ := field(o, "changes"); isBlank(changes) {
				return fmt.Sprintf("decisions_update refused: option %d has no changes. Say what you will do next if it's picked, and call again.", first+i)
			}
		}
		if bad := runRefusal("decisions_update", o, first+i); bad != "" {
			return bad
		}
	}
	recOption, _ := field(in["recommendation"], "option")
	if bad := caseRefusal("decisions_update", added, first, recOption); bad != "" {
		return bad
	}
	total := len(d.Options) + len(added)
	if total > 12 {
		return "decisions_update refused: a decision has at most 12 options."
	}
	if in.has("recommendation") {
		claudes := total
		if notSureLast {
			claudes--
		}
		if n, ok := whole(recOption); !ok || n < 1 || n > claudes {
			bad := fmt.Sprintf("decisions_update refused: recommendation.option must be a number from 1 to %d, counting any you add in this call.", claudes)
			if notSureLast {
				bad += fmt.Sprintf(" %q stays last and can't be recommended.", notSure.label)
			}
			return bad
		}
		if reason, _ := field(in["recommendation"], "reason"); isBlank(reason) {
			return "decisions_update refused: recommendation.reason is required. Say why in a sentence and call again."
		}
	}
	return ""
}

// withdrawRefusal is why d can't be withdrawn as in asks, or "".
func withdrawRefusal(in input, d *store.Decision) string {
	if isBlank(in["withdraw"]) {
		return "decisions_update refused: withdraw is the reason it isn't needed any more, in one line."
	}
	for _, f := range []string{"problem", "addOptions", "recommendation", "dependsOn", "blocks", "section"} {
		if in.has(f) {
			return "decisions_update refused: withdraw takes the decision off, so give no other change with it (" + f + ")."
		}
	}
	switch d.State {
	case "ready":
		return fmt.Sprintf("decisions_update refused: the person has answered %s, so it can't be withdrawn. Their answer comes to you when they send it.", d.ID)
	case "parked":
		return fmt.Sprintf("decisions_update refused: the person parked %s, so it isn't waiting on them.", d.ID)
	}
	if why := doneUnchecked(d); why != "" {
		return "decisions_update refused: " + why
	}
	return ""
}

// withdraw takes d off for the reason given. Its file stays.
func (c *call) withdraw(d *store.Decision) (string, bool) {
	reason := strings.Join(strings.Fields(trimmed(c.in["withdraw"])), " ")
	d.State, d.WithdrawnBy, d.WithdrawnReason = "withdrawn", store.WithdrawnByClaude, reason
	d.Checking = false
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "claude", Text: "Withdrawn: " + reason, At: now(), SeenByMain: true})
	if err := c.st.Write(d); err != nil {
		return c.failed(err)
	}
	c.changed(d)
	return fmt.Sprintf("Withdrew %s: %s. The person isn't asked about it any more.", d.ID, reason), false
}

// beforeOf is a decision as a revision keeps it: without its revisions and
// thread, an answer the person took back, or what they kept for themselves.
func beforeOf(d *store.Decision) (json.RawMessage, error) {
	b, err := json.Marshal(withoutKept(d))
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	delete(m, "revisions")
	delete(m, "thread")
	delete(m, "takenBack")
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// update applies an update: keeps the version it replaces, adds a ↻ line to
// the thread and writes the file.
func (c *call) update() (string, bool) {
	d, instead := c.find()
	if instead != "" {
		return instead, true
	}
	all, err := c.mine()
	if err != nil {
		return c.failed(err)
	}
	if reason := validateUpdate(c.in, d, all); reason != "" {
		return reason, true
	}
	if c.in.has("withdraw") {
		return c.withdraw(d)
	}
	before, err := beforeOf(d)
	if err != nil {
		return c.failed(err)
	}
	at := now()
	summary := trimmed(c.in["summary"])
	added, _ := c.in["addOptions"].([]any)
	// A finding's "Not sure" stays last: added options go before it.
	var tail []store.Option
	if takesNotSure(d) && len(added) > 0 {
		tail = []store.Option{d.Options[len(d.Options)-1]}
		d.Options = d.Options[:len(d.Options)-1]
	}
	for i, o := range added {
		opt := newOption(o, len(d.Options)+1)
		opt.FromDiscussion = true
		d.Options = append(d.Options, opt)
		if i == len(added)-1 {
			for _, t := range tail {
				// An answer (not sent yet) or a pick on it moves with it.
				was := t.ID
				t.ID = len(d.Options) + 1
				if a := lastAnswer(d); a != nil && a.Option != nil && *a.Option == was {
					moved := t.ID
					a.Option = &moved
				}
				if r := d.Recommendation; r != nil && r.Option == was {
					r.Option = t.ID
				}
				d.Options = append(d.Options, t)
			}
		}
	}
	if len(added) > 0 || c.in["recommendation"] != nil {
		d.ImpactChecked = "" // what was checked isn't what it would do now
	}
	if !isBlank(c.in["problem"]) {
		d.Problem, d.ProblemBy = trimmed(c.in["problem"]), "claude"
	}
	if rec, ok := c.in["recommendation"].(map[string]any); ok {
		n, _ := whole(rec["option"])
		d.Recommendation = &store.Recommendation{Option: n, Reason: trimmed(rec["reason"])}
	}
	if ids, ok := c.in["dependsOn"].([]any); ok {
		d.DependsOn = []string{}
		for _, id := range ids {
			d.DependsOn = append(d.DependsOn, id.(string))
		}
	}
	if c.in.has("blocks") {
		d.Blocks = trimmed(c.in["blocks"])
	}
	if s, ok := c.in["section"].(string); ok {
		if d.AddedAs == "" {
			d.AddedAs = d.Section // from before it was kept: moving it now doesn't change whose it was
		}
		d.Section = s
		if s == "needs-you" {
			d.AddedAs = s // Claude has handed it to the person
		}
	}
	// Changed while it is checked, it isn't taken: it waits for the person
	// in needs-you, whatever section the update gave, and an outcome doesn't
	// settle it, as nothing checked the impact Claude gave it.
	if d.Checking {
		d.Checking, d.Section, d.AddedAs = false, "needs-you", "needs-you"
	}
	revision := len(d.Revisions)
	d.Revisions = append(d.Revisions, store.Revision{At: at, Summary: summary, Before: before})
	d.Thread = append(d.Thread, store.ThreadEntry{Who: "claude", Text: "↻ " + summary, At: at, Revision: &revision, SeenByMain: true})
	if err := c.st.Write(d); err != nil {
		return c.failed(err)
	}
	c.changed(d)
	return fmt.Sprintf("Updated %s: %s. The earlier version is kept in the thread.", d.ID, summary), false
}

// article is a kind with its article: "a go-ahead", "an assumption".
func article(kind string) string {
	if strings.ContainsRune("aeiou", rune(kind[0])) {
		return "an " + kind
	}
	return "a " + kind
}
