package app

// This file is the window's small motion: the tab bar sliding between the
// full bar and the rail, pop-ups easing in, and the bar row of a tab that
// just finished flashing. Frames come from a tick every motionFrame that
// runs only while something moves. With motion off (the motion setting
// "off", or "auto" with macOS Reduce motion on) every view is its final
// state at once.

import (
	"context"
	"image/color"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/desktop"
	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/protocol"
)

const (
	// motionFrame is how often the view is redrawn while something moves.
	motionFrame = 16 * time.Millisecond
	// slideFor is how long the tab bar takes to slide between full and rail.
	slideFor = 150 * time.Millisecond
	// easeInFor is how long a pop-up takes to grow from easeFrom of its
	// size to all of it.
	easeInFor = 120 * time.Millisecond
	easeFrom  = 0.6
	// flashFor is how long a tab that just finished has its bar row in the
	// done colour; it fades back to the usual one over the last flashFade.
	flashFor  = 600 * time.Millisecond
	flashFade = 300 * time.Millisecond
	// reduceMotionWait is the longest the macOS Reduce motion setting is
	// waited for before it counts as off.
	reduceMotionWait = 500 * time.Millisecond
)

type (
	// motionTickMsg is a frame while something moves.
	motionTickMsg struct{}
	// reduceMotionMsg is the macOS Reduce motion setting, read once at start.
	reduceMotionMsg struct{ on bool }
)

// barSlide is the tab bar sliding from one width to another. The tab keeps
// the size it has beside a bar from wide until the slide ends.
type barSlide struct {
	from, to int
	start    time.Time
}

// motionOn reports whether the window moves: motion "on", or "auto" once
// macOS Reduce motion has been read as off. Until then it doesn't.
func (m *Model) motionOn() bool {
	switch m.set.Motion {
	case "on":
		return true
	case "auto", "":
		return m.reduceRead && !m.reduceMotion
	}
	return false
}

// readReduceMotion reads macOS Reduce motion away from the update loop, so
// start-up never waits on it.
func (m *Model) readReduceMotion() tea.Cmd {
	read := m.readReduce
	if read == nil {
		read = systemReduceMotion
	}
	return func() tea.Msg { return reduceMotionMsg{on: read()} }
}

// systemReduceMotion is the system's Reduce motion: macOS's through
// defaults, the Linux desktop's through desktop.ReduceMotion. When it can't
// be read, is slow or prints nothing, it counts as off.
func systemReduceMotion() bool {
	if runtime.GOOS != "darwin" {
		return linuxReduceMotion()
	}
	ctx, cancel := context.WithTimeout(context.Background(), reduceMotionWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "defaults", "read", "com.apple.universalaccess", "reduceMotion")
	cmd.WaitDelay = reduceMotionWait
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return reduceMotionIn(string(out))
}

// linuxReduceMotion asks the desktop: the settings portal over the session
// bus, then gsettings, then KDE's config.
func linuxReduceMotion() bool {
	var bus desktop.Bus
	if conn, err := desktop.SessionBus(); err == nil {
		defer conn.Close()
		bus = conn
	}
	run := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), reduceMotionWait)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.WaitDelay = reduceMotionWait
		out, err := cmd.Output()
		return string(out), err
	}
	home, _ := os.UserHomeDir()
	return desktop.ReduceMotion(bus, run, home)
}

// reduceMotionIn reports whether defaults' output says Reduce motion is on.
func reduceMotionIn(out string) bool { return strings.TrimSpace(out) == "1" }

// moving reports whether something is moving now.
func (m *Model) moving() bool {
	if m.slide != nil {
		return true
	}
	if !m.motionOn() {
		return false
	}
	now := m.now()
	if m.easing(now) {
		return true
	}
	for _, at := range m.flashes {
		if now.Sub(at) < flashFor {
			return true
		}
	}
	return false
}

// motionTick schedules the next frame while something moves and none is
// already on its way.
func (m *Model) motionTick() tea.Cmd {
	if m.motionTicking || !m.moving() {
		return nil
	}
	m.motionTicking = true
	return tea.Tick(motionFrame, func(time.Time) tea.Msg { return motionTickMsg{} })
}

// motionFrameCame ends what has finished moving: a slide that has run its
// time resizes the tab, once, and flashes that are over are forgotten.
func (m *Model) motionFrameCame() {
	m.motionTicking = false
	now := m.now()
	if m.slide != nil && now.Sub(m.slide.start) >= slideFor {
		m.slide = nil
		m.syncShow()
	}
	for id, at := range m.flashes {
		if now.Sub(at) >= flashFor {
			delete(m.flashes, id)
		}
	}
}

// ---- the tab bar sliding ----

// slideBar starts the bar sliding from the width it had, from, to the one
// it has now. With motion off, or nothing to slide, the tab is resized at once.
func (m *Model) slideBar(from int) {
	to := layout.BarCols(m.w, m.fullBarWidth(), m.railChosen, m.zoomed)
	if m.motionOn() && from > 0 && to > 0 && from != to {
		m.slide = &barSlide{from: from, to: to, start: m.now()}
		return
	}
	m.syncShow()
}

// stopSlide ends a slide at once, for whatever is about to resize the tab
// itself (a new window size, zoom).
func (m *Model) stopSlide() { m.slide = nil }

// drawnBarWidth is the width the bar is drawn at: between the two while it slides.
func (m *Model) drawnBarWidth() int {
	s := m.slide
	if s == nil {
		return m.barWidth()
	}
	t := min(float64(m.now().Sub(s.start))/float64(slideFor), 1)
	return s.from + int(math.Round(float64(s.to-s.from)*easeOut(max(t, 0))))
}

// slidingBar is the bar while it slides: the full bar cut to the width it
// has got to, its right edge kept, drawn over the tab.
func (m *Model) slidingBar(barW, bodyH int) string {
	if barW <= layout.RailCols {
		return m.tabBar(layout.RailCols, bodyH)
	}
	fullW := m.fullBarWidth()
	full := m.tabBar(fullW, bodyH)
	return shrinkBox(full, fullW, barW, lipgloss.Height(full))
}

// slideGround is the room the bar slides from, in the bar's background, so
// a shrinking bar leaves the bar's colour behind it rather than a hole
// until the tab moves over at the end.
func (m *Model) slideGround(bodyH int) string {
	w := 0
	if m.slide != nil {
		w = m.slide.from
	}
	row := lipgloss.NewStyle().Background(m.theme.Surface).Render(strings.Repeat(" ", w))
	return strings.TrimSuffix(strings.Repeat(row+"\n", bodyH), "\n")
}

// easeOut is fast at first and slows to a stop: t from 0 to 1.
func easeOut(t float64) float64 { return 1 - math.Pow(1-t, 3) }

// ---- pop-ups easing in ----

// easeAnchor is the point a pop-up grows from.
type easeAnchor int

const (
	easeCentre easeAnchor = iota
	easeTopLeft
	easeTopRight
	easeBottomLeft
	easeBottomRight
)

// easeFromCorner is the anchor for a keyPopup corner setting.
func easeFromCorner(corner string) easeAnchor {
	switch corner {
	case "top-left":
		return easeTopLeft
	case "top-right":
		return easeTopRight
	case "bottom-right":
		return easeBottomRight
	}
	return easeBottomLeft
}

// startEaseIn is called when a pop-up opens, so it eases in. Any pop-up can
// use it: call startEaseIn when it opens and draw it through easeIn.
func (m *Model) startEaseIn() {
	m.easeStart = time.Time{}
	if m.motionOn() {
		m.easeStart = m.now()
	}
}

// easing reports whether the pop-up that opened last is still growing.
func (m *Model) easing(now time.Time) bool {
	return !m.easeStart.IsZero() && now.Sub(m.easeStart) < easeInFor
}

// easeIn is a pop-up's box as it shows now, and where it goes, given the
// box at its full size at x, y: from easeFrom of its size to all of it
// over easeInFor after startEaseIn, around anchor. Its border is kept;
// what is inside is cut on the right and at the bottom. With motion off,
// or once it has grown, it is the box as it is.
func (m *Model) easeIn(box string, x, y int, anchor easeAnchor) (string, int, int) {
	now := m.now()
	if !m.motionOn() || !m.easing(now) {
		return box, x, y
	}
	w, h := lipgloss.Width(box), lipgloss.Height(box)
	nw, nh := m.easedSize(w, h, now)
	small := shrinkBox(box, w, nw, nh)
	switch anchor {
	case easeCentre:
		x, y = x+(w-nw)/2, y+(h-nh)/2
	case easeTopRight:
		x += w - nw
	case easeBottomLeft:
		y += h - nh
	case easeBottomRight:
		x, y = x+w-nw, y+h-nh
	}
	return small, x, y
}

// easedSize is the size a w by h pop-up has got to at now, while easing.
func (m *Model) easedSize(w, h int, now time.Time) (int, int) {
	t := max(float64(now.Sub(m.easeStart))/float64(easeInFor), 0)
	scale := easeFrom + (1-easeFrom)*easeOut(t)
	return min(max(int(math.Round(float64(w)*scale)), 2), w), min(max(int(math.Round(float64(h)*scale)), 2), h)
}

// floatEasing reports whether a float that began easing in at since (its
// easeStart then) is still growing. A pop-up that has opened since doesn't
// start the float over.
func (m *Model) floatEasing(since time.Time) bool {
	return m.motionOn() && since.Equal(m.easeStart) && m.easing(m.now())
}

// easedRect is r, where a float goes, at the size it shows now, growing
// from its centre. The float draws itself at r's size and cuts it down with
// shrinkBox.
func (m *Model) easedRect(r Rect, since time.Time) Rect {
	if !m.floatEasing(since) {
		return r
	}
	w, h := m.easedSize(r.W, r.H, m.now())
	return Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
}

// shrinkBox cuts a box w cells wide down to nw×nh, keeping its border: the
// rows above its bottom edge go from the end, and the columns left of its
// right edge from the right.
func shrinkBox(box string, w, nw, nh int) string {
	lines := strings.Split(box, "\n")
	if nh < len(lines) {
		lines = append(lines[:nh-1:nh-1], lines[len(lines)-1])
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, nw-1, "") + ansi.Cut(l, w-1, w)
	}
	return strings.Join(lines, "\n")
}

// ---- a finished tab's row flashing ----

// flashDone starts the flash of each tab that has just become done, from
// the tab list before, old. A tab new to the list doesn't flash.
func (m *Model) flashDone(old []protocol.TabInfo) {
	if !m.motionOn() {
		return
	}
	was := map[string]string{}
	for _, t := range old {
		was[t.ID] = t.State
	}
	for _, t := range m.allTabs {
		if before, ok := was[t.ID]; ok && t.State == "done" && before != "done" {
			if m.flashes == nil {
				m.flashes = map[string]time.Time{}
			}
			m.flashes[t.ID] = m.now()
		}
	}
}

// flashed is the background for a tab's bar row whose usual one is usual:
// the done colour at full strength just after it finished, fading back to
// usual over the end of the flash. A tab Claude flagged keeps its own.
func (m *Model) flashed(tab protocol.TabInfo, usual color.Color) color.Color {
	return m.flashMix(tab, m.theme.Done, usual)
}

// flashedText is the colour for what a tab's bar row draws in the done
// colour (its "✓ done", the rail's ✓), whose usual one is usual: the bar's
// background while the row is the done colour at full strength, so it can
// still be read, fading back to usual with the row.
func (m *Model) flashedText(tab protocol.TabInfo, usual color.Color) color.Color {
	return m.flashMix(tab, m.theme.Surface, usual)
}

// flashMix is during a tab's flash: at the flash's full strength, then
// fading back to usual; usual when the tab isn't flashing.
func (m *Model) flashMix(tab protocol.TabInfo, during, usual color.Color) color.Color {
	at, ok := m.flashes[tab.ID]
	if !ok || tab.Look != "" || !m.motionOn() {
		return usual
	}
	e := m.now().Sub(at)
	switch {
	case e < 0 || e >= flashFor:
		return usual
	case e < flashFor-flashFade:
		return during
	}
	return blend(during, usual, float64(e-(flashFor-flashFade))/float64(flashFade))
}

// blend is a mixed with b: f of b, the rest a.
func blend(a, b color.Color, f float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	mix := func(x, y uint32) uint8 {
		return uint8(math.Round((float64(x>>8)*(1-f) + float64(y>>8)*f)))
	}
	return color.RGBA{R: mix(ar, br), G: mix(ag, bg), B: mix(ab, bb), A: 0xff}
}
