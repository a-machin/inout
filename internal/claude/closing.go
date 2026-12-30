package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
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

// tailLines is the lines at the end of a transcript of size bytes, nil when it
// can't be read. The first may be part of one.
func tailLines(r io.ReaderAt, size int64) [][]byte {
	from := max(size-cacheTail, 0)
	buf := make([]byte, size-from)
	n, err := r.ReadAt(buf, from)
	if err != nil && err != io.EOF {
		return nil
	}
	return bytes.Split(buf[:n], []byte("\n"))
}

// HourCache reports whether the last request in a transcript of size bytes put
// what it cached in the one-hour cache. The five-minute one, or nothing that
// says which, is no. Those two counts, and whether a line is a subagent's, are
// all that's taken from it.
func HourCache(r io.ReaderAt, size int64) bool {
	lines := tailLines(r, size)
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

// ClosingCost is the tokens the turn that answered used: read from the cache,
// written to it, and in the reply. About is what they come to in tokens of new
// input, 0 for a model whose prices aren't known here.
type ClosingCost struct {
	Read   int `json:"read,omitempty"`
	Write  int `json:"write,omitempty"`
	Output int `json:"output,omitempty"`
	About  int `json:"about,omitempty"`
}

// closingPriced is the models the prices below are right for.
var closingPriced = []string{"claude-opus-5-6", "claude-sonnet-5-6"}

// What a token costs against one of new input, by Claude's published prices.
const (
	readCost      = 0.05
	fiveWriteCost = 1.25
	hourWriteCost = 2
	outputCost    = 5
)

// CostOf is what the turn between from and to in a transcript of size bytes
// used, and whether all of it could be read. The times, the counts, the model's
// name and whether a line is a subagent's or ends the turn are all that's taken
// from it.
func CostOf(r io.ReaderAt, size int64, from, to time.Time) (ClosingCost, bool) {
	type usage struct {
		Input    int `json:"input_tokens"`
		Read     int `json:"cache_read_input_tokens"`
		Write    int `json:"cache_creation_input_tokens"`
		Output   int `json:"output_tokens"`
		Creation struct {
			Hour int `json:"ephemeral_1h_input_tokens"`
			Five int `json:"ephemeral_5m_input_tokens"`
		} `json:"cache_creation"`
	}
	type request struct {
		model string
		usage
	}
	requests := map[string]request{} // by message, as each of its lines has the counts
	whole, ended := size <= cacheTail, false
	for _, line := range tailLines(r, size) {
		var l struct {
			Type      string    `json:"type"`
			Sidechain bool      `json:"isSidechain"`
			Time      time.Time `json:"timestamp"`
			Message   struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Stop  string `json:"stop_reason"`
				Usage usage  `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &l) != nil || l.Time.IsZero() {
			continue
		}
		if l.Time.Before(from) {
			whole = true
			continue
		}
		if l.Type != "assistant" || l.Sidechain || l.Message.ID == "" || l.Time.After(to) {
			continue
		}
		requests[l.Message.ID] = request{l.Message.Model, l.Message.Usage}
		ended = l.Message.Stop == "end_turn"
	}
	if !whole || !ended {
		return ClosingCost{}, false
	}
	var c ClosingCost
	about, priced := 0.0, true
	for _, q := range requests {
		c.Read, c.Write, c.Output = c.Read+q.Read, c.Write+q.Write, c.Output+q.Output
		about += float64(q.Input) + readCost*float64(q.Read) + outputCost*float64(q.Output) +
			hourWriteCost*float64(q.Creation.Hour) + fiveWriteCost*float64(q.Creation.Five)
		priced = priced && slices.ContainsFunc(closingPriced, func(m string) bool { return strings.HasPrefix(q.model, m) }) &&
			q.Creation.Hour+q.Creation.Five == q.Write
	}
	if c.Read+c.Write+c.Output == 0 {
		return ClosingCost{}, false
	}
	if priced {
		c.About = int(about + 0.5)
	}
	return c, true
}
