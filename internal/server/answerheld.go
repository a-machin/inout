package server

import (
	"errors"
	"regexp"
	"strings"

	"github.com/AaronMachin/inout/internal/proc"
)

// Why text isn't typed at a program in a tab the session opened.
var (
	errPasswordHere = errors.New("is asking for a password or something else secret, which only the user types")
	errUsersAnswer  = errors.New("is asking something, and the user has typed there since you last ran a command in it, so it's theirs to answer. To answer it yourself, run the program in a new tab")
)

// secretHere is a line that asks for something secret and has nothing after it.
var secretHere = regexp.MustCompile(`(?i)\b(password|passphrase|passcode|pin|code|token|secret)\b[^:]*:\s*$`)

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
	// A shell can ask as well, with read, and then waits for a line.
	if waits, _ := waitsForLine(top); !waits && shellInFront(tab) {
		return nil
	}
	lines := tab.Term.SolidLines()
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			if secretHere.MatchString(lines[i]) {
				return errPasswordHere
			}
			break
		}
	}
	if tab.Record.UserIn && showsAsk(lines) {
		return errUsersAnswer
	}
	return nil
}
