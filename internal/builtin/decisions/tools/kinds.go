package tools

import (
	"fmt"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/kinds"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// fixedOption is an option the tool fills in.
type fixedOption struct{ label, changes string }

// The options of every kind but choice and question.
// The tool fills them, so the keys and the labels can't drift apart.
var fixedOptions = map[string][]fixedOption{
	"go-ahead": {
		{"Yes", "Claude goes ahead"},
		{"No", "Claude does not do it"},
	},
	"assumption": {
		{"Right", "Claude carries on as it assumed"},
		{"Wrong", "Claude stops relying on it and asks what is right"},
	},
	"finding": {
		{"Agree", "it is a real problem and Claude acts on it"},
		{"Already decided", "it was settled earlier, so Claude drops it"},
		{"Disagree", "it is not a problem, so Claude drops it"},
		{"Not sure", "Claude leaves it open for you to come back to"},
	},
	"task": {
		{"Done", "Claude carries on"},
		{"Can't do it", "Claude asks what to do instead"},
	},
}

// fixedOptionsFor is the options the tool fills in for a kind, or nil when
// Claude writes them (choice) or there are none (question).
func fixedOptionsFor(kind string, isTask bool) []fixedOption {
	if isTask {
		return fixedOptions["task"]
	}
	if kind == "choice" || noOptions(kind) {
		return nil
	}
	return fixedOptions[kind]
}

// notSure is the option the tool appends after a finding's options, so the
// person can ask Claude to explain more.
var notSure = fixedOption{"Not sure, explain more", "Claude explains in the pane and asks again"}

// optionRule is how many options Claude gives for a kind (min to max) and
// whether the tool appends notSure after them. Tasks and questions take none.
func optionRule(kind string, isTask bool) (min, max int, appendNotSure bool) {
	if isTask {
		return 0, 0, false
	}
	switch kind {
	case "finding":
		return 2, 11, true
	case "go-ahead", "assumption":
		return 2, 2, false
	case "question", kinds.Edit, kinds.Order:
		return 0, 0, false
	}
	return 1, 12, false
}

// optionCountRefusal is the refusal for a kind's options count.
func optionCountRefusal(kind string) string {
	switch kind {
	case "finding":
		return "decisions_add refused: a finding needs 2 to 11 options, each saying what happens next."
	case "go-ahead":
		return "decisions_add refused: a go-ahead needs exactly 2 options: going ahead first, holding off second."
	case "assumption":
		return "decisions_add refused: an assumption needs exactly 2 options: carrying on as assumed first, changing course second."
	}
	return "decisions_add refused: options needs 1 to 12. Split a bigger choice into two decisions."
}

var (
	allKinds = []string{"choice", "go-ahead", "assumption", "finding", "question", kinds.Edit, kinds.Order}
	sections = []string{"needs-you", "claudes-call", "already-decided"}
	impacts  = []string{"easy-to-undo", "changes-outcome", "hard-to-undo", "leaves-machine"}
)

// sectionHelp says what section takes, for its refusals.
const sectionHelp = "section must be one of needs-you (the person decides), claudes-call (you would), already-decided (an earlier answer or the code settles it)."

// problemMax is the longest problem line, in characters.
const problemMax = 140

// validateProblem is the refusal for a problem field, or "" when it's fine
// or not given.
func validateProblem(in input, tool string) string {
	v, ok := in["problem"]
	if !ok {
		return ""
	}
	s, isText := v.(string)
	if !isText {
		return tool + " refused: problem must be one line of text."
	}
	if jsLength(strings.TrimSpace(s)) > problemMax {
		return fmt.Sprintf("%s refused: problem is at most %d characters. Say what the decision is about in one shorter line.", tool, problemMax)
	}
	return ""
}

// takesNotSure reports whether a decision was made under the rule that Claude
// gives a finding's options and the tool appends notSure last. An older
// finding has the fixed Agree/Disagree options instead.
func takesNotSure(d *store.Decision) bool {
	if d.Kind != "finding" || d.IsTask || len(d.Options) == 0 {
		return false
	}
	return d.Options[len(d.Options)-1].Label == notSure.label
}
