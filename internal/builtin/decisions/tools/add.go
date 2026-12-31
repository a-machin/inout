package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
)

// waiting is the states of a decision still waiting for an answer.
var waiting = []string{"open", "live"}

// shortLength is the most characters of a decision's short title.
const shortLength = 28

// Waiting reports whether a decision in state is still waiting for an
// answer: open or live.
func Waiting(state string) bool { return contains(waiting, state) }

// caseRefusal is the refusal for an option whose case is the wrong shape, or
// "". pros and cons are a list of phrases or one string; why, whyNot and
// notChosen are a sentence. recommended is the option the call recommends,
// which can't also say why it wasn't picked.
func caseRefusal(tool string, options []any, firstNumber int, recommended any) string {
	rec, hasRec := recommended.(float64)
	for i, o := range options {
		number := firstNumber + i
		for _, f := range []string{"pros", "cons"} {
			v, ok := field(o, f)
			if !ok {
				continue
			}
			if _, isText := v.(string); isText {
				continue
			}
			list, isList := v.([]any)
			bad := !isList
			for _, item := range list {
				if _, isText := item.(string); !isText {
					bad = true
				}
			}
			if bad {
				return fmt.Sprintf("%s refused: option %d %s must be a list of short phrases (strings), or left out.", tool, number, f)
			}
		}
		for _, f := range []string{"why", "whyNot", "notChosen"} {
			if v, ok := field(o, f); ok {
				if _, isText := v.(string); !isText {
					return fmt.Sprintf("%s refused: option %d %s must be a sentence (a string), or left out.", tool, number, f)
				}
			}
		}
		notChosen, _ := field(o, "notChosen")
		if hasRec && rec == float64(number) && !isBlank(notChosen) {
			return fmt.Sprintf("%s refused: option %d is the recommended one, so it has no notChosen. Leave it out, or give it to the options you didn't recommend.", tool, number)
		}
	}
	return ""
}

// phrases is a list of phrases or one phrase, trimmed, the empty ones dropped.
func phrases(v any) []string {
	var list []any
	switch x := v.(type) {
	case string:
		list = []any{x}
	case []any:
		list = x
	}
	var out []string
	for _, item := range list {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

// runRefusal is why an option's run is refused, or "": it must be a string on
// one line.
func runRefusal(tool string, o any, number int) string {
	run, ok := field(o, "run")
	if !ok {
		return ""
	}
	text, isText := run.(string)
	if !isText {
		return fmt.Sprintf("%s refused: option %d run must be a string, or left out.", tool, number)
	}
	if strings.ContainsAny(text, "\r\n") {
		return tool + " refused: run is one line. Put the command on one line."
	}
	return ""
}

// newOption is an option Claude gave, numbered id: its label and changes
// trimmed, its pros, cons and notChosen trimmed with the empty ones dropped.
// An older caller's why is a pro, whyNot a con.
func newOption(o any, id int) store.Option {
	label, _ := field(o, "label")
	changes, _ := field(o, "changes")
	why, _ := field(o, "why")
	pros, _ := field(o, "pros")
	whyNot, _ := field(o, "whyNot")
	cons, _ := field(o, "cons")
	notChosen, _ := field(o, "notChosen")
	run, _ := field(o, "run")
	opt := store.Option{ID: id, Label: trimmed(label)}
	if !isBlank(run) {
		opt.Run = trimmed(run)
	}
	if !isBlank(changes) {
		opt.Changes = trimmed(changes)
	}
	opt.Pros = append(phrases(why), phrases(pros)...)
	opt.Cons = append(phrases(whyNot), phrases(cons)...)
	if !isBlank(notChosen) {
		opt.NotChosen = trimmed(notChosen)
	}
	return opt
}

// sourcesOf is the sources Claude gave, or false when they aren't a list of
// { label, path }.
func sourcesOf(v any) ([]store.Source, bool) {
	if v == nil {
		return []store.Source{}, true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var out []store.Source
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, false
	}
	return out, true
}

var waitings = []string{"blocked", "carrying-on"}

// contextFrom is the part of a session record a decision keeps a copy of, or
// nil when there is no record or nothing in it to copy.
func contextFrom(r *store.SessionRecord) *store.Context {
	if r == nil {
		return nil
	}
	ctx := &store.Context{Title: r.Title, Summary: r.Summary}
	if r.Now != nil {
		ctx.Now = r.Now.Text
	}
	for _, item := range r.Plan {
		if item.Status != "active" {
			continue
		}
		ctx.Step = item.Text
		for _, s := range item.Steps {
			if s.Status == "active" {
				ctx.Step = s.Text
				break
			}
		}
		break
	}
	if *ctx == (store.Context{}) {
		return nil
	}
	return ctx
}

// validateAdd is the refusal text for a malformed add, or "" when it's fine.
func validateAdd(in input, existingIDs []string) string {
	// Two or more fields missing are named in one refusal. With one, the
	// checks below name it in their own order.
	if missing := missingFields(in); len(missing) > 1 {
		return joinRefusals(missing)
	}
	for _, f := range requiredTexts {
		if bad := requiredRefusal(in, f); bad != "" {
			return bad
		}
	}
	if !isOneOf(in["kind"], allKinds) {
		return kindRefusal
	}
	if !isOneOf(in["impact"], impacts) {
		return impactRefusal
	}
	if p := validateProblem(in, "decisions_add"); p != "" {
		return p
	}
	if in.has("waiting") {
		if !isOneOf(in["waiting"], waitings) {
			return "decisions_add refused: waiting must be one of blocked (say what can't go on in blocks), carrying-on (with your recommendation meanwhile)."
		}
		if in["waiting"] == "blocked" && isBlank(in["blocks"]) {
			return "decisions_add refused: waiting is blocked, so say what can't go on in blocks"
		}
	}
	kind := in["kind"].(string)
	isTask := in["isTask"] == true
	if in.has("section") && !isOneOf(in["section"], sections) {
		return "decisions_add refused: " + sectionHelp
	}
	if isTask && kind != "go-ahead" {
		return "decisions_add refused: isTask needs kind go-ahead. The options are Done and Can't do it, filled in for you."
	}
	if isDraftOrItems(kind) && in.has("section") && in["section"] != "needs-you" {
		return fmt.Sprintf("decisions_add refused: %s is always in needs-you, as it's for the person to do. Leave section out.", article(kind))
	}
	if isTask && in.has("section") && in["section"] != "needs-you" {
		return "decisions_add refused: a task is always in needs-you. Leave section out."
	}
	if bad := draftRefusal(in); bad != "" {
		return bad
	}
	recOption, _ := field(in["recommendation"], "option")
	recReason, _ := field(in["recommendation"], "reason")
	if isTask || noOptions(kind) {
		if in.has("options") {
			what := article(kind) + " has no options"
			if isTask {
				numbered := make([]string, len(fixedOptions["task"]))
				for i, o := range fixedOptions["task"] {
					numbered[i] = fmt.Sprintf("%d %s", i+1, o.label)
				}
				what = fmt.Sprintf("the options of a task are fixed (%s)", strings.Join(numbered, ", "))
			}
			return "decisions_add refused: options: " + what + ". Leave options out and call again."
		}
		if in.has("recommendation") {
			who := article(kind)
			if isTask {
				who = "a task"
			}
			return "decisions_add refused: recommendation: " + who + " has none. Leave it out and call again."
		}
	} else {
		fewest, most, _ := optionRule(kind, isTask)
		if kind != "choice" {
			// What Claude checked comes before its options, so an old-shaped
			// call is told about checked first.
			if bad := checkedRefusal(in); bad != "" {
				return bad
			}
		}
		options, ok := in["options"].([]any)
		if !ok || len(options) < fewest || len(options) > most {
			return optionCountRefusal(kind)
		}
		for i, o := range options {
			if label, _ := field(o, "label"); isBlank(label) {
				return fmt.Sprintf("decisions_add refused: option %d has no label.", i+1)
			}
			if bad := runRefusal("decisions_add", o, i+1); bad != "" {
				return bad
			}
		}
		if bad := caseRefusal("decisions_add", options, 1, recOption); bad != "" {
			return bad
		}
		// A kind but choice leaves a missing recommendation to shapeRefusal.
		if kind == "choice" || in.has("recommendation") {
			if n, ok := whole(recOption); !ok || n < 1 || n > len(options) {
				return badPick
			}
			if isBlank(recReason) {
				return noReason
			}
		}
	}
	if v := in["dependsOn"]; v != nil {
		ids, ok := v.([]any)
		if !ok {
			return "decisions_add refused: dependsOn must be a list of decision ids."
		}
		for _, id := range ids {
			if s, isText := id.(string); !isText || !contains(existingIDs, s) {
				return fmt.Sprintf("decisions_add refused: dependsOn %s: no such decision in this session. decisions_list shows its open ones.", jsString(id, true))
			}
		}
	}
	if _, ok := sourcesOf(in["sources"]); !ok {
		return "decisions_add refused: sources must be a list of { label, path }."
	}
	return shapeRefusal(in)
}

// supersedesRefusal is why supersedes can't name that decision, or "" when it
// can: only this session's, and only one still standing.
func supersedesRefusal(in input, decisions []*store.Decision) string {
	id, ok := in["supersedes"]
	if !ok {
		return ""
	}
	var d *store.Decision
	if s, isText := id.(string); isText {
		for _, x := range decisions {
			if x.ID == s {
				d = x
			}
		}
	}
	if d == nil {
		return fmt.Sprintf("decisions_add refused: supersedes %s: no such decision in this session. decisions_list shows its open ones.", jsString(id, true))
	}
	if d.State == "superseded" || d.State == "withdrawn" {
		return fmt.Sprintf("decisions_add refused: supersedes %s: it is already %s.", d.ID, d.State)
	}
	if d.State == store.StateClarityCheck {
		return fmt.Sprintf("decisions_add refused: %s is still being checked for clarity. Wait for it to settle (at most 20 seconds), then add again.", d.ID)
	}
	if why := doneUnchecked(d); why != "" {
		return fmt.Sprintf("decisions_add refused: supersedes %s: %s", d.ID, why)
	}
	return ""
}

// step is the calling session's step: its own, or its project's.
func (c *call) step() threshold.Step {
	if c.env.Steps == nil {
		return threshold.DefaultStep
	}
	return c.env.Steps.For(c.req.Tab, c.req.ProjectID)
}

// add adds a decision. One whose impact is under the project's step is
// checked before it is taken as Claude's call (see Env.Check), and waits for
// the user meanwhile.
func (c *call) add() (string, bool) {
	decisions, err := c.mine()
	if err != nil {
		return c.failed(err)
	}
	ids := make([]string, len(decisions))
	for i, d := range decisions {
		ids[i] = d.ID
	}
	reason := validateAdd(c.in, ids)
	if reason == "" {
		reason = supersedesRefusal(c.in, decisions)
	}
	if reason == "" {
		reason = askStepRefusal(c.in, c.step())
	}
	if reason != "" {
		return reason, true
	}
	// An unreadable record counts as none: decisions_session writes a fresh one.
	record, err := store.ReadSession(c.st.Dir(), c.req.Session)
	if err != nil || record == nil {
		return noRecordRefusal, true
	}
	// The same question as one open or lately answered in this project's store
	// is refused, unless it names that one as what it follows up or replaces.
	if everything, _, err := c.st.All(); err == nil {
		supersedes, _ := c.in["supersedes"].(string)
		skip := NamedEarlier(trimmed(c.in["followsUp"]), supersedes)
		if reason, id := duplicate(everything, c.req.Session, trimmed(c.in["title"]), skip, time.Now()); reason != "" {
			return reason + ReadIn(c.st, id, c.req.Session), true
		}
	}
	short, _ := c.in["short"].(string)
	short = strings.TrimSpace(short)
	if utf8.RuneCountInString(short) > shortLength {
		return "decisions_add refused: short is the title in at most 28 characters, such as \"Toast length\".", true
	}
	kind := c.in["kind"].(string)
	isTask := c.in["isTask"] == true
	d := &store.Decision{
		Kind:      kind,
		Title:     trimmed(c.in["title"]),
		Short:     short,
		Scenario:  trimmed(c.in["scenario"]),
		Options:   []store.Option{},
		IsTask:    isTask,
		Session:   c.req.Session,
		Tab:       c.req.Tab,
		Project:   c.req.Project,
		ProjectID: c.req.ProjectID,
		Impact:    c.in["impact"].(string),
		Section:   "needs-you",
	}
	d.AskStep, _ = whole(c.in["askStep"])
	if !isBlank(c.in["group"]) {
		d.Group = trimmed(c.in["group"])
	}
	d.Checked = trimmed(c.in["checked"])
	d.IfNothing = trimmed(c.in["ifNothing"])
	d.ForWhom = trimmed(c.in["forWhom"])
	d.FollowsUp = trimmed(c.in["followsUp"])
	if !isBlank(c.in["problem"]) {
		d.Problem, d.ProblemBy = trimmed(c.in["problem"]), "claude"
	}
	if isTask {
		for i, o := range fixedOptions["task"] {
			d.Options = append(d.Options, store.Option{ID: i + 1, Label: o.label, Changes: o.changes})
		}
	} else if !noOptions(kind) {
		for i, o := range c.in["options"].([]any) {
			d.Options = append(d.Options, newOption(o, i+1))
		}
		if _, _, appendNotSure := optionRule(kind, isTask); appendNotSure {
			d.Options = append(d.Options, store.Option{ID: len(d.Options) + 1, Label: notSure.label, Changes: notSure.changes})
		}
	}
	switch kind {
	case kinds.Edit:
		text, _ := c.in["draft"].(string)
		d.Draft = kinds.Tidy(text)
	case kinds.Order:
		d.Items = itemsOf(c.in["items"])
	}
	nameAskStep(d, c.step())
	if rec, ok := c.in["recommendation"].(map[string]any); ok {
		n, _ := whole(rec["option"])
		d.Recommendation = &store.Recommendation{Option: n, Reason: trimmed(rec["reason"])}
	}
	d.Sources, _ = sourcesOf(c.in["sources"])
	d.DependsOn = []string{}
	if list, ok := c.in["dependsOn"].([]any); ok {
		for _, id := range list {
			d.DependsOn = append(d.DependsOn, id.(string))
		}
	}
	if !isBlank(c.in["blocks"]) {
		d.Blocks = trimmed(c.in["blocks"])
	}
	if w, ok := c.in["waiting"].(string); ok {
		d.Waiting = w
	}
	d.Context = contextFrom(record)
	if id, ok := c.in["supersedes"].(string); ok {
		d.Supersedes = id
	}
	if s, ok := c.in["section"].(string); ok {
		d.Section = s
	}
	d.AddedAs = d.Section
	// With a clarity check, the decision waits in clarity-check and nothing
	// else happens until the check settles it: the one it replaces stays
	// standing, and the impact check isn't started.
	if c.env.Clarity != nil {
		d.State = store.StateClarityCheck
		if err := c.st.Add(d); err != nil {
			return c.failed(err)
		}
		c.changed(d)
		c.wait = c.env.Clarity(c.st.Dir(), d.ID)
		return ClarityWaitText(d.ID), false
	}
	// One the step would take is checked first, and waits for the user until the
	// check says it can be taken.
	checking := c.env.Check != nil && threshold.Takes(c.step(), d)
	if checking {
		d.Checking, d.Section = true, "needs-you"
	}
	if err := c.st.Add(d); err != nil {
		return c.failed(err)
	}
	replaced, err := Supersede(c.st, d)
	if err != nil {
		return c.failed(err)
	}
	if replaced != nil {
		c.changed(replaced)
	}
	c.changed(d)
	if checking {
		c.env.Check(c.st.Dir(), d.ID)
		return CheckingText(d.ID), false
	}
	open := 1
	for _, x := range decisions {
		if Waiting(x.State) && (replaced == nil || x.ID != replaced.ID) {
			open++
		}
	}
	return AddedText(d.ID, open), false
}

// noRecordRefusal is add's refusal for a session with no record (or one that
// can't be read), so there would be no context beside the decision.
const noRecordRefusal = "decisions_add refused: this session has no record, so the person would see no context beside the decision. Call decisions_session first, then add it again."

// AddedText is add's reply for a decision now waiting in the pane, with the
// number of the session's decisions waiting.
func AddedText(id string, open int) string {
	return fmt.Sprintf("Added %s to the pane. %d open.", id, open)
}

// CheckingText is add's reply for a decision the impact check is reading
// before it is taken as Claude's call.
func CheckingText(id string) string {
	return fmt.Sprintf("Added %s. It's being checked before it's taken as your call; carry on with other work, and the result arrives with a hook.", id)
}

// ClarityWaitText is the reply for a decision the clarity check hasn't
// settled by the time the call replies.
func ClarityWaitText(id string) string {
	return fmt.Sprintf("Added %s. It's being checked for clarity; if it's sent back you'll hear why in a note.", id)
}

// Supersede marks the decision d replaces as superseded by it, with a line
// in its thread, and returns it. It returns nil when d replaces nothing, or
// the one it names is already superseded or withdrawn, or Claude has acted on it
// unchecked since d was added, so it stays with the person.
func Supersede(st *store.Store, d *store.Decision) (*store.Decision, error) {
	if d.Supersedes == "" {
		return nil, nil
	}
	replaced, err := st.Read(d.Supersedes)
	if err != nil {
		return nil, err
	}
	if replaced.State == "superseded" || replaced.State == "withdrawn" || doneUnchecked(replaced) != "" {
		return nil, nil
	}
	replaced.State = "superseded"
	replaced.SupersededBy = d.ID
	replaced.Thread = append(replaced.Thread, store.ThreadEntry{Who: "claude", Text: fmt.Sprintf("Replaced by %s, %s.", d.ID, d.Title), At: now()})
	if err := st.Write(replaced); err != nil {
		return nil, err
	}
	return replaced, nil
}

// Take takes d as Claude's call under step: answered with the recommended
// option and sent, in claudes-call. It is what a passed check does. It
// returns the option as Claude is told it ("option 1, Project root").
func Take(d *store.Decision, step threshold.Step) string {
	option := d.Recommendation.Option
	take(d, step, store.Answer{Option: &option})
	label := ""
	for _, o := range d.Options {
		if o.ID == option {
			label = o.Label
		}
	}
	return fmt.Sprintf("option %d, %s", option, label)
}

// take settles d as Claude's call with answer a.
func take(d *store.Decision, step threshold.Step, a store.Answer) {
	number := int(step)
	a.AnsweredAt = now()
	d.State = "sent"
	d.Section = "claudes-call"
	d.DecidedBy = "claude"
	d.Step = &number
	d.Answer = &a
	d.SentAt = a.AnsweredAt
	d.TakenAt = a.AnsweredAt
	d.Checking = false
}
