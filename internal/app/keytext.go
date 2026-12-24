package app

import "github.com/AaronMachin/inout/internal/keys"

// keyOr is action a's key as it's set, or for one with no key where to find
// it, so a sentence with it in reads well either way ("X opens a shell").
func (m *Model) keyOr(a keys.Action) string {
	if k := m.rowKey(a); k != "" {
		return k
	}
	return labelInPalette(a)
}

// columnsHidden says the columns are, and what brings them back.
func (m *Model) columnsHidden() string {
	return "The columns are hidden. " + m.keyOr(keys.Zoom) + " shows them"
}

// labelInPalette is how a sentence says action a is in the palette.
func labelInPalette(a keys.Action) string { return `"` + a.Label() + `" in the palette` }

// needYou is how the window says n sessions wait on the person.
func needYou(n int) string {
	if n == 1 {
		return "needs you"
	}
	return "need you"
}
