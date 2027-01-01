package server

import (
	"errors"
	"strings"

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
	if list, err := programsUnder(top); err == nil {
		if program, is := keyProgramIn(top, list); is && program.ownText {
			switch {
			case editorSecret(rows, at):
				return errPasswordHere
			case tab.Record.UserIn && editorAsks(rows, at):
				return errUsersAnswer
			}
			return nil // the rest of its screen is only what's in a file
		}
	}
	waits, _ := waitsForLine(top)
	switch {
	case asksSecret(rows, at):
		return errPasswordHere
	case usersDraft(tab) && (waits || at >= 0 && at < len(rows) && beganAnswer(rows[at])):
		return errHeldDraft // this one's enter would send it. Other programs take a key at once
	case tab.Record.UserIn && showsAsk(rows, at):
		return errUsersAnswer
	}
	return nil
}

// usersDraft is whether something the user typed in tab waits there unsent. What they
// pressed in a program that took it, such as q in less, doesn't once that has ended.
func usersDraft(tab *Tab) bool {
	r := tab.Record
	return r.Draft && !r.DraftLeft && !(tab.DraftTaken && shellAtPrompt(r, tab.Term))
}

// draftTaken notes whether what the user has just typed in tab id went to a program that
// takes each key as it comes. It's asked as they type, so it looks at nothing slow.
func (s *Server) draftTaken(id string) {
	tab := s.tabs.Get(id)
	if tab == nil || tab.Term == nil || tab.Record.Kind != "shell" || !tab.Record.Draft {
		return
	}
	taken := false
	if !shellAtPrompt(tab.Record, tab.Term) {
		waits, ok := waitsForLine(tab.Term.ProgramPID())
		taken = ok && !waits
	}
	s.tabs.setDraftTaken(id, taken)
}

// shellQuestion is whether a shell in front asks something itself, as zsh does before
// "rm *". Only the cursor's row counts: above it is what ran before.
func shellQuestion(tm *term.Term) bool {
	rows, at := rowsOf(tm)
	return at >= 0 && at < len(rows) && shellAsksYou().MatchString(rows[at])
}

// bringsBack is whether text has a shell go on with a program it already had, which is
// whoever's it was.
func bringsBack(text string) bool {
	text = strings.TrimSpace(text)
	return text == "fg" || strings.HasPrefix(text, "fg ") || strings.HasPrefix(text, "%")
}
