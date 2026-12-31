package tools

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

// minDetail is the fewest characters (trimmed) checked and ifNothing may be.
const minDetail = 20

var (
	keyRe   = onuse.Pattern(`(^|[^\w-])([A-Z][A-Z0-9]{1,9}-\d+)\b`)
	hashNum = onuse.Pattern(`#\d+\b`)
	reqRe   = onuse.Pattern(`\b(?:PR|MR|ADR)\s*#?\s*\d+\b`)
	dRe     = onuse.Pattern(`\bd\d+\b`)
)

// ticketIn is the ticket, PR or decision number in a title, as written, or
// "" when there is none. A review label such as CR-1 matches too (accepted:
// it is as opaque to a cold reader).
func ticketIn(title string) string {
	for _, m := range keyRe().FindAllStringSubmatch(title, -1) {
		if !standardPrefix[m[2][:strings.Index(m[2], "-")]] {
			return m[2]
		}
	}
	for _, loc := range hashNum().FindAllStringIndex(title, -1) {
		if loc[0] == 0 || !wordOrAmp(title[:loc[0]]) {
			return title[loc[0]:loc[1]]
		}
	}
	if m := reqRe().FindString(title); m != "" {
		return m
	}
	return dRe().FindString(title)
}

// standardPrefix is the key prefixes that name a standard or format, not a
// ticket (UTF-8, SHA-256, ISO-8601), so a title using them passes.
var standardPrefix = map[string]bool{
	"UTF": true, "SHA": true, "ISO": true, "RFC": true, "AES": true, "TLS": true, "SSL": true,
	"HTTP": true, "IPV": true, "UTC": true, "GMT": true, "MD": true, "P": true, "X": true,
}

// wordOrAmp reports whether text ends in a word character or "&", which
// makes a following "#12" part of a word or an HTML entity, not a number.
func wordOrAmp(text string) bool {
	r, _ := utf8.DecodeLastRuneInString(text)
	return r == '&' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// checkedRefusal is why checked is missing or too short, or "".
func checkedRefusal(in input) string {
	if isBlank(in["checked"]) {
		return "decisions_add refused: checked is required. Say what you looked at before asking (the code, other branches, earlier decisions, the running thing) and call again. If checking settled it, don't ask."
	}
	if utf8.RuneCountInString(trimmed(in["checked"])) < minDetail {
		return "decisions_add refused: checked is too short to say what you looked at. Name what you read or ran and what it showed, and call again."
	}
	return ""
}

// ifNothingRefusal is why ifNothing is missing or too short, or "".
func ifNothingRefusal(in input) string {
	const ask = "Say what breaks or stays broken if nobody acts, in the person's terms, and call again."
	if isBlank(in["ifNothing"]) {
		return "decisions_add refused: ifNothing is required. " + ask
	}
	if utf8.RuneCountInString(trimmed(in["ifNothing"])) < minDetail {
		return "decisions_add refused: ifNothing is too short to say what happens if nothing is done. " + ask
	}
	return ""
}

// changesRefusal names every option that doesn't say what happens next, or
// is "".
func changesRefusal(options []any) string {
	var bare []string
	for i, o := range options {
		if changes, _ := field(o, "changes"); isBlank(changes) {
			bare = append(bare, fmt.Sprint(i+1))
		}
	}
	switch n := len(bare); n {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("decisions_add refused: option %s has no changes. Say what you will do next if it's picked, and the command where you'd run one, such as \"I fix the install path on this branch before merging\", and call again.", bare[0])
	default:
		return fmt.Sprintf("decisions_add refused: options %s and %s have no changes. Say what you will do next if each is picked, and the command where you'd run one, such as \"I fix the install path on this branch before merging\", and call again.", strings.Join(bare[:n-1], ", "), bare[n-1])
	}
}

func noRecommendation(kind string) string {
	return fmt.Sprintf("decisions_add refused: recommendation is required for a %s. Give the number of the option you'd pick and why, and call again.", kind)
}

const (
	badPick  = "decisions_add refused: recommendation.option must be the number of one of the options, from 1. Give the one you'd pick, even when it's close, and why in reason."
	noReason = "decisions_add refused: recommendation.reason is required. Say why in a sentence and call again."
)

// These say what each value is for, so an agent that got one wrong can pick
// without going back to the schema.
const (
	kindRefusal   = "decisions_add refused: kind must be one of choice (a pick between options), go-ahead (yes or no to an action), assumption (something you're carrying on with), finding (one problem from a review), question (something only the person knows, with no options), edit (text you've drafted for the person to correct), order (2 to 9 items for the person to rank). For something only the person can do, give go-ahead with isTask true. Fix it and call again."
	impactRefusal = "decisions_add refused: impact must be one of easy-to-undo (can be changed later without anyone noticing), changes-outcome (changes what gets built or how it behaves), hard-to-undo (deleting, spending, a migration on real data), leaves-machine (a push, a PR, a deploy, a message or a ticket update). Give the one that says what it would take to undo, and call again."
)

// requiredTexts is the fields every add gives as text.
var requiredTexts = []string{"title", "scenario", "kind"}

// requiredRefusal is why one of requiredTexts is missing, or "".
func requiredRefusal(in input, f string) string {
	if !isBlank(in[f]) {
		return ""
	}
	switch f {
	case "kind":
		return kindRefusal
	case "scenario":
		if in["isTask"] == true {
			return "decisions_add refused: scenario is required. Write the steps the person takes, and call again."
		}
		return "decisions_add refused: scenario is required. Write one concrete example of what someone sees or does today, such as \"run from a subfolder, it takes eight seconds walking up to the root\", and call again."
	}
	return "decisions_add refused: " + f + " is required. Write it in plain words and call again."
}

// missingFields is the refusal for each field an add must give and doesn't
// (or gives too little of), each as it would be refused on its own.
func missingFields(in input) []string {
	var out []string
	add := func(bad string) {
		if bad != "" {
			out = append(out, bad)
		}
	}
	for _, f := range requiredTexts {
		add(requiredRefusal(in, f))
	}
	if isBlank(in["impact"]) {
		add(impactRefusal)
	}
	add(checkedRefusal(in))
	if in["isTask"] == true {
		return out
	}
	add(ifNothingRefusal(in))
	kind, _ := in["kind"].(string)
	if isDraftOrItems(kind) {
		add(draftRefusal(in))
	}
	if noOptions(kind) || !contains(allKinds, kind) {
		return out
	}
	options, _ := in["options"].([]any)
	if fewest, most, _ := optionRule(kind, false); len(options) < fewest || len(options) > most {
		add(optionCountRefusal(kind))
	} else {
		add(changesRefusal(options))
	}
	switch reason, _ := field(in["recommendation"], "reason"); {
	case !in.has("recommendation") && kind == "choice":
		add(badPick)
	case !in.has("recommendation"):
		add(noRecommendation(kind))
	case isBlank(reason):
		add(noReason)
	}
	return out
}

// joinRefusals is several refusals as one.
func joinRefusals(refusals []string) string {
	const lead = "decisions_add refused: "
	said := make([]string, len(refusals))
	for i, r := range refusals {
		said[i] = strings.TrimPrefix(r, lead)
	}
	return lead + strings.Join(said, " ")
}

// shapeRefusal is why an add is missing what a reader needs, or "": what
// Claude checked, what happens if nothing is done, each option's next step,
// a pick, and a title with no ticket number and one question.
func shapeRefusal(in input) string {
	kind, _ := in["kind"].(string)
	isTask := in["isTask"] == true
	if bad := checkedRefusal(in); bad != "" {
		return bad
	}
	if !isTask {
		if bad := ifNothingRefusal(in); bad != "" {
			return bad
		}
	}
	if !isTask && !noOptions(kind) {
		options, _ := in["options"].([]any)
		if bad := changesRefusal(options); bad != "" {
			return bad
		}
	}
	if !noOptions(kind) && !isTask && !in.has("recommendation") {
		return noRecommendation(kind)
	}
	title := trimmed(in["title"])
	if m := ticketIn(title); m != "" {
		return fmt.Sprintf("decisions_add refused: title has %q. Say what it is in plain words (put the number in sources) and call again.", m)
	}
	if strings.Count(title, "?") > 1 {
		return "decisions_add refused: title asks more than one question. Add one decision per question."
	}
	return ""
}
