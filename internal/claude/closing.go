package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"sync"
)

// This file is the closing questions: what a session that has done real work
// and gone quiet is asked, once, while its conversation is still cached.

// ClosingLabels go before each answer where they show, in the questions' order.
var ClosingLabels = []string{"Not tested", "To know", "In the way"}

// closingOpens starts the message, and nothing else InOut types.
const closingOpens = "Closing questions from InOut, "

// ClosingAsk is the message. Each tool call would read the whole conversation
// again, so it asks for none.
const ClosingAsk = closingOpens + `while this conversation is still cached. Answer from what you already know: use no tools and start no work. ` +
	`Reply with three numbered lines, a sentence or two each, or "nothing": ` +
	`1. What didn't you test or check? ` +
	`2. What should whoever picks this up know that isn't in the commits? ` +
	`3. What was missing, or got in your way?`

// IsClosingAsk reports whether prompt is the closing questions.
func IsClosingAsk(prompt string) bool {
	return strings.HasPrefix(strings.TrimSpace(prompt), closingOpens)
}

var (
	// closingNumber starts an answer: "1. ", "**2.** " or "3) ".
	closingNumber = lazyRegexp(`(?m)^[ \t]*\**([1-9])[.)]\**[ \t]+`)
	closingEmpty  = lazyRegexp(`(?i)^\**(nothing|none|no|n/a)\b[^a-z]*$`)
)

// lazyRegexp makes a pattern on first use: this package is in every inout
// process, hooks included.
func lazyRegexp(s string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(s) })
}

// ClosingAnswers takes reply apart into an answer for each question, "" for one
// that was nothing. A reply that isn't in three numbered parts is one answer,
// whole, as which part answers what would be a guess.
func ClosingAnswers(reply string) []string {
	reply = strings.TrimSpace(reply)
	at := closingNumber().FindAllStringSubmatchIndex(reply, -1)
	if len(at) == len(ClosingLabels) && at[0][0] == 0 {
		var out []string
		for i, m := range at {
			if reply[m[2]:m[3]] != string(rune('1'+i)) {
				return []string{reply}
			}
			end := len(reply)
			if i+1 < len(at) {
				end = at[i+1][0]
			}
			answer := strings.TrimSpace(reply[m[1]:end])
			if closingEmpty().MatchString(answer) {
				answer = ""
			}
			out = append(out, answer)
		}
		return out
	}
	if reply == "" {
		return nil
	}
	return []string{reply}
}

// cacheTail is how much of the end of a transcript HourCache reads.
const cacheTail = 1 << 20

// HourCache reports whether the last request in a transcript of size bytes put
// what it cached in the one-hour cache. The five-minute one, or nothing that
// says which, is no. Those two counts, and whether a line is a subagent's, are
// all that's taken from it.
func HourCache(r io.ReaderAt, size int64) bool {
	from := max(size-cacheTail, 0)
	buf := make([]byte, size-from)
	if n, err := r.ReadAt(buf, from); err != nil && err != io.EOF {
		return false
	} else {
		buf = buf[:n]
	}
	lines := bytes.Split(buf, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"cache_creation"`)) {
			continue
		}
		var l struct {
			Type      string `json:"type"`
			Sidechain bool   `json:"isSidechain"`
			Message   struct {
				Usage struct {
					Creation struct {
						Hour int `json:"ephemeral_1h_input_tokens"`
						Five int `json:"ephemeral_5m_input_tokens"`
					} `json:"cache_creation"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(lines[i], &l) != nil || l.Type != "assistant" || l.Sidechain {
			continue
		}
		if c := l.Message.Usage.Creation; c.Hour > 0 || c.Five > 0 {
			return c.Hour > 0 && c.Five == 0
		}
	}
	return false
}
