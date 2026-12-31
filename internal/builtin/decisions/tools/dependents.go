package tools

import (
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// Reopened is what reopenDependents did: the ids it reopened, and the ids of
// dependents already sent, which it only names.
type Reopened struct {
	Reopened []string
	Sent     []string
}

// reopenDependents is for a decision whose answer changed from previous.
// Every ready decision of the session that depends on
// it goes back to open in needs-you with its answer cleared and reopenedBy
// saying why. Open, live and parked ones are left alone, and so are sent ones
// (Claude has already acted on them), which are only named. One level deep:
// a cleared answer decided nothing for its own dependents. onWrite, when not
// nil, gets each decision written.
func reopenDependents(st *store.Store, session string, changed *store.Decision, previous *store.Answer, onWrite func(*store.Decision)) (Reopened, error) {
	var r Reopened
	at := now()
	decisions, _, err := st.ForSession(session)
	if err != nil {
		return r, err
	}
	for _, d := range decisions {
		if !contains(d.DependsOn, changed.ID) {
			continue
		}
		switch d.State {
		case "sent":
			r.Sent = append(r.Sent, d.ID)
		case "ready":
			d.ReopenedBy = &store.ReopenedBy{ID: changed.ID, At: at, Was: d.Answer}
			d.Answer = nil
			d.State = "open"
			d.Section = "needs-you"
			if err := st.Write(d); err != nil {
				return r, err
			}
			if onWrite != nil {
				onWrite(d)
			}
			r.Reopened = append(r.Reopened, d.ID)
		}
	}
	return r, nil
}

func andList(ids []string) string {
	if len(ids) <= 2 {
		return strings.Join(ids, " and ")
	}
	return strings.Join(ids[:len(ids)-1], ", ") + " and " + ids[len(ids)-1]
}

// reopenNotice is the notice for the list after an answer changed, or ""
// when nothing depended on it.
func reopenNotice(changedID string, r Reopened) string {
	var parts []string
	if len(r.Reopened) > 0 {
		parts = append(parts, "Reopened "+andList(r.Reopened)+".")
	}
	if len(r.Sent) > 0 {
		verb := "were"
		if len(r.Sent) == 1 {
			verb = "was"
		}
		parts = append(parts, andList(r.Sent)+" "+verb+" already sent.")
	}
	if len(parts) == 0 {
		return ""
	}
	return changedID + " changed. " + strings.Join(parts, " ")
}
