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
// one that stopped first, "" for none.
func (m *Model) signedOutTabs() (n int, first string) {
	var since int64
	for _, list := range [][]protocol.TabInfo{m.allTabs, m.openFloats()} {
		for _, t := range list {
			if !signedOut(t) {
				continue
			}
			if n++; first == "" || t.Since < since {
				first, since = standsFor(&t), t.Since
			}
		}
	}
	return n, first
}

// signedOutToast has one toast for every session the sign-in stops: put up at
// the first, and counting on while it shows. told is whether there were some
// before that A wasn't looking at.
func (m *Model) signedOutToast(told bool) {
	if told && (m.toast == nil || m.toast.kind != toastSignedOut) {
		return
	}
	n, first := m.signedOutTabs()
	m.startToast(&toast{tab: first, kind: toastSignedOut, count: n, until: m.now().Add(toastFor)})
	m.toastNew = true
}
