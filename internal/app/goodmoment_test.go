package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/keys"
	"github.com/AaronMachin/inout/internal/protocol"
)

const momentWords = "Nothing has needed you for 25 minutes. A good moment to get up · stop for today"

// momentHarness is a window w wide with the line up.
func momentHarness(t *testing.T, w int) (*harness, func(time.Duration)) {
	t.Helper()
	h := start(t, testSettings(t), w, 40, focusTabsList())
	step := h.clock()
	h.focusOn(nil, focusTabsList()...)
	h.moment()
	return h, step
}

func (h *harness) moment() {
	h.server(protocol.Message{Type: protocol.TypeGoodMoment, Moment: &protocol.Moment{Since: h.m.now().Add(-25 * time.Minute).Unix()}})
}

func TestTheGoodMomentLine(t *testing.T) {
	h, step := momentHarness(t, 160)
	if !strings.Contains(h.bar(), momentWords) {
		t.Fatalf("the bar says %q", h.bar())
	}
	step(2 * time.Minute)
	if !strings.Contains(h.bar(), "for 27 minutes") {
		t.Errorf("two minutes on the bar says %q", h.bar())
	}
	h.server(protocol.Message{Type: protocol.TypeGoodMoment})
	if strings.Contains(h.bar(), "get up") {
		t.Error("it's still there once the server says it's over")
	}
}

// What the bar has without the line it has with it, at the same place, but for
// keys: where there's no room for both, only the one that lists them all stays.
func TestTheGoodMomentLinePushesOnlyKeysOut(t *testing.T) {
	whole, short, fewer := 0, 0, 0
	for w := 40; w <= 220; w++ {
		h, _ := momentHarness(t, w)
		with := []rune(h.bar())
		h.server(protocol.Message{Type: protocol.TypeGoodMoment})
		without := []rune(h.bar())
		if strings.Contains(string(with), momentWords) {
			whole++
		} else if strings.Contains(string(with), momentShort) {
			short++
		}
		if len(with) < len(without) || len(with) > w {
			t.Fatalf("at %d columns the bar goes from %q to %q", w, string(without), string(with))
		}
		if w >= 80 && !strings.Contains(string(with), momentShort) {
			t.Fatalf("at %d columns the bar is %q", w, string(with))
		}
		if keysOut := strings.HasPrefix(string(with), "^b more keys  "); keysOut && strings.Contains(string(with), "get up") {
			fewer++
			continue
		}
		for i, r := range without {
			if r != ' ' && with[i] != r {
				t.Fatalf("at %d columns the bar goes from %q to %q", w, string(without), string(with))
			}
		}
	}
	if whole == 0 || short == 0 || fewer == 0 {
		t.Errorf("it was whole at %d widths, short at %d and in place of keys at %d", whole, short, fewer)
	}
}

func TestTheGoodMomentLineGoesAtAKeyOrWhenSomethingAsks(t *testing.T) {
	h, _ := momentHarness(t, 160)
	h.press("a")
	if strings.Contains(h.bar(), "get up") {
		t.Error("it's still there after a key")
	}
	h.moment()
	h.update(tea.PasteMsg{Content: "a"})
	if strings.Contains(h.bar(), "get up") {
		t.Error("it's still there after a paste")
	}
	h.moment()
	h.focusOn(nil, nowAsks(focusTabsList(), "l1", "which form?", h.m.now())...)
	if strings.Contains(h.bar(), "get up") {
		t.Error("it's still there with a session asking")
	}
	h.focusOn(&protocol.Focus{Project: "recipe", Since: 1}, nowAsks(focusTabsList(), "l1", "which form?", h.m.now())...)
	h.moment()
	if strings.Contains(h.bar(), "get up") {
		t.Error("in focus mode it's there with a session elsewhere asking")
	}
}

func TestAClickOnTheGoodMomentLineStopsItForToday(t *testing.T) {
	h, _ := momentHarness(t, 160)
	h.srv.take()
	h.clicked(strings.Index(h.bar(), "A good moment")+3, 39)
	h.srv.last(t, protocol.TypeGoodMoment)
	if got := h.bar(); !strings.Contains(got, momentsStopped) || strings.Contains(got, momentWords) {
		t.Errorf("the bar says %q", got)
	}
}

func TestGoodMomentsAreStoppedFromThePalette(t *testing.T) {
	h, _ := momentHarness(t, 160)
	has := func() bool {
		h.m.openPalette(false)
		defer h.m.CloseFloat()
		return slices.ContainsFunc(h.m.paletteResults(), func(it palItem) bool { return it.kind == palAction && it.action == keys.StopMoments })
	}
	if !has() {
		t.Fatal("it isn't in the palette")
	}
	h.srv.take()
	h.m.do(keys.StopMoments)
	h.srv.last(t, protocol.TypeGoodMoment)
	h.m.set.GoodMoments = false
	if has() {
		t.Error("it's in the palette with the setting off")
	}
}

// A click on the empty part of the bar brings the keys back, and a double click's
// second isn't for the one that comes up under it.
func TestADoubleClickBesideTheGoodMomentLineIsNoKey(t *testing.T) {
	h, step := momentHarness(t, 80)
	if !strings.HasPrefix(h.bar(), "^b more keys  ") {
		t.Fatalf("the bar is %q", h.bar())
	}
	bar := h.m.shellLayout().Bar
	x := bar.X + len("^b more keys · ")
	h.update(click(x, bar.Y))
	if !strings.Contains(h.bar(), "palette") {
		t.Fatalf("the keys aren't back: %q", h.bar())
	}
	h.update(click(x, bar.Y))
	if h.m.paletteUp() {
		t.Error("it opened the palette")
	}
	step(time.Second)
	h.update(click(x, bar.Y))
	if !h.m.paletteUp() {
		t.Errorf("a click of its own on %q doesn't open the palette", h.bar()[x-bar.X:])
	}
}
