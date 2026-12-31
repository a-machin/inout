package decisions

import (
	"encoding/json"
	"log"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// InOut finds the questions Claude asks in chat and flags their tab. Before it
// flags one it asks the plugin whether it's about a decision in the pane, whose
// reply isn't a question to flag (claude/question). An InOut that does says so
// in initialize's "asks"; with one that doesn't, serve gives a notice of its own
// on low.

const askedMethod = "claude/question"

// chatQuestion is claude/question's params.
type chatQuestion struct {
	Tab            string `json:"tab"`
	Session        string `json:"session"`
	Cwd            string `json:"cwd"`
	TranscriptPath string `json:"transcriptPath"`
	Question       string `json:"question"` // the sentence or list line InOut found
	ReplyEnd       string `json:"replyEnd"` // the last 4,000 characters of the reply
}

// taken is whether the reply is part of a discussion of a decision in the pane.
// When that can't be told it isn't, so InOut flags it.
func (q chatQuestion) taken() (taken bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s panicked: %v\n%s", askedMethod, r, debug.Stack())
			taken = false
		}
	}()
	turn, err := deliver.LastTurn(q.TranscriptPath)
	return err == nil && aboutThePane(turn)
}

// replyEndLength is how much of a reply's end InOut gives.
const replyEndLength = 4000

// agreement is a whole question that asks only for agreement, its decision put as
// "it", in small letters with no marks.
var agreement = onuse.Pattern(`^((are you|is it) (happy|ok|okay|fine) with it|is it (fine|ok|okay|right)( as it is)?|do you agree with it|does it (look|sound) (right|ok|okay|fine|good))( to you| with you)?$`)

// onlyAsks is whether all the reply asks is that the person agrees with d, named
// by its id or title. When unsure it isn't: a flag left up costs a glance, and one
// taken down hides a question. shared is whether its session has that number in
// another repository too, so the number alone doesn't name d.
func (q chatQuestion) onlyAsks(d *store.Decision, shared bool) bool {
	if utf8.RuneCountInString(q.ReplyEnd) >= replyEndLength ||
		len(questionRe().FindAllString(codeRe().ReplaceAllString(q.ReplyEnd, " "), 2)) > 1 {
		return false
	}
	words := func(s string) string { return strings.Join(notWord().Split(strings.ToLower(s), -1), " ") }
	question := " " + strings.TrimSpace(words(q.Question)) + " "
	names := []string{d.Title + " " + d.ID, d.ID + " " + d.Title, d.Title}
	if !shared {
		names = append(names, d.ID)
	}
	for _, name := range names {
		name = strings.TrimSpace(words(name))
		if rest := strings.Replace(question, " "+name+" ", " it ", 1); name != "" && rest != question && agreement().MatchString(strings.TrimSpace(rest)) {
			return true
		}
	}
	return false
}

var notWord = onuse.Pattern(`[^\p{L}\p{N}]+`)

// chatFlags is the questions InOut has flagged, by session, until a prompt.
type chatFlags struct {
	host  host
	flags atomic.Bool // whether this InOut flags them

	mu    sync.Mutex
	asked map[string]*chatQuestion
}

// Init notes what InOut said in initialize.
func (c *chatFlags) Init(params json.RawMessage) {
	var in struct {
		Asks []string `json:"asks"`
	}
	_ = json.Unmarshal(params, &in)
	c.flags.Store(slices.Contains(in.Asks, askedMethod))
}

// Asked answers InOut's claude/question. The question is noted before the
// answer is worked out, so a prompt in between takes it away again.
func (c *chatFlags) Asked(params json.RawMessage, answer func(taken bool)) {
	q := &chatQuestion{}
	if json.Unmarshal(params, q) != nil {
		answer(false)
		return
	}
	c.mu.Lock()
	if c.asked == nil {
		c.asked = map[string]*chatQuestion{}
	}
	c.asked[q.Session] = q
	c.mu.Unlock()
	go func() {
		taken := q.taken()
		if taken {
			c.mu.Lock()
			if c.asked[q.Session] == q {
				delete(c.asked, q.Session)
			}
			c.mu.Unlock()
		}
		answer(taken)
	}()
}

// Prompted is a prompt reaching the session, which takes InOut's flag down.
func (c *chatFlags) Prompted(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.asked, session)
}

// Settled is d settled in the pane with nothing sent to Claude. InOut is told
// when that was all its session's flagged reply asked about. shared is as
// onlyAsks has it.
func (c *chatFlags) Settled(d *store.Decision, shared bool) {
	c.mu.Lock()
	q := c.asked[d.Session]
	if q == nil || !q.onlyAsks(d, shared) {
		c.mu.Unlock()
		return
	}
	delete(c.asked, d.Session)
	c.mu.Unlock()
	go func() {
		if err := c.host.Call("claude/questionSettled", map[string]any{"tab": q.Tab, "session": q.Session}, nil); err != nil {
			log.Printf("claude/questionSettled: %v", err)
		}
	}()
}
