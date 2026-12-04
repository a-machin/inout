package app

// This file is pins: text pinned to a tab from copy mode or after a mouse
// copy, kept on the server with the tab.

import (
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
)

// maxPin is the most text one pin holds; the server refuses more.
const maxPin = 1 << 20

// copied is a mouse copy that can still be pinned: the tab it was copied in
// (the focused tab, never its float) and the text.
type copied struct {
	tab, text string
}

// pinText pins text to tab and says so in the strip. Blank text and text
// over 1 MB aren't sent.
func (m *Model) pinText(tab, text string) {
	switch {
	case strings.TrimSpace(text) == "":
		m.notice = "Nothing to pin"
		return
	case len(text) > maxPin:
		m.notice = "Too big to pin (over 1 MB)"
		return
	case tab == "":
		return
	}
	m.send(protocol.Message{Type: protocol.TypePin, Tab: tab, Text: text})
	if n := strings.Count(text, "\n") + 1; n == 1 {
		m.notice = "Pinned 1 line"
	} else {
		m.notice = "Pinned " + strconv.Itoa(n) + " lines"
	}
}

// pinCopied pins the last mouse copy to the tab it was copied in, once.
func (m *Model) pinCopied() {
	c := m.lastCopy
	if c == nil {
		m.notice = "Nothing copied with the mouse to pin"
		return
	}
	m.lastCopy = nil
	m.pinText(c.tab, c.text)
}
