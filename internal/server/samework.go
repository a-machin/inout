package server

import (
	"strings"
	"time"
	"unicode"

	"github.com/AaronMachin/inout/internal/work"
)

// reuseWindow is how long after archiving a project still counts as the
// same work as a new one with its name or ticket.
const reuseWindow = 30 * 24 * time.Hour

// sameWork is the first project in list that a new project called name,
// with ticket, would likely duplicate: it isn't archived, or was archived
// within reuseWindow of now, and it has the same ticket (ignoring case) or
// the same name stem. A project archived before ArchivedAt was recorded
// counts as archived long ago.
func sameWork(name, ticket string, list []work.Project, now time.Time) (work.Project, bool) {
	stem := nameStem(name)
	for _, p := range list {
		if p.Archived && now.Sub(time.Unix(p.ArchivedAt, 0)) > reuseWindow {
			continue
		}
		if p.Ticket != "" && strings.EqualFold(p.Ticket, ticket) || stem != "" && nameStem(p.Name) == stem {
			return p, true
		}
	}
	return work.Project{}, false
}

// nameStem is a name's first two words, lower case, joined by a space (the
// one word when there is one). Words are runs of letters and digits.
func nameStem(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > 2 {
		words = words[:2]
	}
	return strings.Join(words, " ")
}
