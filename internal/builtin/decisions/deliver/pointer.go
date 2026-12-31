// Package deliver gets the user's answers, questions and overrules back to Claude.
// What goes is a short pointer, queued with InOut (claude/deliver) and handed
// to Claude by InOut's Claude Code hook at its next prompt, tool or stop; the
// decision file stays the only copy of the answer. A decision is told once
// the pointer reached Claude, and sent once that session has read it with
// mcp__inout__decisions_get.
package deliver

import (
	"log"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Pointer is the message that tells Claude which decisions to read: answers
// first, then questions, then overrules, then withdrawals, each part only when it has ids.
func Pointer(answered, asked, overruled []string) string {
	return pointer(answered, asked, overruled, nil, false)
}

// mostTitle is how many characters of a title a message gives.
const mostTitle = 80

// nameOf is what a message calls it: its number and title, and its repository,
// which inRepo is true for, when its session has that number in another too. That
// is the folder's name, not the repository's: two repositories can share a name,
// and the tools' repo takes either. A title has no quote or line break left in it,
// so that readTold can tell where it ends. One not titled, as a build before titles
// queued it, is its number alone when that's enough: InOut knows a message it has
// given by its words as well as its id, so other words could go in twice.
func nameOf(it item, titled bool) (name string, inRepo bool) {
	st := store.Open(it.dir)
	d, err := st.Read(it.id)
	if err != nil {
		log.Printf("delivery: %v", err)
		return it.id, false
	}
	name = it.id
	if st.Shares(it.id, d.Session) {
		name, inRepo = name+" in "+filepath.Base(it.dir), true
	} else if !titled {
		return name, false
	}
	title := []rune(strings.ReplaceAll(strings.Join(strings.Fields(d.Title), " "), `"`, "'"))
	if len(title) > mostTitle {
		title = append(title[:mostTitle:mostTitle], '…')
	}
	if len(title) > 0 {
		name += ` ("` + string(title) + `")`
	}
	return name, inRepo
}

// pointer is Pointer. namesRepo is whether any is named with its repository
// ("d1 in garden-89abcdef"): the pointer then ends by saying to pass it, as the
// tools can't tell which is meant without it.
func pointer(answered, asked, overruled, withdrawn []string, namesRepo bool) string {
	var parts []string
	if len(answered) == 1 {
		parts = append(parts, "The person answered "+answered[0]+" in the decisions pane. Read it with mcp__inout__decisions_get and act on it; don't ask again. "+afterAnswers)
	} else if len(answered) > 1 {
		parts = append(parts, "The person answered "+list(answered)+" in the decisions pane. Read each with mcp__inout__decisions_get and act on them; don't ask again. "+afterAnswers)
	}
	if len(asked) == 1 {
		parts = append(parts, "The person asked about "+asked[0]+" in the decisions pane. Read it with mcp__inout__decisions_get and reply to the question in chat.")
	} else if len(asked) > 1 {
		parts = append(parts, "The person asked about "+list(asked)+" in the decisions pane. Read each with mcp__inout__decisions_get and reply to the questions in chat.")
	}
	if len(overruled) == 1 {
		parts = append(parts, "The person overruled your call on "+overruled[0]+". Read it with mcp__inout__decisions_get and change course.")
	} else if len(overruled) > 1 {
		parts = append(parts, "The person overruled your calls on "+list(overruled)+". Read each with mcp__inout__decisions_get and change course.")
	}
	if len(withdrawn) > 0 {
		parts = append(parts, "The person marked "+list(withdrawn)+" as not needed. If they said why, it's withdrawnReason in mcp__inout__decisions_get.")
	}
	if len(answered) > 0 || len(overruled) > 0 {
		parts = append(parts, outcomeLine)
	}
	if namesRepo && len(parts) > 0 {
		parts = append(parts, "Pass that repo to each decisions tool.")
	}
	return strings.Join(parts, "\n\n")
}

// afterAnswers ends the answers part, as the mod's answers prompt does.
const afterAnswers = "A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks."

// outcomeLine asks Claude to report back through decisions_outcome. It is one
// part, after the answers, questions and overrules, whenever there is at least
// one answer or overrule.
const outcomeLine = "Once you've acted on this, record what came of it with decisions_outcome."

// list is ids as a sentence lists them: "d3, d4 and d7".
func list(ids []string) string {
	if len(ids) == 1 {
		return ids[0]
	}
	return strings.Join(ids[:len(ids)-1], ", ") + " and " + ids[len(ids)-1]
}
