package points

import (
	"regexp"
	"strconv"
	"strings"
)

// State is what a session says of a point, "" when it has said nothing.
type State string

const (
	NotDone   State = "not-done"
	Doing     State = "doing"
	Disagreed State = "disagreed"
	Done      State = "done"
)

// Settled reports whether nothing more is to come of a point.
func (s State) Settled() bool { return s == Done || s == Disagreed }

// less is how little each state claims. Of two lines about one point the one
// that claims less is taken.
var less = map[State]int{NotDone: 1, Doing: 2, Disagreed: 3, Done: 4}

// Answer is what a reply says of one point.
type Answer struct {
	State State
	Said  string // the line, less its number
}

var (
	pointLine = regexp.MustCompile(`(?i)^point\s+#?([a-z]?)(\d{1,2})\s*[.):,]?\s+(?:[-–—]\s*)?(\S.*)$`)
	numLine   = regexp.MustCompile(`^\(?()(\d{1,2})[.)]\s+(?:[-–—:]\s*)?(\S.*)$`)
	rowLine   = regexp.MustCompile(`^\|\s*()(\d{1,2})\s*\|\s*(\S.*)$`)
	leadMarks = regexp.MustCompile(`^(?:[#\-*•]+\s+)+`)
	emphasis  = strings.NewReplacer("**", "", "__", "", "`", "")
	ticks     = "✓✔✅☑️ "
)

// words is what a line can say of its point, longest first where one starts
// another.
var words = []struct {
	word  string
	state State
}{
	{"not done", NotDone}, {"not yet", NotDone}, {"not started", NotDone},
	{"partly done", Doing}, {"partially done", Doing}, {"half done", Doing}, {"nearly done", Doing}, {"almost done", Doing},
	{"being done", Doing}, {"in progress", Doing}, {"doing", Doing},
	{"disagreed", Disagreed}, {"disagree", Disagreed},
	{"done", Done}, {"answered", Done},
}

// doubt in what goes with "done" says that some of it isn't, or might not be.
// It's wide on purpose: a point shown as being done costs the user a look, and
// one wrongly ticked costs them the point.
var doubt = regexp.MustCompile(`(?i)\b(but|except|excluding|apart from|other than|aside from|only|just|still|yet|no|not|nothing|none|never|without|minus|less|partly|partially|partial|half|most|mostly|some|part|however|although|though|unless|until|once|if|when|after|before|as soon as|by|tomorrow|tonight|soon|will|would|should|could|might|may|maybe|probably|pending|remaining|remains|rest|left|todo|to do|to follow|untested|unverified|unfinished|incomplete|(?:have|has|had|did|do|does|could|would|should|was|were|is|are|ca|wo)n['’]t|cannot|next|later|waiting|awaiting|in progress|being done|doing|ongoing|working on|under way|underway|coming|to come|halfway|almost|nearly|started|starting|first|so far|blocked|needs?|failed|fails|fail|failing|broken|breaks|reverted|undone|undid|missing|skipped|open|or)\b|\d+ ?(?:of|/|out of) ?\d+|\d ?%|\?|…$`)

// partOf after "done" may say that only some of it is: "done for the login page".
var partOf = regexp.MustCompile(`(?i)^[\s\-–—:(,.]*(with|for|on|in|up to|as far as)\b`)

// inCommit after "done" is where it was: "done in abc1234".
var inCommit = regexp.MustCompile(`(?i)^ in (commit )?[0-9a-f]{7,40}\b`)

// another is a second number in what is said of a point, so what is said may be
// of that one.
var another = regexp.MustCompile(`(?i)(^|\s)\(?\d{1,2}[.):]\s|\bpoints?\s+#?[a-z]?\d`)

// Answers is what reply says of the points 1 to n. A line counts only when it
// starts with the point's number and says how it went in one of words, so a
// numbered list about something else is nearly always left alone. tag is the
// letter the list goes by, so "Point B2: done" is always about the list called
// B. With named nothing else counts, for a reply that may be about another
// message.
func Answers(reply string, n int, tag string, named bool) map[int]Answer {
	out := map[int]Answer{}
	at, under := 0, 0 // the point the lines before are about, 0 for none, and how far in its line was
	gap := false      // there was a blank line since
	// after is what a paragraph after a point's line says against its "done".
	// It only counts with another point's line below it: after the last, a
	// paragraph is about all of them, or none.
	after, about := "", 0
	doubted := func(point int, text string) {
		if a := out[point]; a.State == Done {
			out[point] = Answer{Doing, a.Said + " " + text}
		}
	}
	put := func(point int, state State, text string) {
		if had, ok := out[point]; ok && less[had.State] <= less[state] {
			return
		}
		out[point] = Answer{state, text}
	}
	for _, l := range linesOf(reply) {
		if l.blank {
			gap = true
			continue
		}
		if l.plain {
			continue
		}
		text := strings.TrimSpace(emphasis.Replace(l.text))
		bare := leadMarks.ReplaceAllString(text, "")
		m := pointLine.FindStringSubmatch(bare)
		if m != nil && !strings.EqualFold(m[1], tag) && (named || m[1] != "") {
			if after != "" {
				doubted(about, after)
			}
			at, after, about = 0, "", 0
			continue // another list's
		}
		if m == nil && !named {
			if m = numLine.FindStringSubmatch(bare); m == nil {
				m = rowLine.FindStringSubmatch(bare)
			}
		}
		if m == nil && named && l.indent <= under {
			other := numLine.FindStringSubmatch(bare)
			if other == nil {
				other = rowLine.FindStringSubmatch(bare)
			}
			if other != nil {
				if _, ok := stateOf(strings.TrimSpace(strings.Trim(other[3], "| "))); ok {
					at = 0 // the newest list's, which goes by bare numbers
					continue
				}
			}
		}
		// What is under a point's line, further in or straight after it, is
		// about it too, and can take back its "done".
		if at > 0 && (l.indent > under || m == nil && (!gap || l.bullet)) {
			if doubt.MatchString(text) {
				doubted(at, text)
			}
			continue
		}
		if m == nil {
			if at > 0 {
				about = at
			}
			if about > 0 && after == "" && doubt.MatchString(text) {
				after = text
			}
			at, gap = 0, false
			continue
		}
		point, _ := strconv.Atoi(m[2])
		if after != "" && point > about { // a lower one starts another list
			doubted(about, after)
		}
		at, gap, after, about = 0, false, "", 0
		if point < 1 || point > n {
			continue
		}
		rest := strings.TrimSpace(strings.Trim(m[3], "| "))
		if state, ok := stateOf(rest); ok {
			put(point, state, rest)
			at, under = point, l.indent
		}
	}
	return out
}

// stateOf is what text, a line less its number, says of its point: by the word
// it starts with, or the one alone after its last dash or colon ("the map
// jumps - done"). False when it has neither, or it isn't certain.
func stateOf(text string) (State, bool) {
	text = strings.TrimLeft(text, ticks)
	if another.MatchString(text) {
		return "", false
	}
	if s, rest, ok := word(text); ok {
		if s != Done {
			return s, true
		}
		return doneWith(rest)
	}
	i, size := -1, 0
	for _, by := range []string{" - ", " – ", " — ", ": ", " | "} {
		if at := strings.LastIndex(text, by); at > i {
			i, size = at, len(by)
		}
	}
	if i < 0 {
		return "", false
	}
	s, rest, ok := word(strings.TrimLeft(text[i+size:], ticks))
	if !ok || strings.Trim(rest, ".! ") != "" {
		return "", false
	}
	if s == Done && doubt.MatchString(text[:i]) {
		return Doing, true
	}
	return s, true
}

// doneWith is the state of a point said to be done, by what follows the word.
// Only an end, or a stop of some kind, leaves it certain: "done button" isn't.
func doneWith(rest string) (State, bool) {
	where := inCommit.FindString(rest)
	rest = rest[len(where):]
	switch {
	case strings.HasPrefix(rest, "?"):
		return "", false
	case partOf.MatchString(rest):
		return Doing, true
	}
	after := strings.TrimLeft(rest, " ")
	at := doubt.FindStringIndex(after)
	switch {
	case after != "" && !strings.ContainsRune(".,:;!(|-–—", []rune(after)[0]):
		if at != nil && at[0] == 0 { // "done except the header"
			return Doing, true
		}
		return "", false
	case at != nil:
		return Doing, true
	}
	return Done, true
}

// word is the state text starts with, and what follows it.
func word(text string) (State, string, bool) {
	low := strings.ToLower(text)
	for _, w := range words {
		if !strings.HasPrefix(low, w.word) {
			continue
		}
		rest := text[len(w.word):]
		if rest == "" || strings.ContainsRune(" .,:;!?()|-–—/", []rune(rest)[0]) {
			return w.state, rest, true
		}
	}
	return "", "", false
}
