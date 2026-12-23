package term

import (
	"fmt"
	"io"
	"slices"

	"github.com/AaronMachin/inout/internal/kitty"
	"github.com/AaronMachin/inout/internal/store"
	"github.com/AaronMachin/inout/internal/theme"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

// Modes the server tracks itself, by DECSET number.
var (
	mouseTracking = []int{1000, 1002, 1003}
	mouseModes    = []int{1000, 1002, 1003, 1006}
	altModes      = []int{1049, 1047, 47}
	bracketed     = 2004
	focusEvents   = 1004
	themeNews     = 2031
)

// modeState is what a program has asked of its terminal that x/vt either
// doesn't handle (the kitty keyboard flags) or that the server needs to know
// (mouse tracking, the alternate screen, and bracketed paste and focus
// events, which a restart whose replay has lost the program's request must
// put back). It is guarded
// by Term.mu; the handlers run inside emu.Write, which is only called with
// Term.mu held.
type modeState struct {
	kitty     kitty.Stack
	mouse     map[int]bool
	alt       bool
	bracketed bool
	focus     bool // focus events (1004)
	theme     bool // told of light and dark (2031)
}

// registerModeHandlers adds the kitty keyboard handlers and the DECSET
// trackers to emu. Handlers registered later run first, and returning false
// lets x/vt's own handler run after ours.
func registerModeHandlers(emu *vt.Emulator, s *modeState) {
	reply := emu.InputPipe()

	emu.RegisterCsiHandler(ansi.Command('>', 0, 'u'), func(p ansi.Params) bool {
		f, _, _ := p.Param(0, 0)
		s.kitty.Push(kitty.Flags(f))
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('<', 0, 'u'), func(p ansi.Params) bool {
		n, _, _ := p.Param(0, 1)
		s.kitty.Pop(n)
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('=', 0, 'u'), func(p ansi.Params) bool {
		f, _, _ := p.Param(0, 0)
		mode, _, _ := p.Param(1, 1)
		s.kitty.Set(kitty.Flags(f), mode)
		return true
	})
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'u'), func(ansi.Params) bool {
		// The reader goroutine drains the pipe, so this write can't block for long.
		io.WriteString(reply, fmt.Sprintf("\x1b[?%du", s.kitty.Current()))
		return true
	})

	track := func(set bool) vt.CsiHandler {
		return func(p ansi.Params) bool {
			p.ForEach(-1, func(_, mode int, _ bool) {
				switch {
				case slices.Contains(mouseModes, mode):
					if set {
						s.mouse[mode] = true
					} else {
						delete(s.mouse, mode)
					}
				case slices.Contains(altModes, mode):
					s.alt = set
				case mode == bracketed:
					s.bracketed = set
				case mode == focusEvents:
					s.focus = set
				case mode == themeNews:
					s.theme = set
				}
			})
			return false
		}
	}
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'h'), track(true))
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'l'), track(false))
	// A full reset (ESC c, which `reset` sends) turns all of these
	// off in x/vt. Ours must follow, or the window would go on giving presses
	// and wheel notches to a program that asked for neither.
	emu.RegisterEscHandler('c', func() bool {
		clear(s.mouse)
		s.alt, s.bracketed, s.focus, s.theme = false, false, false, false
		return false
	})
}

// registerThemeHandlers has emu answer a program that asks for its colours, or
// whether it's light or dark, with the theme as it is then.
func registerThemeHandlers(emu *vt.Emulator, s *modeState) {
	reply := emu.InputPipe()
	for _, cmd := range []int{10, 11, 12} { // text, background, cursor
		emu.RegisterOscHandler(cmd, func([]byte) bool {
			if t := theme.Current(); t.Paint {
				emu.SetDefaultForegroundColor(t.Text)
				emu.SetDefaultBackgroundColor(t.Background)
				emu.SetDefaultCursorColor(t.Text)
			} else {
				// The terminal's own colours show, which InOut doesn't know: x/vt's
				// white on black, as the dark theme is for a dark terminal.
				emu.SetDefaultForegroundColor(nil)
				emu.SetDefaultBackgroundColor(nil)
				emu.SetDefaultCursorColor(nil)
			}
			return false // x/vt answers, with the program's own colour if it set one
		})
	}
	emu.RegisterCsiHandler(ansi.Command('?', 0, 'n'), func(p ansi.Params) bool {
		if n, _, _ := p.Param(0, 0); n != 996 {
			return false
		}
		io.WriteString(reply, lightOrDark())
		return true
	})
	// Neovim asks whether the mode is there before it turns it on.
	emu.RegisterCsiHandler(ansi.Command('?', '$', 'p'), func(p ansi.Params) bool {
		if n, _, _ := p.Param(0, 0); n != themeNews {
			return false
		}
		is := ansi.ModeReset
		if s.theme {
			is = ansi.ModeSet
		}
		io.WriteString(reply, ansi.ReportMode(ansi.DECMode(themeNews), is))
		return true
	})
}

// lightOrDark is a terminal's report of whether it's light or dark.
func lightOrDark() string {
	if theme.IsLight(theme.Current()) {
		return "\x1b[?997;2n"
	}
	return "\x1b[?997;1n"
}

// restore puts saved modes back: the kitty stack directly, the alternate
// screen, mouse modes, bracketed paste and focus events as the DECSET
// sequences the program sent, so x/vt's own state matches ours.
func (s *modeState) restore(emu *vt.Emulator, m store.Modes) {
	s.restoreKitty(m.Kitty)
	if m.AltScreen {
		emu.WriteString("\x1b[?1049h")
	}
	for _, mode := range m.Mouse {
		if slices.Contains(mouseModes, mode) {
			emu.WriteString(fmt.Sprintf("\x1b[?%dh", mode))
		}
	}
	if m.BracketedPaste {
		emu.WriteString(fmt.Sprintf("\x1b[?%dh", bracketed))
	}
	if m.FocusEvents {
		emu.WriteString(fmt.Sprintf("\x1b[?%dh", focusEvents))
	}
	if m.ThemeNews {
		emu.WriteString(fmt.Sprintf("\x1b[?%dh", themeNews))
	}
}

// restoreKitty replaces the kitty stack with a saved snapshot.
func (s *modeState) restoreKitty(saved []int) {
	flags := make([]kitty.Flags, len(saved))
	for i, f := range saved {
		flags[i] = kitty.Flags(f)
	}
	s.kitty.Restore(flags)
}

// snapshot is the modes to save with the tab's record.
func (s *modeState) snapshot() store.Modes {
	m := store.Modes{AltScreen: s.alt, BracketedPaste: s.bracketed, FocusEvents: s.focus, ThemeNews: s.theme}
	for _, f := range s.kitty.Snapshot() {
		m.Kitty = append(m.Kitty, int(f))
	}
	for mode := range s.mouse {
		m.Mouse = append(m.Mouse, mode)
	}
	slices.Sort(m.Mouse)
	return m
}

// tracksMouse reports whether the program asked for mouse reports.
func (s *modeState) tracksMouse() bool {
	for _, mode := range mouseTracking {
		if s.mouse[mode] {
			return true
		}
	}
	return false
}
