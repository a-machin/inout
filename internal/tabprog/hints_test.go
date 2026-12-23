package tabprog

import (
	"errors"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

// keyed is a view whose one hint is the last key pressed in it.
type keyed struct{ key, keys string }

func (k *keyed) Init() tea.Cmd  { return nil }
func (k *keyed) View() tea.View { return tea.NewView("") }
func (k *keyed) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p, ok := msg.(tea.KeyPressMsg); ok {
		k.key = p.String()
		k.keys += k.key
	}
	return k, nil
}
func (k *keyed) Hints() []protocol.TabHint { return []protocol.TabHint{{Key: k.key, Label: "it"}} }

// hinted is a keyed view whose sends are kept, failing with fail.
type hinted struct {
	m     tea.Model
	sent  []string
	fail  error
	waits []time.Duration // before each try again, none of them waited out
}

func newHinted() *hinted {
	h := &hinted{}
	h.m = WithHints(&keyed{key: "first"}, func(hs []protocol.TabHint) error {
		h.sent = append(h.sent, hs[0].Key)
		return h.fail
	})
	h.m.(*hintedView).after = func(d time.Duration, msg tea.Msg) tea.Cmd {
		h.waits = append(h.waits, d)
		return func() tea.Msg { return msg }
	}
	return h
}

// press presses key and gives what the view asks to be run.
func (h *hinted) press(key string) tea.Cmd {
	return h.update(tea.KeyPressMsg{Code: rune(key[0]), Text: key})
}

func (h *hinted) update(msg tea.Msg) tea.Cmd {
	_, cmd := h.m.Update(msg)
	return cmd
}

// A view's hints go as it starts and then only when they change.
func TestHintsSentWhenTheyChange(t *testing.T) {
	h := newHinted()
	h.update(h.m.Init()())
	if cmd := h.update(tea.FocusMsg{}); cmd != nil {
		t.Error("hints that are as they were are sent again")
	}
	if cmd := h.update(h.press("a")()); cmd != nil {
		t.Error("there's more to send after the change went")
	}
	if cmd := h.press("a"); cmd != nil {
		t.Error("the same hints are sent again")
	}
	if want := []string{"first", "a"}; !slices.Equal(h.sent, want) {
		t.Errorf("sent %q, want %q", h.sent, want)
	}
}

// One send is out at a time, so an older one can't land last: what changed
// meanwhile goes once it's answered, and only as it then is.
func TestHintsSentInOrder(t *testing.T) {
	h := newHinted()
	first := h.m.Init()
	if h.press("a") != nil || h.press("b") != nil {
		t.Fatal("a send went with one still out")
	}
	next := h.update(first())
	if next == nil {
		t.Fatal("what changed meanwhile isn't sent")
	}
	h.update(next())
	if want := []string{"first", "b"}; !slices.Equal(h.sent, want) {
		t.Errorf("sent %q, want %q", h.sent, want)
	}
}

// Hints that didn't go (the server is restarting, or doesn't know the call)
// are sent again after a while, not at once.
func TestHintsSentAgainAfterAFailure(t *testing.T) {
	h := newHinted()
	h.fail = errors.New("no server")
	wait := h.update(h.m.Init()())
	if wait == nil {
		t.Fatal("nothing tries again")
	}
	if h.press("a") != nil {
		t.Error("it's sent again before the wait is over")
	}
	h.fail = nil
	again := h.update(wait())
	if again == nil {
		t.Fatal("nothing is sent after the wait")
	}
	h.update(again())
	if want := []string{"first", "a"}; !slices.Equal(h.sent, want) {
		t.Errorf("sent %q, want %q", h.sent, want)
	}
}

// A server that refuses every time (an older one, or the board run by hand
// in a shell) is asked less and less often, and one that works is tried soon
// again when it next fails.
func TestHintsWaitLongerAfterEachFailure(t *testing.T) {
	h := newHinted()
	h.fail = errors.New("unknown call")
	again := h.m.Init()
	for range 7 {
		again = h.update(h.update(again())())
	}
	secs := func(ns ...int) (out []time.Duration) {
		for _, n := range ns {
			out = append(out, time.Duration(n)*time.Second)
		}
		return out
	}
	if want := secs(1, 2, 4, 8, 16, 30, 30); !slices.Equal(h.waits, want) {
		t.Errorf("waited %v, want %v", h.waits, want)
	}
	h.fail, h.waits = nil, nil
	h.update(again())
	h.fail = errors.New("no server")
	h.update(h.press("a")())
	if want := secs(1); !slices.Equal(h.waits, want) {
		t.Errorf("after one that went it waited %v, want %v", h.waits, want)
	}
}

// called is a call of the view's own being answered.
type called struct{ failed bool }

func (c called) Failed() bool { return c.failed }

// A call of the view's own that fails may be the server going before it
// saved the hints, so they're sent again though they're as they were.
func TestHintsSentAgainAfterTheViewsCallFails(t *testing.T) {
	h := newHinted()
	h.update(h.m.Init()())
	if h.update(called{}) != nil {
		t.Error("a call that went sends the hints again")
	}
	again := h.update(called{failed: true})
	if again == nil {
		t.Fatal("a call that failed doesn't send the hints again")
	}
	if h.update(again()) != nil {
		t.Error("they're sent more than once")
	}
	// One that fails with a send out may have failed after that went.
	out := h.press("a")
	h.update(called{failed: true})
	if again = h.update(out()); again == nil {
		t.Fatal("a call that failed during a send doesn't send the hints again")
	}
	if h.update(again()) != nil {
		t.Error("they're sent more than once")
	}
	if want := []string{"first", "first", "a", "a"}; !slices.Equal(h.sent, want) {
		t.Errorf("sent %q, want %q", h.sent, want)
	}
}
