package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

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

func TestMotionRailSlideResizesOnceAtTheEnd(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.srv.take()
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
	if !h.m.moving() {
		t.Fatal("the rail doesn't slide")
	}
	*now = motionNow.Add(60 * time.Millisecond)
	h.update(motionTickMsg{})
	mid := content(h)
	h.srv.none(t, protocol.TypeShow)
	*now = motionNow.Add(160 * time.Millisecond)
	h.update(motionTickMsg{})
	shows := 0
	for _, m := range h.srv.take() {
		if m.Type == protocol.TypeShow {
			shows++
			if m.Shown[0].Cols != 114 {
				t.Errorf("the tab is resized to %d columns, want 114", m.Shown[0].Cols)
			}
		}
	}
	if shows != 1 {
		t.Fatalf("%d resizes after the slide, want 1", shows)
	}
	if h.m.moving() {
		t.Error("still moving after the slide ended")
	}
	if mid == content(h) {
		t.Error("the view 60 ms into the slide is the settled one")
	}
	h.update(motionTickMsg{})
	h.srv.none(t, protocol.TypeShow)
}

func TestMotionOffRailResizesAtOnce(t *testing.T) {
	h, _ := motionHarness(t, "off")
	h.srv.take()
	h.press("ctrl+b", "R")
	if got := cols(t, h); got != 114 {
		t.Errorf("the tab is %d columns, want 114 at once", got)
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

func TestMotionFlashesARailRowThatJustFinished(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+b", "R")
	*now = motionNow.Add(time.Second)
	h.update(motionTickMsg{})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("working", "")})
	start := *now
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("done", "")})
	*now = start.Add(100 * time.Millisecond)
	// Tab b's rail row is 3: the border, tab a, then the rule between projects.
	row := ansi.Cut(barRow(h, 3), 0, 4)
	if !strings.Contains(row, doneBg) || strings.Contains(fgBefore(row, "✓"), doneFg) {
		t.Errorf("tab b's rail row isn't a readable ✓ on the done colour at 100 ms: %q", row)
	}
	*now = start.Add(700 * time.Millisecond)
	h.update(motionTickMsg{})
	row = ansi.Cut(barRow(h, 3), 0, 4)
	if strings.Contains(row, doneBg) || !strings.Contains(fgBefore(row, "✓"), doneFg) {
		t.Errorf("tab b's rail row isn't back to a done ✓ at 700 ms: %q", row)
	}
}

// fgBefore is the last foreground colour set in row before mark.
func fgBefore(row, mark string) string {
	at := strings.Index(row, mark)
	if at < 0 {
		return ""
	}
	i := strings.LastIndex(row[:at], "38;2;")
	if i < 0 {
		return ""
	}
	end := i + 5
	for parts := 0; end < len(row) && parts < 3; end++ {
		if row[end] == ';' || row[end] == 'm' {
			parts++
		}
	}
	return row[i : end-1]
}

func TestMotionShrinkingBarLeavesNoHole(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.press("ctrl+b", "R")
	*now = motionNow.Add(60 * time.Millisecond)
	// Between the shrinking bar and the tab's frame, which stays put until the end.
	// The cells themselves, not only a colour code passing through.
	if gap := ansi.Cut(barRow(h, 10), 20, 27); !strings.Contains(gap, "48;2;20;21;30m ") {
		t.Errorf("the room the bar is leaving isn't the bar's background: %q", gap)
	}
}

func TestMotionFlashesARowThatJustFinished(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("working", "")})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("done", "")})
	*now = motionNow.Add(100 * time.Millisecond)
	// Tab b's rows are 3 and 4: the border, then tab a's two rows.
	if row := barRow(h, 3); !strings.Contains(row, doneBg) {
		t.Errorf("tab b's row isn't in the done colour 100 ms after it finished: %q", row)
	}
	if row := barRow(h, 4); strings.Contains(fgBefore(row, "✓"), doneFg) {
		t.Errorf("\"✓ done\" is drawn in the done colour on the done colour at 100 ms: %q", row)
	}
	if !h.m.moving() {
		t.Error("nothing moves while the row flashes")
	}
	*now = motionNow.Add(450 * time.Millisecond)
	if row := barRow(h, 3); strings.Contains(row, doneBg) || strings.Contains(row, "48;2;20;21;30") {
		t.Errorf("tab b's row isn't fading at 450 ms: %q", row)
	}
	*now = motionNow.Add(700 * time.Millisecond)
	h.update(motionTickMsg{})
	if row := barRow(h, 3); strings.Contains(row, doneBg) || !strings.Contains(row, "48;2;20;21;30") {
		t.Errorf("tab b's row isn't back to the bar's background at 700 ms: %q", row)
	}
	if row := barRow(h, 4); !strings.Contains(fgBefore(row, "✓"), doneFg) {
		t.Errorf("\"✓ done\" isn't back in the done colour at 700 ms: %q", row)
	}
	if h.m.moving() {
		t.Error("still moving after the flash")
	}
	// Once only: another tab list with b still done doesn't flash again.
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("done", "")})
	if h.m.moving() {
		t.Error("a tab that was already done flashes again")
	}
}

func TestMotionFlashLeavesAFlaggedRowPurple(t *testing.T) {
	h, now := motionHarness(t, "on")
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("working", "stuck on you")})
	h.server(protocol.Message{Type: protocol.TypeTabs, Tabs: doneTabs("done", "stuck on you")})
	*now = motionNow.Add(100 * time.Millisecond)
	row := barRow(h, 3)
	if strings.Contains(row, doneBg) || !strings.Contains(row, "48;2;44;34;80") {
		t.Errorf("a flagged row lost its purple to the done flash: %q", row)
	}
}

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

// The sliding bar is drawn over the fill behind it by its depth, not by
// the order the layers happen to be listed in.
func TestMotionSlidingBarIsAboveItsFill(t *testing.T) {
	h, _ := motionHarness(t, "on")
	h.press("ctrl+b", "R")
	layers := h.m.barLayers(h.m.barWidth())
	if len(layers) != 2 {
		t.Fatalf("%d layers while sliding, want the fill and the bar", len(layers))
	}
	if fill, bar := layers[0].GetZ(), layers[1].GetZ(); bar <= fill {
		t.Fatalf("the sliding bar is at depth %d, the fill at %d", bar, fill)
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
