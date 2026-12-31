package server

import (
	"errors"

	"github.com/AaronMachin/inout/internal/proc"
	"github.com/AaronMachin/inout/internal/term"
)

// Why text isn't typed at a program in a tab the session opened.
var (
	errPasswordHere = errors.New("is asking for a password or something else secret, which only the user types")
	errUsersAnswer  = errors.New("is asking something, and the user has typed there since you last ran a command in it, so it's theirs to answer. To answer it yourself, run the program in a new tab")
)

// answerHeld is why nothing may be typed in tab, which the session opened, now, nil when
// it may. A session answers the yes or no of a program its own last command there
// started, such as an installer. One the user has used since is theirs (UserIn), and a
// password always is. An agent has checks of its own.
func answerHeld(tab *Tab) error {
	if tab.Term == nil || runsClaude(tab) || otherAgent(tab) {
		return nil
	}
	top := tab.Term.ProgramPID()
	if proc.HidesLine(top) {
		return errPasswordHere
	}
	if shellInFront(tab) {
		if tab.Record.UserIn && shellQuestion(tab.Term) {
			return errUsersAnswer
		}
		return nil
	}
	rows, at := rowsOf(tab.Term)
	switch {
	case asksSecret(rows, at):
		return errPasswordHere
	case tab.Record.Draft && !tab.Record.DraftLeft:
		return errHeldDraft // a y with no enter yet, say, which this one's would send
	case tab.Record.UserIn && showsAsk(rows, at):
		return errUsersAnswer
	}
	return nil
}

// shellQuestion is whether a shell in front asks something itself, as zsh does before
// "rm *" and its read does. Only the cursor's row counts: above it is what ran before.
func shellQuestion(tm *term.Term) bool {
	rows, at := rowsOf(tm)
	return at >= 0 && at < len(rows) && (asksHere.MatchString(rows[at]) || isSecret(rows[at]))
}
