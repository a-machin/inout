// Package theme holds every colour and border the app draws with, as named
// tokens, so the look can change in one place.
package theme

import (
	"fmt"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"

	"charm.land/lipgloss/v2"
)

// Theme is the app's colours and border. Every colour is truecolour.
type Theme struct {
	Background color.Color // the window's own background: the text on a badge
	Surface    color.Color // the background of a panel: a block without a frame, under frames "focused"
	Raised     color.Color // the background of what sits over the tab: the key popup and the palette
	Border     color.Color // the border of a block without focus, and the frame with no tab
	Muted      color.Color // secondary text: folders, numbers, labels, hints
	Text       color.Color // ordinary text
	Accent     color.Color // what a plugin calls "accent"; the window's own accent is Focus
	Selected   color.Color // the background of the selected tab
	Highlight  color.Color // what a plugin calls "highlight": behind its chosen row
	CopyBadge  color.Color // the background of the COPY badge in the strip
	Running    color.Color // a shell tab with a program running, and a Claude's context at 80% or more
	NeedsYou   color.Color // purple means you: ● a Claude waiting on you, ✦ a flagged tab, ◆ a decision. Nothing else uses it
	Working    color.Color // a Claude working
	Done       color.Color // a Claude finished its turn
	Look       color.Color // the border and title of the note with Claude's look line, and a flagged tab's rail symbol
	// Red is something gone wrong or stuck: a blocked plan in Claude's
	// record.
	Red   color.Color
	Focus color.Color // what has the keys, what's open or chosen, and the keys to press; not Accent, which is purple, which means you
	Plan  color.Color // a plan's bar
	// The bars along the top and bottom, a button on one, the cap its key is
	// on, and what the pointer is over.
	Bar      color.Color
	Button   color.Color
	KeyCap   color.Color
	Came     color.Color // behind a line a diff adds
	Gone     color.Color // and one it takes away
	Waits    color.Color // behind a row that needs you
	Hover    color.Color // a button or a chosen row under the pointer
	HoverRow color.Color // any other row under it
	Open     color.Color // behind the row or button of what's open, whose text is Focus
	// Symbols are the 8 colours of the tab symbols under tabIcons "symbols".
	Symbols [8]color.Color
	// Hardest is the background a row can have that words read worst on. A
	// colour that isn't the theme's (a repo's) is made to read on it.
	Hardest color.Color
	// Paint is whether the window paints Background itself. The shipped dark
	// leaves the terminal's own.
	Paint bool
	// Edge is rounded; a square look would be lipgloss.NormalBorder().
	Edge lipgloss.Border
}

// Default is InOut's look, the shipped dark.json.
var Default = sync.OnceValue(func() Theme { return shipped("dark") })

// Light is the look on a light background, the shipped light.json.
var Light = sync.OnceValue(func() Theme { return shipped("light") })

var current atomic.Pointer[Theme]

// Use sets the theme Current is, for the process that starts programs.
func Use(t Theme) { current.Store(&t) }

// Current is the theme Use last set, the default before it has.
func Current() Theme {
	if t := current.Load(); t != nil {
		return *t
	}
	return Default()
}

// RepoColours are the colours a repo can take, in the order they are
// handed out. None is close to a colour a tab's state uses (purple, which
// only ever means you, amber and green).
var RepoColours = []string{
	"#7dcfff", "#ff7eb6", "#d8c4a0", "#e8955a",
	"#73daca", "#f7768e", "#b4f9f8", "#c0caf5",
}

// named is the colours a plugin is told, by the names the plugin API uses,
// in the order the spec lists them. CopyBadge is InOut's own and left
// out.
func named(t Theme) []struct {
	name   string
	colour color.Color
} {
	return []struct {
		name   string
		colour color.Color
	}{
		{"background", t.Background}, {"surface", t.Surface}, {"raised", t.Raised}, {"border", t.Border},
		{"muted", t.Muted}, {"text", t.Text}, {"accent", t.Accent}, {"selected", t.Selected},
		{"highlight", t.Highlight}, {"running", t.Running}, {"needs_you", t.NeedsYou}, {"working", t.Working},
		{"done", t.Done}, {"look", t.Look}, {"red", t.Red},
		{"button", t.Button}, {"key_cap", t.KeyCap}, {"hover", t.Hover}, {"hover_row", t.HoverRow},
	}
}

// hex is c as #rrggbb.
func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// Names is the theme's colours as #rrggbb, keyed accent, needs_you and so
// on: what initialize tells a plugin.
func Names(t Theme) map[string]string {
	out := map[string]string{}
	for _, n := range named(t) {
		out[n.name] = hex(n.colour)
	}
	return out
}

// Env is the same colours as INOUT_COLOUR_<NAME>=#rrggbb, for a panel's
// program.
func Env(t Theme) []string {
	var out []string
	for _, n := range named(t) {
		out = append(out, "INOUT_COLOUR_"+strings.ToUpper(n.name)+"="+hex(n.colour))
	}
	return out
}
