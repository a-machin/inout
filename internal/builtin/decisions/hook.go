package decisions

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
	"github.com/AaronMachin/inout/internal/spend"
)

// hookTime is how long a hook gets before it prints nothing. InOut kills the
// command at its 5 second timeout; this stays well inside it.
const hookTime = 3 * time.Second

// nudge is the mod's reminder, naming the pane rather
// than the mod, as inside InOut it comes from the plugin.
const nudge = "Reminder from the decisions pane: your last turn ended with questions written in chat. Put them in the decisions pane instead with decisions_add, and say in one line what you added."

// hookInput is the part of Claude Code's hook event the hook reads.
type hookInput struct {
	Event          string `json:"hook_event_name"`
	Session        string `json:"session_id"`
	Cwd            string `json:"cwd"`
	TranscriptPath string `json:"transcript_path"`
	StopHookActive bool   `json:"stop_hook_active"`
	// LastMessage is the reply a Stop ends, and PromptID names the turn. A turn
	// that ended with no text has only PromptID. An older Claude Code gives
	// neither, and serve passes neither.
	LastMessage *string         `json:"last_assistant_message"`
	PromptID    string          `json:"prompt_id"`
	ToolName    string          `json:"tool_name"`
	ToolInput   json.RawMessage `json:"tool_input"`
}

// givesReply is whether the event says what the turn ended with, so the
// transcript, which can be a turn behind, isn't asked.
func (ev hookInput) givesReply() bool { return ev.LastMessage != nil || ev.PromptID != "" }

// hook is `decisions hook`: Claude Code's event on in, and on out at most one
// hook output. It never holds Claude up: any failure, a panic or running over
// hookTime prints nothing. It reads and writes the store itself and never
// calls serve.
func hook(in io.Reader, out io.Writer, getenv func(string) string, home string) {
	if home == "" {
		return
	}
	done := make(chan string, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- ""
			}
		}()
		done <- hookOutput(in, getenv, home)
	}()
	select {
	case s := <-done:
		io.WriteString(out, s)
	case <-time.After(hookTime):
	}
}

// hookOutput is the line to print for the event, or "".
func hookOutput(in io.Reader, getenv func(string) string, home string) string {
	var ev hookInput
	if json.NewDecoder(in).Decode(&ev) != nil || ev.Cwd == "" {
		return ""
	}
	data := getenv("INOUT_PLUGIN_DATA")
	switch ev.Event {
	case "PreToolUse":
		if ev.ToolName == "AskUserQuestion" {
			return askUserQuestion(ev)
		}
	case "Stop":
		return stop(ev, data)
	case "SessionStart":
		return sessionStart(ev, data, home, getenv("INOUT_TAB_ID"))
	}
	return ""
}

// line is one hook output as a line of JSON.
func line(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return b.String()
}

// storeOf opens the store of the repository the event's folder is in.
func storeOf(ev hookInput, home string) (*store.Store, error) {
	dir, err := store.Dir(home, ev.Cwd)
	if err != nil {
		return nil, err
	}
	return store.Open(dir), nil
}

// projectOf is the InOut project the session's decisions were last made in, or
// "" when none was.
func projectOf(ds []*store.Decision) string {
	for i := len(ds) - 1; i >= 0; i-- {
		if ds[i].ProjectID != "" {
			return ds[i].ProjectID
		}
	}
	return ""
}

// askRefusal is what Claude reads when it reaches for its own question dialog.
const askRefusal = "Nothing was asked. Questions for the person go through decisions_add, one call per question, with what you checked, an example, what happens if nothing is done and what each option leads to. Call it now for each of these, and carry on with other work meanwhile. A subagent reports its questions to the main session instead, which adds them."

// askUserQuestion turns the dialog down and sends Claude to decisions_add, as
// the dialog carries none of what decisions_add asks for. Nothing is stored.
// With no questions or no session it prints nothing and the dialog goes ahead.
func askUserQuestion(ev hookInput) string {
	var in struct {
		Questions []json.RawMessage `json:"questions"`
	}
	if json.Unmarshal(ev.ToolInput, &in) != nil || len(in.Questions) == 0 || ev.Session == "" {
		return ""
	}
	return line(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "deny",
		"permissionDecisionReason": askRefusal,
	}})
}

// stop sends Claude back with the nudge when its last message asks questions
// in chat, once per message. A reply to a question the user asked from the pane is
// a discussion, so it is left alone: typed into the tab by the mod ("On
// decision 3 · ..."), or handed over by the plugin (see aboutThePane).
func stop(ev hookInput, data string) string {
	// On low the person is told instead, by InOut's flag or serve's notice
	// (unflaggedQuestion), as going back costs the session a turn.
	if ev.StopHookActive || data == "" || !gateOf(data).MayWake(spend.DecisionsBack, false) {
		return ""
	}
	key, _ := askedInChat(ev, isQuestionsInChat)
	if key == "" {
		return ""
	}
	path := filepath.Join(data, "nudged.json")
	// Several sessions' Stop hooks can run at once, so the read and the write
	// happen under a lock beside the file.
	unlock, err := lockFile(path + ".lock")
	if err != nil {
		return ""
	}
	defer unlock()
	var kept map[string]string
	if b, err := os.ReadFile(path); err == nil {
		// A file that is null, not JSON or the wrong shape counts as empty.
		if json.Unmarshal(b, &kept) != nil {
			kept = nil
		}
	}
	if kept == nil {
		kept = map[string]string{}
	}
	if kept[ev.Session] == key {
		return ""
	}
	kept[ev.Session] = key
	if writeJSON(path, kept) != nil {
		return ""
	}
	return line(map[string]string{"decision": "block", "reason": nudge})
}

// askedInChat is the key and text of Claude's last turn when it asked the
// person something in chat that belongs in the pane, going by asks, else "".
// The reply is the one the event gives: a Stop comes before Claude Code has
// written it to the transcript, whose last reply is then the turn before's. The
// prompt is in the transcript by then.
func askedInChat(ev hookInput, asks func(string) bool) (key, text string) {
	if ev.TranscriptPath == "" || ev.Session == "" {
		return "", ""
	}
	turn, err := deliver.LastTurn(ev.TranscriptPath)
	if ev.givesReply() {
		turn.Text, err = "", nil
		if ev.LastMessage != nil {
			turn.Text = strings.TrimSpace(*ev.LastMessage)
		}
		turn.Key = fmt.Sprintf("%s:%x", ev.PromptID, sha256.Sum256([]byte(turn.Text)))
	}
	if err != nil || !asks(turn.Text) || aboutThePane(turn) {
		return "", ""
	}
	return turn.Key, turn.Text
}

// aboutThePane is whether turn is part of a discussion of a decision in the
// pane: its prompt was typed into the tab by the mod, or it was handed a question
// the person asked there. One still waiting for a reply from an earlier turn
// doesn't count, or it would hide every question after it.
func aboutThePane(turn deliver.Turn) bool {
	return turn.PaneAsked || onDecision().MatchString(turn.Prompt)
}

// unflaggedQuestion is for an InOut from before it flagged these itself (see
// chatflag.go). It is askedInChat's key when InOut doesn't flag the question
// itself on low. It flags a reply whose last line ends in a question mark, with
// this markdown after it or not (LastQuestion in its notes built-in), so a
// notice of that one too would be the second. Any other question counts, not
// only those Claude is sent back for: one too many costs a glance, and one
// missed leaves the session waiting.
func unflaggedQuestion(ev hookInput) string {
	key, text := askedInChat(ev, hasQuestion)
	last := text[strings.LastIndexByte(text, '\n')+1:]
	if strings.HasSuffix(strings.Trim(last, " \t*_`\"”"), "?") {
		return ""
	}
	return key
}

// lockFile takes an exclusive lock on path, creating it, and returns what
// releases it.
func lockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

var onDecision = onuse.Pattern(`(?m)^\s*On decision \d+ ·`)

// writeJSON writes v to path through a temporary file and a rename, so a
// reader never sees half of it.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "nudged.json.*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// sessionStart adds decisions_list's text for the session, or nothing when
// the session has no decisions.
func sessionStart(ev hookInput, data, home, tab string) string {
	if ev.Session == "" {
		return ""
	}
	st, err := storeOf(ev, home)
	if err != nil {
		return ""
	}
	mine, _, err := st.ForSession(ev.Session)
	if err != nil || len(mine) == 0 {
		return ""
	}
	if gateOf(data).Text(spend.DecisionsStart, "full", "short") == "short" {
		n := 0
		for _, d := range mine {
			if tools.Waiting(d.State) || d.State == "ready" || d.State == "parked" {
				n++
			}
		}
		if n == 0 {
			return ""
		}
		return startContext(fmt.Sprintf("Decisions pane: %d of this conversation's decisions aren't finished with. Call decisions_list before you add one or act on one.", n))
	}
	env := tools.Env{Store: func(string) (*store.Store, error) { return st, nil }}
	if data != "" {
		env.Steps = threshold.NewSteps(data)
	}
	project := projectOf(mine)
	// One from before decisions kept their project: it may have a step this
	// process can't look up.
	env.NoStep = env.Steps == nil || project == "" && !env.Steps.Own(tab) && mine[len(mine)-1].Project != ""
	text, isError := tools.Call(env, tools.Request{Tool: "decisions_list", Session: ev.Session, Tab: tab, ProjectID: project, Cwd: ev.Cwd})
	if isError {
		return ""
	}
	return startContext("Decisions pane, as at the start of this conversation (call decisions_list for the current list):\n" + text)
}

// startContext is SessionStart's hook output that adds text to the session.
func startContext(text string) string {
	return line(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":     "SessionStart",
		"additionalContext": text,
	}})
}

// The mod's detector.

var (
	trailing = onuse.Pattern("[*_`)\"'”’\\s]+$")
	leading  = onuse.Pattern("^(?:[\\s>*_`-]|\\d+[.)])+")
	offerRe  = onuse.Pattern(`(?i)^(want me to|shall i|should i|would you like( me)? to)\s+(carry on|continue|proceed|keep going|go ahead|go on|go into more detail|move on)(\s+[^\s?]+){0,3}\s*\?$`)
	// goAhead is an offer that is to do something, so isn't one.
	goAhead = onuse.Pattern(`(?i)\sgo ahead and\s`)
	// floorRe is a last sentence that asks for whatever is next, not for a choice.
	floorRe  = onuse.Pattern(`(?i)^what ((would you like|do you want) to (work on|look at|start with)|do you need)( next| first| today)?(, \w+)?\?$`)
	asksRe   = onuse.Pattern(`(?i)^(should i|do you want|want me to|can i|would you prefer|which would you prefer)\b[^?]*\?$`)
	listLine = onuse.Pattern("^\\s*(\\d+[.)]|[-*])\\s+.*\\?[*_`)\"'”’]*\\s*$")
	notSpace = onuse.Pattern(`\S`)
	gapRe    = onuse.Pattern(`\s+`)
)

// sentences splits text after each ., ! or ? that is followed by space.
func sentences(text string) []string {
	var parts []string
	from := 0
	for _, m := range gapRe().FindAllStringIndex(text, -1) {
		if m[0] > 0 && strings.ContainsRune(".!?", rune(text[m[0]-1])) {
			parts = append(parts, text[from:m[0]])
			from = m[1]
		}
	}
	return append(parts, text[from:])
}

func lastSentence(text string) string {
	parts := sentences(trailing().ReplaceAllString(strings.TrimSpace(text), ""))
	return parts[len(parts)-1]
}

func bare(s string) string {
	return trailing().ReplaceAllString(leading().ReplaceAllString(s, ""), "")
}

// isOffer is "Want me to carry on?" and its kin: a courtesy, not a decision.
func isOffer(s string) bool { return offerRe().MatchString(bare(s)) && !goAhead().MatchString(s) }

// whyQuestionsInChat says which rule flagged the text: a question "list"
// (two or more list lines ending in a question mark, with at most one sentence
// after them), a question as the "last" sentence (but not an offer to carry on,
// nor one that opens the floor), or a "mid"-text "should
// I" style question. It is "" when the text asks nothing, and when a question
// is answered later in the same text ("Why did it fail? Because..."). InOut has
// the same rule, so the two change together: a code block is left out first, and
// code in a line is so many x's, as "go ahead and delete `users`" has to stay
// longer than an offer.
func whyQuestionsInChat(text string) string {
	text = codeRe().ReplaceAllStringFunc(text, func(code string) string {
		if strings.HasPrefix(code, "```") {
			return " "
		}
		return notSpace().ReplaceAllString(code, "x")
	})
	items, after := 0, ""
	for _, l := range strings.SplitAfter(text, "\n") {
		if listLine().MatchString(l) {
			items, after = items+1, ""
		} else {
			after += l
		}
	}
	if items >= 2 && len(sentences(strings.TrimSpace(after))) <= 1 {
		return "list"
	}
	if last := lastSentence(text); strings.HasSuffix(last, "?") && !isOffer(last) && !floorRe().MatchString(bare(last)) {
		return "last"
	}
	for _, s := range sentences(text) {
		if asksRe().MatchString(bare(s)) && !isOffer(s) {
			return "mid"
		}
	}
	return ""
}

var (
	codeRe     = onuse.Pattern("(?s)```.*?(```|$)|`[^`\n]*`")
	questionRe = onuse.Pattern("\\?[*_)\\]\"'”’]*(\\s|$)")
)

// hasQuestion is whether a sentence anywhere in text, outside code, ends in a
// question mark.
func hasQuestion(text string) bool {
	return questionRe().MatchString(codeRe().ReplaceAllString(text, " "))
}

func isQuestionsInChat(text string) bool { return whyQuestionsInChat(text) != "" }
