package app

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

var peekTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Order: 0},
	{ID: "b", Name: "plugins", Kind: "claude", Running: true, State: "needs_you", NeedsYou: "Include the new plugin?", Order: 1},
	{ID: "c", Name: "logs", Kind: "shell", Order: 2},
}

// snapAsks is the history asks for snapshots sent since the last take, the
// rest of what was sent handed back too.
func snapAsks(sent []protocol.Message) []protocol.Message {
	var out []protocol.Message
	for _, m := range sent {
		if m.Type == protocol.TypeHistory && strings.HasPrefix(m.ID, snapAsk) {
			out = append(out, m)
		}
	}
	return out
}

// answerSnaps answers the asks for snapshots as a tab holding lines would.
func answerSnaps(h *harness, asks []protocol.Message, lines map[string][]string) []protocol.Message {
	h.t.Helper()
	var next []protocol.Message
	for _, ask := range asks {
		all := lines[ask.Tab]
		reply := protocol.Message{Type: protocol.TypeHistory, ID: ask.ID, Tab: ask.Tab, From: min(ask.From, len(all)), Total: len(all)}
		for i := reply.From; i < min(ask.From+ask.Count, len(all)); i++ {
			reply.PlainLines = append(reply.PlainLines, protocol.PlainLine{Text: all[i]})
		}
		h.server(reply)
		next = append(next, snapAsks(h.srv.take())...)
	}
	return next
}

// feed answers both of a snapshot's asks.
func feed(h *harness, asks []protocol.Message, lines map[string][]string) {
	h.t.Helper()
	answerSnaps(h, answerSnaps(h, asks, lines), lines)
}

func outLines(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, prefix+" line "+strconv.Itoa(i))
	}
	return out
}

func TestPeekShowsASessionWithoutGoingThere(t *testing.T) {
	h := start(t, testSettings(t), 160, 40, peekTabs)
	h.press("ctrl+b", "2") // a, under the waiting one
	focused := h.m.focused
	h.press("ctrl+shift+b")
	reads := len(h.m.reads.Visited)
	h.srv.take()
	h.press("space", "k") // a's peek, then up to b
	p, ok := h.m.shell.float.(*peekFloat)
	if !ok {
		t.Fatalf("space did not open the peek:\n%s", h.plain())
	}
	if p.tab() != "b" {
		t.Fatalf("peeking %q", p.tab())
	}
	sent := h.srv.take()
	for _, m := range sent {
		if m.Type == protocol.TypeShow {
			t.Fatalf("peeking sent %+v", m)
		}
	}
	asks := snapAsks(sent)
	if len(asks) == 2 {
		asks = asks[1:] // the first was a's, passed on the way
	}
	if len(asks) != 1 || asks[0].Tab != "b" || !asks[0].Plain || asks[0].Count != 0 {
		t.Fatalf("asks %+v", asks)
	}
	feed(h, asks, map[string][]string{"b": append(outLines("out", 200), "  indented last", "", "")})
	out := h.plain()
	for _, want := range []string{"needs you", "Include the new plugin?", "out line 199", "│   indented last", "read only"} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q in the peek:\n%s", want, out)
		}
	}
	if h.m.focused != focused || len(h.m.reads.Visited) != reads {
		t.Fatalf("peeking moved focus or marked something read")
	}
	h.press("esc")
	if h.m.shell.float != nil || h.m.shell.focus != BlockList {
		t.Fatalf("esc did not put it away")
	}
}

func TestPeekMovesAndGoes(t *testing.T) {
	h := start(t, testSettings(t), 160, 40, peekTabs)
	// Column 2 lists the waiting one first: b, a, c.
	h.press("ctrl+b", "2", "ctrl+shift+b", "space")
	p := h.m.shell.float.(*peekFloat)
	if p.tab() != "a" {
		t.Fatalf("peeking %q", p.tab())
	}
	h.press("j", "j")
	if p.tab() != "c" {
		t.Fatalf("j j peeks %q", p.tab())
	}
	h.srv.take()
	h.press("k", "k")
	if !slices.ContainsFunc(snapAsks(h.srv.take()), func(m protocol.Message) bool { return m.Tab == "b" }) {
		t.Fatal("moving to b did not ask for its screen")
	}
	h.press("enter")
	if h.m.shell.float != nil || h.m.focused != "b" || h.m.shell.focus != BlockTerminal {
		t.Fatalf("enter: float %v, focused %q, block %v", h.m.shell.float, h.m.focused, h.m.shell.focus)
	}
}

func TestPeekRefreshesOnlyWhileOpen(t *testing.T) {
	h := start(t, testSettings(t), 160, 40, peekTabs)
	h.press("ctrl+b", "2", "ctrl+shift+b", "space")
	h.srv.take()
	if !h.m.snaps.ticking {
		t.Fatal("no refresh is due")
	}
	h.update(snapTickMsg{})
	if len(snapAsks(h.srv.take())) != 1 || !h.m.snaps.ticking {
		t.Fatal("the tick should ask again and set the next")
	}
	h.press("space")
	h.update(snapTickMsg{})
	if len(snapAsks(h.srv.take())) != 0 || h.m.snaps.ticking {
		t.Fatal("with the peek closed nothing more is asked")
	}
}

func TestSpaceOnAHeadingStillFolds(t *testing.T) {
	h := sessionWindow(t, "a", sessionTabs())
	h.press("ctrl+shift+b")
	l := h.m.shell.list
	rows := l.rows(h.m)
	l.put(rows, slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrHeading }))
	h.press("space")
	if h.m.shell.float != nil {
		t.Fatalf("space on a heading opened %v", h.m.shell.float.Name())
	}
	if len(l.rows(h.m)) >= len(rows) {
		t.Fatal("space on the heading did not fold it")
	}
}

func TestSpaceOnAWaitingRowPeeks(t *testing.T) {
	h := start(t, testSettings(t), 160, 40, peekTabs)
	h.press("ctrl+shift+h", "ctrl+shift+h", "ctrl+shift+k", "space")
	p, ok := h.m.shell.float.(*peekFloat)
	if !ok || p.tab() != "b" {
		t.Fatalf("focus %v, float %v:\n%s", h.m.shell.focus, h.m.shell.float, h.plain())
	}
}
