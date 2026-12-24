package app

// This file is Claude's sign-in failing, which stops every session: what the
// window says of them all together.

import (
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/protocol"
)

// signedOut reports whether t's Claude stopped as its sign-in failed.
func signedOut(t protocol.TabInfo) bool { return t.State == "error" && t.Stopped == claude.SignedOut }

// signedOutTabs is how many tabs of every project and floats that is, and the
// one that stopped first, "" for none, leaving out those but is true of.
func (m *Model) signedOutTabs(but func(protocol.TabInfo) bool) (n int, first string) {
	var since int64
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.openFloats()} {
		for _, t := range list {
			if !signedOut(t) {
				continue
			}
			n++
			if (first == "" || t.Since < since) && (but == nil || !but(t)) {
				first, since = standsFor(&t), t.Since
			}
		}
	}
	return n, first
}

// signedOutToast is the one toast for every session the sign-in stops. The
// server says when to put it up, and it counts on while it shows.
func (m *Model) signedOutToast() {
	n, first := m.signedOutTabs(m.lookingAt)
	n = max(n, 1) // the tabs may not say so yet
	m.startToast(&toast{tab: first, kind: toastSignedOut, count: n, until: m.now().Add(toastFor)})
	m.toastNew = true
}

// signedOutMore counts on in that toast, if it's showing.
func (m *Model) signedOutMore() {
	if m.toast == nil || m.toast.kind != toastSignedOut || m.toast.phase > 0 {
		return
	}
	n, first := m.signedOutTabs(m.lookingAt)
	if n > m.toast.count {
		m.signedOutToast()
	} else if m.toast.tab == "" {
		m.toast.tab = first
	}
}
