package app

// This file is what stops every session, a failed sign-in or a usage limit:
// what the window says of all the sessions it stopped together. Two
// limits that lift at different times are apart.

import (
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// signedOut reports whether t's Claude stopped as its sign-in failed.
func signedOut(t protocol.TabInfo) bool {
	return t.State == "error" && t.OtherAgent == "" && t.Stopped == claude.SignedOut
}

// atLimit reports whether t's Claude stopped at a usage limit.
func atLimit(t protocol.TabInfo) bool {
	return t.State == "error" && t.OtherAgent == "" && strings.HasPrefix(t.Stopped, claude.UsageLimit)
}

// cause is what stopped a session: why, and when that lifts for a limit.
type cause struct {
	why   string
	lifts int64
}

func causeOf(t protocol.TabInfo) cause { return cause{t.Stopped, t.Lifts} }

// stopsAll reports whether what stopped t stops every session.
func stopsAll(t protocol.TabInfo) bool { return signedOut(t) || atLimit(t) }

// leftAtLimit reports whether t is still stopped at a limit that has lifted,
// with time for Claude to have carried on by itself.
func leftAtLimit(t protocol.TabInfo, now time.Time) bool {
	return atLimit(t) && t.Lifts > 0 && now.After(time.Unix(t.Lifts, 0).Add(claude.LiftWait))
}

// stoppedTogether is how many tabs of every project and floats is is true of,
// and the one that stopped first, its tab "" for none, leaving out those but
// is true of.
func (m *Model) stoppedTogether(is, but func(protocol.TabInfo) bool) (n int, first protocol.TabInfo, tab string) {
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.openFloats()} {
		for _, t := range list {
			if !is(t) {
				continue
			}
			n++
			if (tab == "" || t.Since < first.Since) && (but == nil || !but(t)) {
				first, tab = t, standsFor(&t)
			}
		}
	}
	return n, first, tab
}

// toCarryOn is how many sessions the palette's action starts again.
func (m *Model) toCarryOn() int {
	now := m.now()
	n, _, _ := m.stoppedTogether(func(t protocol.TabInfo) bool { return signedOut(t) || leftAtLimit(t, now) }, nil)
	return n
}

// limitTitle is why t stopped at a limit, to start a line with.
func limitTitle(t protocol.TabInfo) string {
	if t.Stopped == claude.UsageLimit {
		return "Usage limit reached"
	}
	return upperFirst(cleanLine(t.Stopped))
}

// togetherText is one line for the n sessions stopped as t is.
func togetherText(t protocol.TabInfo, n int, now time.Time) string {
	switch {
	case signedOut(t):
		return "Signed out: " + plural(n, "session") + " stopped"
	case leftAtLimit(t, now):
		return "Usage limit over: " + plural(n, "session") + " still stopped"
	}
	return limitTitle(t) + ": " + plural(n, "session") + " stopped"
}

// togetherHeadline is what Catch me up starts with while a failed sign-in or
// else a limit has sessions stopped, and what to do about it, "" for none.
func (m *Model) togetherHeadline(carryOn string) string {
	is := signedOut
	n, t, _ := m.stoppedTogether(is, nil)
	if n == 0 {
		if _, t, _ = m.stoppedTogether(atLimit, nil); t.ID == "" {
			return ""
		}
		n, t, _ = m.stoppedTogether(func(o protocol.TabInfo) bool { return atLimit(o) && causeOf(o) == causeOf(t) }, nil)
	}
	text := togetherText(t, n, m.now()) + ". "
	switch {
	case signedOut(t):
		return text + `Type /login in one, then "` + carryOn + `" in the palette.`
	case leftAtLimit(t, m.now()):
		return text + `Pick "` + carryOn + `" in the palette.`
	}
	return text + "They should carry on by themselves when it lifts."
}

// togetherToast is the one toast for every session stopped for why, which is
// to start with title. The server says when to put it up, and it counts on
// while it shows.
func (m *Model) togetherToast(title string, why cause) {
	n, _, tab := m.stoppedFor(why)
	n = max(n, 1) // the tabs may not say so yet
	m.startToast(&toast{tab: tab, kind: toastTogether, line: title, why: why, count: n, until: m.now().Add(toastFor)})
	m.toastNew = true
}

func (m *Model) stoppedFor(why cause) (int, protocol.TabInfo, string) {
	return m.stoppedTogether(func(t protocol.TabInfo) bool { return stopsAll(t) && causeOf(t) == why }, m.lookingAt)
}

// togetherMore counts on in that toast, if it's showing.
func (m *Model) togetherMore() {
	if m.toast == nil || m.toast.kind != toastTogether || m.toast.phase > 0 {
		return
	}
	n, _, tab := m.stoppedFor(m.toast.why)
	if n > m.toast.count {
		m.togetherToast(m.toast.line, m.toast.why)
	} else if m.toast.tab == "" {
		m.toast.tab = tab
	}
}

// causeOfNote is what stopped the sessions that n, an entry of the server's
// for all of them, is about.
func causeOfNote(n protocol.Notification) cause {
	switch {
	case n.Kind == protocol.NotifySignedOut:
		return cause{why: claude.SignedOut}
	case n.Name == "Usage limit reached":
		return cause{why: claude.UsageLimit}
	}
	return cause{strings.Replace(n.Name, "Usage", "usage", 1), n.Lifts}
}
