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
	pointLine = regexp.MustCompile(`(?i)^point\s+#?(\d{1,2})\s*[.):,]?\s*[-–—]?\s*(\S.*)$`)
	numLine   = regexp.MustCompile(`^\(?(\d{1,2})[.)]\s*[-–—:]?\s*(\S.*)$`)
	rowLine   = regexp.MustCompile(`^\|\s*(\d{1,2})\s*\|\s*(\S.*)$`)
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

// butWords after "done" say that some of it isn't.
var butWords = regexp.MustCompile(`(?i)\b(but|except|apart from|other than|aside from|only|still|not yet|partly|partially|half|however|although|though|unless|until|once|if|when|will|would|should|could|might|pending|remaining|remains|rest of|left|todo|to do|to follow|untested|unfinished|(?:have|has|had|did|do|does|could|was|were|is|are|ca|wo)n['’]t|cannot|next|later|waiting|blocked|needs?|failed|fails|broken)\b`)

// partOf after "done" may say that only some of it is: "done for the login page".
var partOf = regexp.MustCompile(`(?i)^ (with|for|on|up to|as far as)\b`)

// Answers is what reply says of the points 1 to n. A line counts only when it
// starts with the point's number and says how it went in one of words, so a
// numbered list about something else is nearly always left alone. With named
// only "Point 2: done" counts, for a reply to a later message.
func Answers(reply string, n int, named bool) map[int]Answer {
	out := map[int]Answer{}
	var at int // the point the line before was about, 0 for none
	var said State
	put := func(point int, state State, text string) {
		if had, ok := out[point]; ok && less[had.State] <= less[state] {
			return
		}
		out[point] = Answer{state, text}
	}
	for _, l := range linesOf(reply) {
		text := strings.TrimSpace(emphasis.Replace(l.text))
		if l.plain || l.blank {
			at = 0
			continue
		}
		bare := leadMarks.ReplaceAllString(text, "")
		m := pointLine.FindStringSubmatch(bare)
		if m == nil && !named {
			if m = numLine.FindStringSubmatch(bare); m == nil {
				m = rowLine.FindStringSubmatch(bare)
			}
		}
		if m == nil {
			// The rest of a line about a point can take back its "done".
			if at > 0 && said == Done && butWords.MatchString(text) {
				a := out[at]
				out[at] = Answer{Doing, a.Said + " " + text}
				said = Doing
			}
			continue
		}
		at = 0
		point, _ := strconv.Atoi(m[1])
		rest := strings.TrimSpace(strings.Trim(m[2], "| "))
		state, ok := stateOf(rest)
		if point < 1 || point > n || !ok {
			continue
		}
		put(point, state, rest)
		if out[point].State == state {
			at, said = point, state
		}
	}
	return out
}

// stateOf is what text, a line less its number, says of its point: by the word
// it starts with, or the one alone after its last dash or colon ("the map
// jumps - done"). False when it has neither.
func stateOf(text string) (State, bool) {
	text = strings.TrimLeft(text, ticks)
	if s, rest, ok := word(text); ok {
		if s != Done {
			return s, true
		}
		if strings.HasPrefix(rest, "?") {
			return "", false
		}
		if butWords.MatchString(rest) || partOf.MatchString(rest) {
			return Doing, true
		}
		return Done, true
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
	if s == Done && butWords.MatchString(text[:i]) {
		return Doing, true
	}
	return s, true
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
