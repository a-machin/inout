package work

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// SummaryMax is the most characters of a post's summary that are kept.
const SummaryMax = 200

// shortSentence is how short a first sentence has to be for the next to go
// with it: "Done." says too little alone.
const shortSentence = 16

var (
	mdLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)\s]*\)`)
	mdStart = regexp.MustCompile(`^(?:#{1,6}\s+|[-*+]\s+|\d+[.)]\s+|>\s*|[+-]\s)+`)
	// mdEm is *one* or _one_ with nothing but spaces and punctuation outside,
	// so snake_case and 2*3*4 stay.
	mdEm     = regexp.MustCompile(`(^|[\s("'])[*_]([^\s*_](?:[^*_]*[^\s*_])?)[*_]($|[\s.,:;!?)"'])`)
	sentence = regexp.MustCompile(`[.!?]["')]?\s+["'(]?[\p{Lu}\d]`)
)

// Headline is what the post says on one line, in plain text: its summary, or
// for a post without one its first sentence, without markdown or the name of
// who wrote it in front.
func (p Post) Headline() string {
	if s := OneLine(p.Summary); s != "" {
		return cut(s)
	}
	var said string
	for _, l := range strings.Split(p.Text, "\n") {
		in := strings.TrimSpace(l)
		if strings.HasPrefix(in, "```") || strings.HasPrefix(in, "~~~") {
			continue
		}
		heading := strings.HasPrefix(in, "#")
		l = plainLine(in)
		if l == "" {
			continue
		}
		if said == "" {
			l = p.withoutName(l)
		}
		said = strings.TrimSpace(said + " " + l)
		if heading && !strings.HasSuffix(said, ":") {
			said += ":"
		}
		if !strings.HasSuffix(said, ":") {
			break // else it only says what is coming
		}
	}
	said = strings.TrimSuffix(said, ":")
	for _, at := range sentence.FindAllStringIndex(said, -1) {
		end := at[0] + strings.IndexFunc(said[at[0]:], unicode.IsSpace)
		if len([]rune(said[:end])) >= shortSentence {
			said = said[:end]
			break
		}
	}
	return cut(said)
}

// withoutName is line without who wrote it in front: "main: " or, for 6P1,
// "6P: ", and either with who it's to ("6P to main: ").
func (p Post) withoutName(line string) string {
	name, rest, ok := strings.Cut(line, ":")
	if !ok || p.From.Key == "" || strings.TrimSpace(rest) == "" {
		return line
	}
	name, _, _ = strings.Cut(name, " to ")
	if name == p.From.Key || name != "" && isWorkstream(name) && isSessionOf(p.From.Key, name) {
		return strings.TrimSpace(rest)
	}
	return line
}

// plainLine is a line of markdown without its marks.
func plainLine(l string) string {
	l = mdStart.ReplaceAllString(OneLine(l), "")
	l = mdLink.ReplaceAllString(l, "$1")
	l = strings.NewReplacer("**", "", "__", "", "`", "").Replace(l)
	return strings.TrimSpace(mdEm.ReplaceAllString(l, "$1$2$3"))
}

// OneLine is s on one line, with nothing in it a terminal would act on.
func OneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, ansi.Strip(s))
	return strings.Join(strings.Fields(s), " ")
}

// cut is s, or as many of its words as SummaryMax characters hold.
func cut(s string) string {
	r := []rune(s)
	if len(r) <= SummaryMax {
		return s
	}
	s = string(r[:SummaryMax-1])
	if i := strings.LastIndex(s, " "); i > 0 {
		s = s[:i]
	}
	return s + "…"
}

// Woke is whether the post is InOut's own note that it woke a session: a
// record of what it did, with nothing in it for a reader.
func (p Post) Woke() bool {
	return p.From.Key == "InOut" && p.From.Tab == "" && p.Kind == "note" && strings.HasPrefix(p.Text, "woke ")
}
