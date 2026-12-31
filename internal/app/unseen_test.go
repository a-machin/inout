package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// What's drawn says when it had something in it that doesn't show, whichever way
// it's cleaned, and leaves what a language or an emoji is written with.
func TestDrawnTextSaysWhatWasHidden(t *testing.T) {
	const tags = "hello\U000e0072\U000e0075\U000e006e"
	const fine = "\U0001f468\u200d\U0001f373 \u0645\u06cc\u200c\u0634\u0648\u062f"
	for name, clean := range map[string]func(string) string{"cleanLine": cleanLine, "cleanWhole": cleanWhole, "cleanLines": cleanLines} {
		if got := clean(tags); got != "hello (3 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean("a\u200bb\u202ec"); got != "abc (2 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean("a\x1b]0;SECRET\x07b"); got != "ab (11 hidden characters taken out)" {
			t.Errorf("%s gave %+q", name, got)
		}
		if got := clean(fine); got != fine {
			t.Errorf("%s made %+q of an emoji and a word", name, got)
		}
	}
}

// What a plugin puts in its box is sent back to it, so what was hidden there is said
// over the box and not in it.
func TestAPluginsBoxHasNoNoteInIt(t *testing.T) {
	m := &Model{}
	m.inputArrived(protocol.Message{ID: "in1", Title: "Name", Text: "hello\u200b"})
	if p := m.plugInputs[0]; p.title != "Name (1 hidden character taken out)" || p.input.Value() != "hello" {
		t.Errorf("%q over %+q", p.title, p.input.Value())
	}
}

// "copy path" copies more than is shown, so the offer says when it does.
func TestAnOfferedPathSaysWhatWasHidden(t *testing.T) {
	h, _ := noteHarness(t)
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "b", ID: "o1", Path: "/tmp/a\u200b.md"})
	if p := h.plain(); !strings.Contains(p, "/tmp/a.md (1 hidden character taken out)") {
		t.Errorf("the offer is\n%s", p)
	}
}
