package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/AaronMachin/inout/internal/protocol"
)

var motionNow = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// motionHarness is a 120×30 window on threeTabs with motion set to motion
// and a clock that only moves when the test moves it.
func motionHarness(t *testing.T, motion string) (*harness, *time.Time) {
	t.Helper()
	s := testSettings(t)
	s.Motion = motion
	h := start(t, s, 120, 30, threeTabs)
	now := motionNow
	h.m.now = func() time.Time { return now }
	return h, &now
}

// content is the view's text and colours, without the cursor.
func content(h *harness) string { return h.m.View().Content }

func TestMotionOffShowsThePaletteSettledAtOnce(t *testing.T) {
	off, _ := motionHarness(t, "off")
	off.press("ctrl+alt+p")
	opened := content(off)
	settled, now := motionHarness(t, "on")
	settled.press("ctrl+alt+p")
	*now = now.Add(time.Second)
	if opened != content(settled) {
		t.Fatal("with motion off the palette doesn't show at its full size straight away")
	}
	if off.m.moving() {
		t.Error("something moves with motion off")
	}
}

func TestMotionEasesThePaletteIn(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+alt+p")
	*now = motionNow.Add(200 * time.Millisecond)
	settled := content(h)
	*now = motionNow.Add(60 * time.Millisecond)
	if content(h) == settled {
		t.Fatal("the palette is at its full size 60 ms after opening")
	}
	if h.m.cursor() != nil {
		t.Error("the query's cursor shows while the palette is still growing")
	}
	*now = motionNow.Add(200 * time.Millisecond)
	if content(h) != settled {
		t.Error("the palette isn't at its full size 200 ms after opening")
	}
}

func TestMotionEasesTheOfferAndKeyPopupIn(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.server(protocol.Message{Type: protocol.TypeOffer, Tab: "a", ID: "o1", Path: "/home/me/one/plan.md"})
	if h.m.mode != modeOffer {
		t.Fatal("the offer didn't show")
	}
	early := content(h)
	*now = motionNow.Add(200 * time.Millisecond)
	if content(h) == early {
		t.Error("the offer's pop-up showed at its full size at once")
	}

	h, now = motionHarness(t, "on")
	h.press("ctrl+b")
	h.update(popupMsg{seq: h.m.prefixSeq})
	early = content(h)
	*now = motionNow.Add(200 * time.Millisecond)
	if content(h) == early {
		t.Error("the key popup showed at its full size at once")
	}
}

func TestMotionKeyPopupGrowsFromItsCorner(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+b")
	h.update(popupMsg{seq: h.m.prefixSeq})
	x, y, w, ph := h.m.popupRect()
	box, bx, by := h.m.easeIn(h.m.popup(), x, y, easeFromCorner(h.m.set.KeyPopup.Corner))
	// Bottom-left: the left edge and the bottom stay where they are.
	if bx != x || by+strings.Count(box, "\n")+1 != y+ph {
		t.Errorf("the growing popup is at %d,%d, %d rows; the full one at %d,%d, %d rows", bx, by, strings.Count(box, "\n")+1, x, y, ph)
	}
	if got := lipgloss.Width(box); got >= w {
		t.Errorf("the growing popup is %d wide, the full one %d", got, w)
	}
	*now = motionNow.Add(time.Second)
	if full, _, _ := h.m.easeIn(h.m.popup(), x, y, easeFromCorner(h.m.set.KeyPopup.Corner)); full != h.m.popup() {
		t.Error("the popup isn't its full self once it has grown")
	}
}

// doneTabs is threeTabs with b's Claude working, and look on it when flagged.
func doneTabs(state, look string) []protocol.TabInfo {
	tabs := append([]protocol.TabInfo(nil), threeTabs...)
	tabs[1].State, tabs[1].Look = state, look
	return tabs
}

// barRow is the full bar's row r (0 is its top border), as drawn.
func barRow(h *harness, r int) string {
	return h.view()[r]
}

const (
	doneBg = "48;2;158;206;106"
	doneFg = "38;2;158;206;106"
)

func TestMotionOffNoFlash(t *testing.T) {
	h, now := motionHarness(t, "off")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("working", "")})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("done", "")})
	*now = motionNow.Add(100 * time.Millisecond)
	if row := barRow(h, 3); strings.Contains(row, doneBg) {
		t.Errorf("the row flashes with motion off: %q", row)
	}
}

func TestMotionNoTickWhenNothingMoves(t *testing.T) {
	h, _ := motionHarness(t, "on")
	h.press("j")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: threeTabs})
	if h.m.moving() || h.m.motionTicking {
		t.Fatal("a motion tick is scheduled with nothing moving")
	}
	h.press("ctrl+alt+p")
	if !h.m.motionTicking {
		t.Fatal("no motion tick while the palette grows")
	}
}

func TestMotionAutoFollowsReduceMotion(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		s := testSettings(t)
		if s.Motion != "auto" {
			t.Fatalf("motion defaults to %q, want auto", s.Motion)
		}
		m := New(newFake(), Options{Settings: s, ReduceMotion: func() bool { return reduce }})
		if m.motionOn() {
			t.Error("motion is on before Reduce motion was read")
		}
		m.Update(m.readReduceMotion()())
		if m.motionOn() == reduce {
			t.Errorf("Reduce motion %v gives motion %v", reduce, m.motionOn())
		}
	}
	s := testSettings(t)
	s.Motion = "on"
	if m := New(newFake(), Options{Settings: s, ReduceMotion: func() bool { return true }}); !m.motionOn() {
		t.Error(`motion "on" isn't on`)
	}
}

func TestReduceMotionParsesDefaultsOutput(t *testing.T) {
	for out, want := range map[string]bool{"1\n": true, "0\n": false, "": false, "garbage": false} {
		if got := reduceMotionIn(out); got != want {
			t.Errorf("%q gives %v, want %v", out, got, want)
		}
	}
}

// On Linux the setting comes from the desktop; with no session bus and no
// gsettings, KDE's kdeglobals is what answers.
func TestSystemReduceMotionLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "kdeglobals"), []byte("[KDE]\nAnimationDurationFactor=0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	if !systemReduceMotion() {
		t.Error("Reduce motion should read as on from kdeglobals")
	}
}
