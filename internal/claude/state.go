// Package claude works out what the Claude in a tab is doing from Claude
// Code's hook events. It holds no state of its own: the server keeps a
// Session per tab and passes each event through Apply.
//
// The behaviour follows the floatterm's (lua/floatterm/claude.lua in the nvim
// config): only real asks light a tab up, a tool running means the ask was
// answered, and a Stop with background work still running stays working.
package claude

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// State is what a tab's Claude is doing. Empty means nothing known yet.
type State string

const (
	Working  State = "working"
	NeedsYou State = "needs_you"
	Done     State = "done"
	// Error is a turn that stopped without finishing: a request that failed,
	// or a usage limit. Paused is one A stopped with esc.
	Error  State = "error"
	Paused State = "paused"
)

// PromptLength is the most characters LastPrompt keeps, "…" included.
const PromptLength = 80

// Context is how much of the model's context window the conversation uses,
// in tokens.
type Context struct {
	Used   int `json:"used,omitempty"`
	Window int `json:"window,omitempty"`
}

// Session is a tab's Claude: its conversation, the process it runs as, and
// what it is doing. NeedsYou is what it asked, on one line, while State is
// NeedsYou. LastAction is the last tool it finished ("Edit state.go") and
// Tool the one it is running now (set by PreToolUse, empty between tools). Since is
// when it went into State, except that working counts from when the turn
// started: Turn keeps that while it waits on A mid-turn, so the time working
// carries on from there once A answers rather than starting again. TurnEnded
// is when its turn ended with work left running in the background, so it says
// working but is at its prompt, and Background is how many commands and agents
// that was: both zero once it starts on something. Stopped is why, in a few
// words, while State is Error ("usage limit until 9pm"), and Lifts when that
// limit does, zero when it isn't one or Claude didn't say. LookAt is when Claude
// last lit the tab up with Look, LookOwn and LookTold what of Look
// the tab's own session said and a main agent raised on it, and LookCleared
// when a session last put it out again.
type Session struct {
	ID          string    `json:"id,omitempty"`
	Transcript  string    `json:"transcript,omitempty"`
	Model       string    `json:"model,omitempty"`
	PID         int       `json:"pid,omitempty"`
	State       State     `json:"state,omitempty"`
	Since       time.Time `json:"since,omitzero"`
	Turn        time.Time `json:"turn,omitzero"`
	TurnEnded   time.Time `json:"turnEnded,omitzero"`
	NeedsYou    string    `json:"needsYou,omitempty"`
	Stopped     string    `json:"stopped,omitempty"`
	Lifts       time.Time `json:"lifts,omitzero"`
	Background  int       `json:"background,omitempty"`
	LastPrompt  string    `json:"lastPrompt,omitempty"`
	PromptAt    time.Time `json:"promptAt,omitzero"`
	LastAction  string    `json:"lastAction,omitempty"`
	Tool        string    `json:"tool,omitempty"`
	Context     Context   `json:"context,omitzero"`
	Look        string    `json:"look,omitempty"`
	LookAt      time.Time `json:"lookAt,omitzero"`
	LookOwn     string    `json:"lookOwn,omitempty"`
	LookTold    string    `json:"lookTold,omitempty"`
	LookCleared time.Time `json:"lookCleared,omitzero"`
	LookFlagged bool      `json:"lookFlagged,omitempty"`
	LookSeen    bool      `json:"lookSeen,omitempty"`
	Prompts     []int     `json:"prompts,omitempty"`
	// StuckOwn and StuckTold are the flags it can't go on past, its own and a
	// main agent's, until the user answers or they're cleared. Unlike Look they
	// stay when the user goes to the tab. StuckDone is the words of those whose
	// card the user dismissed since they last answered. UserPromptAt is when they
	// last prompted it, and no agent did.
	StuckOwn     StuckOn   `json:"stuckOwn,omitzero"`
	StuckTold    StuckOn   `json:"stuckTold,omitzero"`
	StuckDone    []string  `json:"stuckDone,omitempty"`
	UserPromptAt time.Time `json:"userPromptAt,omitzero"`
	// WorkFrom is the first prompt since the session was last asked its closing
	// questions, and Changed that it has changed a file or committed since.
	// Closing is when it was asked, while it answers: until then it stays Done,
	// as it finished before it was asked.
	WorkFrom time.Time `json:"workFrom,omitzero"`
	Changed  bool      `json:"changed,omitempty"`
	// TourFrom is set while it writes a tour, to when the work before that ended.
	// The time from then until it stops isn't work, so WorkFrom moves on by it.
	TourFrom time.Time `json:"tourFrom,omitzero"`
	// TourOver is that its last turn wrote one, until it does something more: its
	// Stop can come twice.
	TourOver bool      `json:"tourOver,omitempty"`
	Closing  time.Time `json:"closing,omitzero"`
	// Rested is when the last turn of its conversation was, for a Claude with no
	// state that InOut has seen to be at rest: started again and not used since,
	// it says nothing until its next prompt (see findClaudes).
	Rested time.Time `json:"rested,omitzero"`
	// AtStart is that NeedsYou was read off its screen, as it asks something before
	// its first hook: whether to trust the folder, say, or to sign in.
	AtStart bool `json:"atStart,omitempty"`
	// Before is the state it came back in, which is Paused or none, and BeforeAt since
	// when: it's in that again once what it asks at its start is answered.
	Before   State     `json:"before,omitempty"`
	BeforeAt time.Time `json:"beforeAt,omitzero"`
	// Asked is what a reply asked the user in chat, and AskedAt when, until a
	// prompt answers it or it's settled. The state stays as it was, Done as a rule,
	// as Claude is at its prompt and what's typed there is a message, not a choice in
	// a dialog. AskedTold is that the user has been told. AskedKey is the reply
	// last looked at for a question.
	Asked     string    `json:"asked,omitempty"`
	AskedAt   time.Time `json:"askedAt,omitzero"`
	AskedTold bool      `json:"askedTold,omitempty"`
	AskedKey  string    `json:"askedKey,omitempty"`
	// Pending is what its last reply asks while a plugin may still have it or send
	// Claude back, and PendingAt when that Stop came, which tells it from another.
	Pending    string    `json:"pending,omitempty"`
	PendingAt  time.Time `json:"pendingAt,omitzero"`
	PendingKey string    `json:"pendingKey,omitempty"`
	// SentBack is when a plugin's hook sent it back to work as it stopped, until it
	// does something.
	SentBack time.Time `json:"-"`
	// Box is the box that Claude itself says is up and needs the user, told from
	// others by its kind and a hash of what it says, "" for none. It says once it's gone too (see BoxUp), and says it all
	// again after a restart, so it isn't saved. Under is how the session was before
	// it, which nothing says again.
	Box   string    `json:"-"`
	Under *Under    `json:"under,omitempty"`
	uses  []toolUse // the last tools about to run, oldest first, which aren't saved
}

// Shows is the state s is in as the user sees it, and what it asks them: one
// that asked something in chat needs them, whatever Claude has gone on to by
// itself, and one that may have is working until that's known.
func (s Session) Shows() (state State, asks string) {
	if asked := s.InChat(); asked != "" {
		return NeedsYou, asked
	}
	if s.State == Done && (s.Pending != "" || !s.SentBack.IsZero()) {
		return Working, ""
	}
	return s.State, s.NeedsYou
}

// InChat is what s waits for the user to answer in chat, or "". A dialog of its
// own comes before that, and so does a turn that failed.
func (s Session) InChat() string {
	if s.State == NeedsYou || s.State == Error {
		return ""
	}
	return s.Asked
}

// ClearInChat takes down what s asked in chat, as it's answered or settled.
func (s *Session) ClearInChat() {
	s.Asked, s.AskedAt, s.AskedTold = "", time.Time{}, false
	s.Pending, s.PendingAt, s.PendingKey = "", time.Time{}, ""
}

// Ask has s ask the user what is pending.
func (s *Session) Ask(now time.Time) {
	asked, key := s.Pending, s.PendingKey
	s.ClearInChat()
	s.Asked, s.AskedAt, s.AskedKey = asked, now, key
}

// ownPrompt reports whether Claude started a turn itself, as something it left
// running ended: nobody has answered anything.
func ownPrompt(prompt string) bool {
	prompt = strings.TrimSpace(prompt)
	return prompt == "" || strings.HasPrefix(prompt, "<task-notification>")
}

// Flags is what Look holds, taken apart: what the tab's own session said, and
// what a main agent raised on the tab.
func (s Session) Flags() (own, told string) {
	if s.LookOwn == "" && s.LookTold == "" {
		return s.Look, "" // from an InOut that didn't keep them apart
	}
	return s.LookOwn, s.LookTold
}

// SetFlags puts Look together again, a main agent's first.
func (s *Session) SetFlags(own, told string) {
	s.LookOwn, s.LookTold, s.Look = own, told, told
	if own != "" && told != "" {
		s.Look += " · "
	}
	s.Look += own
	s.LookSeen = s.LookSeen && s.Look != ""
}

// LookUnseen reports whether the tab is flagged and the user hasn't been there
// since.
func (s Session) LookUnseen() bool { return s.Look != "" && !s.LookSeen }

// SeeLook is the user going to the tab: the line it was flagged with, "" when
// they've seen it. The tab stays flagged with what it can't go on past.
func (s *Session) SeeLook() string {
	if !s.LookUnseen() {
		return ""
	}
	line := s.Look
	s.LookSeen = true
	s.keepStuck()
	return line
}

// keepStuck has a flag the user has seen say what s is still stuck on, and
// nothing else: a visit answers nothing. One they haven't seen stays as it is.
func (s *Session) keepStuck() {
	if s.LookUnseen() {
		return
	}
	left := func(f StuckOn) string {
		if slices.Contains(s.StuckDone, f.Line) {
			return ""
		}
		return f.Line
	}
	s.SetFlags(left(s.StuckOwn), left(s.StuckTold))
	s.LookSeen = s.Look != ""
}

// StuckOn is a flag a session can't go on past, and when it was raised.
type StuckOn struct {
	Line string    `json:"line"`
	At   time.Time `json:"at"`
}

// stuckDoneKept is how many dismissed flags are kept for a session.
const stuckDoneKept = 10

// FlagStuck has s stuck on its flags, own and a main agent's, "" leaving that
// one as it was. The same words again are the same question.
func (s *Session) FlagStuck(own, told string, now time.Time) {
	if own != "" && own != s.StuckOwn.Line {
		s.StuckOwn = StuckOn{own, now}
	}
	if told != "" && told != s.StuckTold.Line {
		s.StuckTold = StuckOn{told, now}
	}
	s.keepStuck()
}

// StuckFlags is the flags s is stuck on that the user hasn't dismissed, a main
// agent's first.
func (s Session) StuckFlags() []StuckOn {
	return slices.DeleteFunc([]StuckOn{s.StuckTold, s.StuckOwn}, func(f StuckOn) bool {
		return f.Line == "" || slices.Contains(s.StuckDone, f.Line)
	})
}

// DismissStuck has the user dismiss the flags s is stuck on.
func (s *Session) DismissStuck() {
	done := slices.Clone(s.StuckDone) // the old one may be read meanwhile
	for _, f := range s.StuckFlags() {
		done = append(done, f.Line)
	}
	s.StuckDone = done[max(len(done)-stuckDoneKept, 0):]
	s.keepStuck()
}

// Unstick has s stuck on nothing, with nothing dismissed.
func (s *Session) Unstick() {
	s.StuckOwn, s.StuckTold, s.StuckDone = StuckOn{}, StuckOn{}, nil
	s.keepStuck()
}

// TurnOver reports whether s has finished its turn: it is done, or only
// what it left in the background is still going, or it was started again and
// has been at rest since. A prompt starts it again.
func (s Session) TurnOver() bool {
	return s.State == Done || s.State == Working && !s.TurnEnded.IsZero() || s.State == "" && !s.Rested.IsZero()
}

// Effect is what an event did that the caller may need to act on. Became is
// set when the event says Claude needs you, is done or has stopped on an
// error, for the caller to tell A. Ended is a SessionEnd; EndedByUser when A
// ended it (exit, /clear, /logout) rather than it being stopped from outside. FirstPrompt is the
// first prompt the session has seen.
type Effect struct {
	Became      State
	Ended       bool
	EndedByUser bool
	FirstPrompt bool
	Tour        bool      // it was part of the turn that writes a tour
	Closing     bool      // it was a quiet part of the turn that answers the closing questions
	Answered    bool      // it ended that turn, quiet or not
	Asked       time.Time // when that turn began
}

// applyClosing is Apply for the turn that answers the closing questions. It
// reports whether e was a quiet part of it, and then all else about s stays as
// it was: a session that has finished doesn't look as if it's working again, or
// finish twice. It's told to use no tools, so one that starts a tool, or asks
// for something, is on other work, and shows as any other turn does.
func applyClosing(s *Session, e Event, now time.Time) (Session, Effect, bool) {
	if e.Name == "UserPromptSubmit" {
		s.Closing = time.Time{} // one that wasn't answered is dropped
		if !IsClosingAsk(e.Prompt) {
			return *s, Effect{}, false
		}
		// Whether or not it answers, it isn't asked about this work again.
		s.Closing, s.WorkFrom, s.Changed = now, time.Time{}, false
		return *s, Effect{Closing: true}, true
	}
	if !s.InClosing(now) {
		s.Closing = time.Time{}
		return *s, Effect{}, false
	}
	quiet := s.State != Working && s.State != NeedsYou
	switch e.Name {
	case "PreToolUse":
		if e.AgentID == "" && s.WorkFrom.IsZero() {
			s.WorkFrom = now
		}
	case "Stop", "StopFailure", "Interrupt":
		if e.AgentID != "" {
			break
		}
		asked := s.Closing
		s.Closing = time.Time{}
		if quiet && e.Running == 0 {
			return *s, Effect{Closing: true, Answered: e.Name == "Stop", Asked: asked}, true
		}
		return *s, Effect{Answered: e.Name == "Stop", Asked: asked}, false
	case "SessionStart", "SessionEnd":
		if e.Source != "compact" {
			s.Closing = time.Time{}
		}
	}
	return *s, Effect{}, false
}

// ClosingWait is how long an answer to the closing questions is waited for.
const ClosingWait = 10 * time.Minute

// InClosing reports whether s is answering its closing questions at now.
func (s Session) InClosing(now time.Time) bool {
	return !s.Closing.IsZero() && now.Round(0).Sub(s.Closing.Round(0)) < ClosingWait
}

// asks are the Notification types that mean Claude is waiting on an answer.
// Others (idle_prompt once it has finished, auth_success) aren't asks.
var asks = map[string]bool{
	"permission_prompt":      true,
	"elicitation_dialog":     true,
	"elicitation_url_dialog": true,
	"agent_needs_input":      true,
}

// endedByUser are the SessionEnd reasons that mean A ended Claude. Any other
// (or none) means it was stopped from outside and can be resumed.
var endedByUser = map[string]bool{
	"prompt_input_exit": true,
	"clear":             true,
	"logout":            true,
	"resume":            true, // /resume: A switched to another session
}

// Left reports whether a SessionEnd's reason is the user leaving the
// conversation. Signing out isn't: they come back to it.
func Left(reason string) bool { return endedByUser[reason] && reason != "logout" }

// Apply works out s after the hook event e arrived at now.
func Apply(s Session, e Event, now time.Time) (Session, Effect) {
	s = StartOver(s) // a hook runs only once that's answered
	// Only a Claude saying it's idle, or up again in the same conversation,
	// leaves it at rest.
	idle := e.Name == "Notification" && e.NotificationType != "" && !asks[e.NotificationType]
	if !idle && !(e.Name == "SessionStart" && e.Source == "resume" && e.SessionID == s.ID) {
		s.Rested = time.Time{}
	}
	// Every event but PostToolUse says which session it's from, as the
	// floatterm takes it, so a tab whose SessionStart hook was lost (the server
	// was down) still learns its session and transcript from the next one.
	before := s.ID
	if e.Name != "PostToolUse" && e.Name != "PostToolUseFailure" {
		if e.SessionID != "" {
			s.ID = e.SessionID
		}
		if e.TranscriptPath != "" {
			s.Transcript = e.TranscriptPath
		}
	}
	touring := !s.TourFrom.IsZero()
	s, effect, quiet := applyClosing(&s, e, now)
	if quiet {
		return s, effect
	}
	switch e.Name {
	case "SessionStart":
		if e.Model != "" {
			s.Model = e.Model
		}
		if e.Source != "compact" {
			s = s.NoBox() // it went with the program that had it up
		}
		if e.Source == "clear" || before != "" && s.ID != before {
			s.ClearInChat() // another conversation
			s.Unstick()
			s.UserPromptAt = time.Time{}
		}
	case "UserPromptSubmit":
		s.Tool, s.Background = "", 0
		// None of the last turn's is waiting, as one that was refused may be here.
		s = s.useOver(func(u toolUse) bool { return u.agent == "" })
		effect.FirstPrompt = s.LastPrompt == ""
		ours := IsTourAsk(e.Prompt) // it's no work, and not the user's words
		switch {
		case ours:
			s = StartTour(s, now)
		default:
			s = EndTour(s, now)
			if s.TourOver = false; s.WorkFrom.IsZero() {
				s.WorkFrom = now
			}
		}
		s.Turn, s.TurnEnded = time.Time{}, time.Time{} // a prompt starts a new turn
		if ownPrompt(e.Prompt) && s.boxStays() {
			s.Turn, s.Under = now, &Under{State: Working, Since: now}
		} else {
			s = moveTo(s, Working, now)
		}
		s.LookFlagged, s.SentBack = false, time.Time{}
		if !e.Own && !ownPrompt(e.Prompt) {
			s.ClearInChat()
			s.AskedKey = ""
		}
		// A turn Claude starts itself (a background agent reporting back) has
		// no prompt of A's: the last one stays.
		if line := firstLine(e.Prompt); line != "" && !ours {
			s.LastPrompt = line
			s.PromptAt = now
		}
	case "Notification":
		if e.NotificationType != "" && !asks[e.NotificationType] {
			break
		}
		if s.Box != "" && boxed[e.NotificationType] {
			break // the user has been told of it, and in better words
		}
		s = moveTo(s, NeedsYou, now)
		s.NeedsYou = oneLine(e.Message)
		effect.Became = NeedsYou
	case "PreToolUse":
		s.Tool = toolLine(e)
		s = s.willUse(e)
		if e.AgentID == "" {
			if !s.TurnEnded.IsZero() { // that turn is over, and this is another
				s = EndTour(s, now)
			}
			s.TourOver = false
			s.Background, s.TurnEnded = 0, time.Time{}
			s.SentBack = time.Time{}
		}
		// A tool starting means a finished or stopped Claude has carried on (a
		// Stop hook can keep it going, and a message sent before esc starts a
		// turn with no hook). One that needs A stays as it is: the permission
		// prompt comes after PreToolUse.
		if (s.State == Done || s.State == Error || s.State == Paused) && e.AgentID == "" {
			s = moveTo(s, Working, now)
		}
	case "PostToolUse", "PostToolUseFailure":
		s = s.useOver(func(u toolUse) bool { return u.id != "" && u.id == e.ToolID })
		// A tool only runs once the question was answered. With a box still up
		// it's another tool, such as a subagent's.
		if s.State == NeedsYou && s.Box == "" {
			s = moveTo(s, Working, now)
		}
		s.Changed = s.Changed || e.Changed
		s.LastAction = toolLine(e)
		// Tools run in parallel: only the one that finished stops being the
		// one running, so a later one that started stays.
		if s.Tool == s.LastAction {
			s.Tool = ""
		}
	case "Stop":
		s.Tool = ""
		// With background work still running, Claude starts another turn when
		// it finishes, and the Stop after that one says done.
		s.Background = e.Running
		switch {
		case e.Running > 0 && s.boxStays():
			s.Under, s.TurnEnded = &Under{State: Working, Since: now}, now
		case e.Running > 0:
			s = moveTo(s, Working, now)
			s.NeedsYou, s.TurnEnded = "", now
		default:
			s = moveTo(s, Done, now)
			s.NeedsYou, s.TurnEnded = "", time.Time{}
			effect.Became = Done
		}
		s.SentBack = time.Time{}
		// The same reply again is the hook coming twice, or one already settled.
		if q := e.InChat; q != nil && q.Key != s.AskedKey && q.Key != s.PendingKey {
			s.Pending, s.PendingAt, s.PendingKey = q.Question, now.Round(0), q.Key
		}
	case "StopFailure", "Interrupt":
		// Sent instead of Stop: the turn failed, or was interrupted.
		if e.AgentID != "" {
			break
		}
		s.Tool, s.Background, s.TurnEnded, s.SentBack = "", 0, time.Time{}, time.Time{}
		if e.Name == "Interrupt" && (e.Source == "user" || e.Source == "") {
			if s = moveTo(s, Paused, now); touring {
				s = moveTo(s, Done, now)
			}
			break
		}
		if touring { // the work had finished before it, so nothing's left part way
			s = moveTo(s, Done, now)
			break
		}
		s = moveTo(s, Error, now)
		s.Stopped, s.Lifts = stopReason(e), time.Time{}
		if strings.HasPrefix(s.Stopped, UsageLimit) {
			s.Lifts = liftsAt(oneLine(e.LastMessage), now)
		}
		effect.Became = Error
	case "SessionEnd":
		s.Tool = ""
		effect.Ended = true
		effect.EndedByUser = endedByUser[e.Reason]
		if Left(e.Reason) {
			s.ClearInChat()
			s.Unstick()
		}
	}
	if s.State == Done || s.State == Paused || s.State == Error {
		s = EndTour(s, now)
	}
	switch e.Name {
	case "UserPromptSubmit", "PreToolUse":
		effect.Tour = !s.TourFrom.IsZero()
	case "SessionStart", "SessionEnd":
	default:
		effect.Tour = touring || s.TourOver
	}
	return s, effect
}

// StartTour is s as it starts the turn that writes a tour.
func StartTour(s Session, now time.Time) Session {
	if !s.TourFrom.IsZero() {
		return s
	}
	if s.TourFrom = s.Since; s.Since.IsZero() { // InOut or its Claude was started again
		if s.TourFrom = now; !s.WorkFrom.IsZero() {
			s.WorkFrom = now
		}
	}
	return s
}

// EndTour is s once that turn is over, with the time it took left out of its
// work. By the clock on the wall, as Go's own stops while the Mac sleeps.
func EndTour(s Session, now time.Time) Session {
	if s.TourFrom.IsZero() {
		return s
	}
	if !s.WorkFrom.IsZero() {
		s.WorkFrom = s.WorkFrom.Round(0).Add(now.Round(0).Sub(s.TourFrom.Round(0)))
	}
	s.TourFrom, s.TourOver = time.Time{}, true
	return s
}

// resets finds when a usage limit ends in what Claude says about it: "You've
// hit your 5-hour limit · resets 10:30pm (Pacific/Auckland)".
var resets = regexp.MustCompile(`\bresets (?:at )?([^(·]+)`)

// zone is the time zone that is in.
var zone = regexp.MustCompile(`\(([A-Za-z_]+(?:/[A-Za-z_+\-0-9]+)*)\)`)

// LiftWait is how long after a usage limit lifts a session that is still
// stopped is taken as not carrying on by itself: of twenty that
// Claude Code started again after one limit, the last took 1m46s.
const LiftWait = 3 * time.Minute

// liftsAt is when the usage limit that said is about ends, as of now: "resets
// 10:30pm (Pacific/Auckland)" or "resets Dec 8 at 7pm (Pacific/Auckland)". It's
// zero when that can't be read.
func liftsAt(said string, now time.Time) time.Time {
	m := resets.FindStringSubmatch(said)
	if m == nil {
		return time.Time{}
	}
	in := now.Location()
	if z := zone.FindStringSubmatch(said); z != nil {
		if loc, err := time.LoadLocation(z[1]); err == nil {
			in = loc
		}
	}
	now = now.In(in)
	text := strings.TrimRight(m[1], " .")
	for _, form := range []string{"3pm", "3:04pm"} {
		if t, err := time.ParseInLocation(form, text, in); err == nil {
			t = time.Date(now.Year(), now.Month(), now.Day()-1, t.Hour(), t.Minute(), 0, 0, in)
			for t.Before(now.Add(-time.Hour)) { // within that it has only just lifted
				t = t.AddDate(0, 0, 1)
			}
			return t
		}
		if t, err := time.ParseInLocation("Jan 2 at "+form, text, in); err == nil {
			t = time.Date(now.Year()-1, t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, in)
			for t.Before(now.AddDate(0, 0, -1)) {
				t = t.AddDate(1, 0, 0)
			}
			return t
		}
	}
	return time.Time{}
}

// UsageLimit starts why a turn stopped at a usage limit.
const UsageLimit = "usage limit"

// SignedOut is why a turn stopped as Claude's sign-in failed, which stops
// every session.
const SignedOut = "needs signing in"

// stopReason is why the turn e ended stopped, in a few words.
func stopReason(e Event) string {
	if e.Name == "Interrupt" {
		return "interrupted"
	}
	said := oneLine(e.LastMessage)
	switch e.Error {
	case "rate_limit":
		if m := resets.FindStringSubmatch(said); m != nil {
			return cut(UsageLimit+" until "+strings.TrimRight(m[1], " ."), stopLength)
		}
		if strings.Contains(said, "limit") && !strings.HasPrefix(said, apiError) {
			return UsageLimit
		}
		return "too many requests"
	case "authentication_failed", "oauth_org_not_allowed":
		return SignedOut
	case "billing_error":
		return "billing problem"
	case "account_on_hold":
		return "account on hold"
	case "model_not_found":
		return "model not found"
	case "max_output_tokens":
		return "reply too long"
	}
	// "API Error: Connection lost mid-response. The response above may be ..."
	said, ok := strings.CutPrefix(said, apiError)
	if !ok {
		return "error"
	}
	for _, end := range []string{". ", " — ", " · "} {
		said, _, _ = strings.Cut(said, end)
	}
	if said = strings.TrimRight(said, " ."); said == "" {
		return "error"
	}
	return cut(said, stopLength)
}

// apiError starts what Claude says of a request that failed.
const apiError = "API Error: "

// stopLength is the most characters stopReason gives, "…" included.
const stopLength = 60

// toolLine is the tool e is for with what it works on ("Edit state.go"), or what a
// command is for ("Bash: Run the tests"), else its program ("Bash: make").
func toolLine(e Event) string {
	if e.ToolSummary == "" {
		return e.ToolName
	}
	if e.ToolName == "Bash" {
		return "Bash: " + e.ToolSummary
	}
	return e.ToolName + " " + e.ToolSummary
}

// AsksAtStart is s with asks on its screen before its first hook.
func AsksAtStart(s Session, asks string, now time.Time) Session {
	if !s.AtStart {
		s.Before, s.BeforeAt = s.State, s.Since
	}
	s.State, s.Since, s.NeedsYou, s.AtStart = NeedsYou, now, asks, true
	return s
}

// NeverBegan reports whether all that's known of s is what it asks at its
// start: it's a new session, and not one brought back.
func (s Session) NeverBegan() bool {
	return s.AtStart && s.PID == 0 && s.Transcript == "" && s.LastPrompt == ""
}

// StartOver is s once what it asked at its start is no longer up.
func StartOver(s Session) Session {
	if s.AtStart {
		s.State, s.Since, s.NeedsYou, s.AtStart = s.Before, s.BeforeAt, "", false
		s.Before, s.BeforeAt = "", time.Time{}
	}
	return s
}

// Answered is s after a key was typed in its tab: answering an ask (approving,
// or Esc) always takes a key, so a Claude that needed A is working again
// from now, or as it was if it had stopped before a box came up.
func Answered(s Session, now time.Time) Session {
	if s.State != NeedsYou || s.AtStart { // a key there may only move the choice
		return s
	}
	return s.afterBox(now)
}

// Under is how a session was as a box came up over it. One can come up when no
// turn is under way, to sign in to something say, and then no hook follows it.
type Under struct {
	State     State     `json:"state,omitempty"`
	Since     time.Time `json:"since,omitzero"`
	TurnEnded time.Time `json:"turnEnded,omitzero"`
	Lifts     time.Time `json:"lifts,omitzero"`
	Stopped   string    `json:"stopped,omitempty"`
}

// BoxUp is s once Claude has said box is up, which only the user can answer, and
// whether it wasn't up already. asks is what it asks. It's said as the box
// appears, where the Notification hook comes once nothing has been typed for six
// seconds.
func (s Session) BoxUp(box, asks string, now time.Time) (Session, bool) {
	if s.State == NeedsYou && s.Box == box {
		return s, false
	}
	s = StartOver(s)
	under := s.Under
	if s.State != NeedsYou {
		under = &Under{State: s.State, Since: s.Since, TurnEnded: s.TurnEnded, Lifts: s.Lifts, Stopped: s.Stopped}
	}
	s = moveTo(s, NeedsYou, now)
	s.NeedsYou, s.Box, s.Under = asks, box, under
	return s, true
}

// BoxGone is s once Claude has said that box is no longer up, whoever answered
// it: at work again, or as it was if it had stopped before the box came.
func (s Session) BoxGone(now time.Time) Session {
	if s.State != NeedsYou || s.Box == "" && s.Under == nil { // it can go while InOut restarts
		return s
	}
	return s.afterBox(now)
}

// boxStays reports whether a box is up that a turn beginning or ending behind it
// leaves there, as it's a background subagent's.
func (s Session) boxStays() bool { return s.State == NeedsYou && s.Box != "" }

// NoBox is s with no box up and no tool about to run, as its program has gone.
func (s Session) NoBox() Session {
	s.Box, s.Under, s.uses = "", nil, nil
	return s
}

// afterBox is s once what it needed the user for is answered.
func (s Session) afterBox(now time.Time) Session {
	u := s.Under
	if u == nil || u.State == Working {
		return moveTo(s, Working, now)
	}
	s = moveTo(s, u.State, now)
	s.Since, s.TurnEnded, s.Lifts, s.Stopped = u.Since, u.TurnEnded, u.Lifts, u.Stopped
	return s
}

// AsksLeave is what a permission box asks, from what Claude says it's about:
// "approve Bash: make test", with the whole command or the file's path. Those are
// never shown, only what the tool's own hook said it's for, and nothing of that
// when it could be for either of two.
func (s Session) AsksLeave(about string) string {
	asks := "Claude needs your permission"
	rest, ok := strings.CutPrefix(about, LeaveToUse)
	tool, of, _ := strings.Cut(rest, ":")
	if !ok || len(tool) > 80 || !toolName.MatchString(tool) {
		return asks
	}
	var is []toolUse
	for _, u := range s.uses {
		if u.use == CommandKey(of) {
			is = append(is, u)
		}
	}
	does := ""
	if len(is) > 0 {
		// Claude has names of its own for some, such as Update for Edit.
		if !slices.ContainsFunc(is, func(u toolUse) bool { return u.tool != is[0].tool }) {
			tool = is[0].tool
		}
		if !slices.ContainsFunc(is, func(u toolUse) bool { return u.does != is[0].does }) {
			does = is[0].does
		}
	}
	asks += " to use " + tool
	if does != "" {
		asks += ": " + does
	}
	return asks
}

// LeaveToUse starts what Claude says of a box that asks for leave to use a tool.
const LeaveToUse = "approve "

// toolUse is a tool about to run, or running: which use of it, as Event.Use has
// it, what for, Claude's id for it, and the subagent whose it is.
type toolUse struct{ tool, use, does, id, agent string }

// usesKept is how many of those are kept, as the hook that says one is over can be
// lost.
const usesKept = 50

// willUse is s with the tool e is for about to run. The list is made afresh here
// and in useOver, as copies of s share it.
func (s Session) willUse(e Event) Session {
	if e.Use != "" {
		s.uses = append(slices.Clone(s.uses[max(0, len(s.uses)-usesKept+1):]), toolUse{e.ToolName, e.Use, e.Does, e.ToolID, e.AgentID})
	}
	return s
}

// useOver is s without the uses that over reports.
func (s Session) useOver(over func(toolUse) bool) Session {
	s.uses = slices.DeleteFunc(slices.Clone(s.uses), over)
	return s
}

// boxed are the notices that come after a box Claude has said is up.
var boxed = map[string]bool{"permission_prompt": true, "elicitation_dialog": true, "elicitation_url_dialog": true}

// moveTo puts s in state, with Since = now when that is a change. Leaving
// NeedsYou clears what was asked. Working that stops to wait on A keeps when
// it started in Turn, and goes back to it once A has answered.
func moveTo(s Session, state State, now time.Time) Session {
	if s.State == state {
		return s
	}
	prev, started := s.State, s.Since
	if prev == NeedsYou {
		s.NeedsYou, s.Box, s.Under = "", "", nil
	}
	s.Stopped, s.Lifts = "", time.Time{}
	s.State = state
	s.Since = now
	switch {
	case prev == Working && state == NeedsYou:
		s.Turn = started
	case prev == NeedsYou && state == Working && !s.Turn.IsZero():
		s.Since = s.Turn
	}
	if state != NeedsYou {
		s.Turn = time.Time{}
	}
	return s
}

// firstLine is prompt's first non-blank line, trimmed and cut to PromptLength.
func firstLine(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return cut(line, PromptLength)
		}
	}
	return ""
}
