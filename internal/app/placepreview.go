package app

// This file is what the settings place shows of a setting's effect: a small
// drawing beside the ones that change the look, of the choice the keys are on,
// and with space the window itself, with the settings in a strip under it.

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// placeStripH is the strip's height with its frame.
const placeStripH = 5

// aside reports whether f is the settings moved out of the window's way.
func (f *scopeFloat) aside(m *Model) bool {
	return f.scope == GlobalFloat && f.on == settingsTab && m.settingsPage != nil && m.settingsPage.aside
}

// frame is where f goes in window: the float's frame, or the strip along the
// bottom.
func (f *scopeFloat) frame(m *Model, window Rect) Rect {
	r := FloatFrame(window)
	if f.aside(m) {
		h := min(placeStripH, r.H)
		r.Y, r.H = max(window.Y+window.H-1-h, window.Y), h
	}
	return r
}

// stripEditor is the selected setting's editor when it can be used from the
// strip, or nil.
func (m *Model) stripEditor() placeStrip {
	e, _ := m.editorNow().(placeStrip)
	return e
}

// placeStripView is the strip: the setting, its choices, and what was said.
func (m *Model) placeStripView(w, h int) string {
	p, t := m.settingsPage, m.theme
	r, _ := p.row()
	plain := lipgloss.NewStyle()
	text, muted := plain.Foreground(t.Text), plain.Foreground(t.Muted)
	at, n := 0, 0
	for _, l := range p.list {
		if l.row >= 0 && m.placeCanSee(p.rows[l.row]) {
			if n++; p.rows[l.row].id() == r.id() {
				at = n
			}
		}
	}
	mark := "  "
	if r.changed {
		mark = plain.Foreground(t.Focus).Render(changedMark) + " "
	}
	place := strconv.Itoa(at) + " of " + strconv.Itoa(n) + " "
	name := " " + mark + text.Bold(true).Render(ansi.Truncate(r.label, max(w-len(place)-4, 1), "…"))
	if e := m.stripEditor(); e != nil && p.inside {
		lines := e.Strip(m, w)
		for i, l := range lines {
			lines[i] = cut(l, w)
		}
		return boxed(strings.Join(lines, "\n"), w, h)
	}
	lines := []string{fitStyled(name, max(w-len(place), 0), plain) + muted.Render(place)}
	row := "   "
	for _, h := range m.placeStripChoices(r, w) {
		row += h.text
	}
	lines = append(lines, row)
	said := "That's your own window above, with this on."
	style := muted
	if p.said != "" {
		if said = p.said; !p.kept {
			style = plain.Foreground(t.Red)
		}
	} else if r.when != "" {
		said = "It takes effect " + r.when + "."
	}
	lines = append(lines, style.Render("   "+said))
	for i, l := range lines {
		lines[i] = cut(l, w)
	}
	return boxed(strings.Join(lines, "\n"), w, h)
}

// stripChoice is one of the choices in the strip.
type stripChoice struct {
	text string
	placeHit
}

// placeStripChoices is r's choices side by side in w cells, from the one it
// has when they don't all fit, or its value between ‹ and ›.
func (m *Model) placeStripChoices(r settingRow, w int) []stripChoice {
	p, t := m.settingsPage, m.theme
	plain := lipgloss.NewStyle()
	v, x := p.now(r), 3
	var out []stripChoice
	add := func(s string, do func(m *Model) tea.Cmd) {
		n := ansi.StringWidth(s)
		out = append(out, stripChoice{s, placeHit{x, n, do}})
		x += n
	}
	if !r.picks() {
		say := plain.Foreground(t.Text).Render(m.placeValue(r))
		if r.kind != rowNumber {
			add(say, func(*Model) tea.Cmd { return nil })
			return out
		}
		side := func(right bool) func(*Model) tea.Cmd {
			return func(m *Model) tea.Cmd { m.placeSide(r, right, 1); return nil }
		}
		add(plain.Foreground(t.Focus).Render("‹ "), side(false))
		add(say, func(*Model) tea.Cmd { return nil })
		add(plain.Foreground(t.Focus).Render(" ›"), side(true))
		return out
	}
	cur, all := choiceAt(r, v), 3
	for _, c := range r.choices {
		all += ansi.StringWidth(c.label) + 6
	}
	from := 0
	if all > w {
		from = max(cur-1, 0)
	}
	for i := from; i < len(r.choices); i++ {
		dot, style := "○ ", plain.Foreground(t.Text)
		if i == cur {
			dot, style = "◉ ", plain.Foreground(t.Focus).Bold(true)
		}
		s := style.Render(dot+r.choices[i].label) + "    "
		if x+ansi.StringWidth(s) > w && i > from {
			break
		}
		add(s, func(m *Model) tea.Cmd { m.placePick(r, i); return nil })
	}
	return out
}

// placeStripKey is a key while the window shows over the strip. No letter
// changes a setting there, as space in a sentence is what brought it up.
func (m *Model) placeStripKey(k string) {
	p := m.settingsPage
	r, ok := p.row()
	switch k {
	case "space", " ", "esc", "enter":
		p.aside = false
	case "left", "right":
		if ok {
			m.placeSide(r, k == "right", 1)
		}
	case "up", "down", "k", "j", "ctrl+p", "ctrl+n":
		if len(k) == 1 && !m.set.Vim {
			return
		}
		by := 1
		if k == "up" || k == "k" || k == "ctrl+p" {
			by = -1
		}
		m.placeStripMove(by)
	}
}

// placeStripMove goes to the next setting that way that's one to see.
func (m *Model) placeStripMove(by int) {
	p := m.settingsPage
	for i := p.at(p.sel) + by; i >= 0 && i < len(p.list); i += by {
		if row := p.list[i].row; row >= 0 && m.placeCanSee(p.rows[row]) {
			m.placeSelect(p.rows[row].id())
			m.placeInto()
			m.placeScroll()
			return
		}
	}
}

// playSound plays the Mac's own sound called name, once, beside the keys.
// Elsewhere there's nothing to hear: the desktop has one sound for them all.
var playSound = func(name string) {
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = exec.CommandContext(ctx, "afplay", "/System/Library/Sounds/"+name+".aiff").Run()
	}()
}

// placeCanSee reports whether r is one to see on the window: what's picked in
// Look, and a project's colour. The themes have their own list for it.
func (m *Model) placeCanSee(r settingRow) bool {
	return r.picks() && !r.listsThemes() && (r.kind == rowColour || r.project == "" && groupOf(r) == "Look")
}

// placePreviews draw what a choice of a setting looks like, w cells wide, by
// the setting's name. What they draw is made up, and the theme's.
var placePreviews = map[string]func(m *Model, v any, w int) []string{
	"frames": func(m *Model, v any, w int) []string { return m.previewWindow(w, v == "all", false, true, true) },
	"layout": func(m *Model, v any, w int) []string {
		return m.previewWindow(w, m.set.Frames == "all", v == "compact", true, true)
	},
	"topBar": func(m *Model, v any, w int) []string {
		return m.previewWindow(w, m.set.Frames == "all", false, v == true, true)
	},
	"keyHints": func(m *Model, v any, w int) []string {
		return m.previewWindow(w, m.set.Frames == "all", false, true, v == true)
	},
	"tabIcons": func(m *Model, v any, w int) []string {
		icon := map[any]string{"emoji": "🍅 ", "symbols": symbolShapes[0] + " "}[v]
		t := m.theme
		plain := lipgloss.NewStyle()
		return []string{
			plain.Foreground(t.Muted).Render("A notification"),
			plain.Foreground(t.Text).Bold(true).Render(icon + "Pause and carry on"),
			plain.Foreground(t.Text).Render("Finished its reply"),
		}
	},
	"motion": func(m *Model, v any, w int) []string {
		t := m.theme
		plain := lipgloss.NewStyle()
		mark, say := "◌", "stays still"
		if v != "off" {
			mark, say = strings.Join(spinFrames, " "), "goes round while a session works"
		}
		return []string{plain.Foreground(t.Text).Render(mark) + plain.Foreground(t.Muted).Render("  "+say)}
	},
	"lineNumbers": func(m *Model, v any, w int) []string {
		t := m.theme
		plain := lipgloss.NewStyle()
		out := []string{}
		for i, line := range []string{"> let the timer be paused", "⏺ Edited timer.go", "  + t.paused = true"} {
			n := ""
			if v != "off" {
				n = strconv.Itoa(41+i) + "  "
			}
			out = append(out, plain.Foreground(t.Muted).Render(n)+plain.Foreground(t.Text).Render(line))
		}
		return out
	},
}

// previewWindow is a small window: two columns and a session, w cells wide.
func (m *Model) previewWindow(w int, boxes, strip, top, hints bool) []string {
	t := m.theme
	plain := lipgloss.NewStyle()
	w = min(w, 50)
	first, second := 13, 14
	names := []string{"Timer", "Tides", "Rain"}
	if strip {
		first, names = 7, []string{"Time", "Tide", "Rain"}
	}
	block := func(title string, rows []string, w int, lit bool) []string {
		if boxes || lit {
			return strings.Split(m.frameBox(title, "", w, 6, cutAll(rows, w-2), lit), "\n")
		}
		shade := plain.Background(t.Raised)
		out := []string{fitStyled(shade.Foreground(t.Muted).Render(" "+ansi.Truncate(title, max(w-2, 0), "…")), w, shade)}
		for i := range 5 {
			row := ""
			if i < len(rows) {
				row = " " + rows[i]
			}
			out = append(out, fitStyled(shade.Foreground(t.Text).Render(ansi.Truncate(row, max(w, 0), "…")), w, shade))
		}
		return out
	}
	a := block("PROJECTS", names, first, false)
	b := block("SESSIONS", []string{"Pause and carry on", "Tests"}, second, false)
	c := block("Pause and carry on", []string{"> let the timer be", "  paused"}, max(w-first-second, 8), true)
	var out []string
	if top {
		out = append(out, plain.Foreground(t.Muted).Render(ansi.Truncate(" ⇄  InOut   ▦ Overview   ⌕ Search", w, "")))
	}
	for i := range a {
		out = append(out, a[i]+b[i]+c[i])
	}
	if hints {
		out = append(out, plain.Foreground(t.Muted).Render(ansi.Truncate(" "+m.settingsPage.barKeys, w, "…")))
	}
	return out
}

// cutAll is rows one under another, none wider than w.
func cutAll(rows []string, w int) string {
	var out []string
	for _, r := range rows {
		out = append(out, ansi.Truncate(" "+r, max(w, 0), "…"))
	}
	return strings.Join(out, "\n")
}
