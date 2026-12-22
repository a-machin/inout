// Package theme holds every colour and border the app draws with, as named
// tokens, so the look can change in one place.
package theme

import (
	"fmt"
	"image/color"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
)

// Theme is the app's colours and border. Every colour is truecolour.
type Theme struct {
	Background color.Color // the window's own background: the text on a badge
	Surface    color.Color // a plugin may ask for it; InOut draws nothing with it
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
	Edge    lipgloss.Border
}

// Default is InOut's look, from the agreed mockup. Edge is rounded; a
// square look would be lipgloss.NormalBorder().
func Default() Theme {
	return Theme{
		Background: lipgloss.Color("#101118"),
		Surface:    lipgloss.Color("#14151e"),
		Raised:     lipgloss.Color("#171826"),
		Border:     lipgloss.Color("#2a2d3c"),
		Muted:      lipgloss.Color("#8b90a8"),
		Text:       lipgloss.Color("#d7d9e6"),
		Accent:     lipgloss.Color("#a98bff"),
		Selected:   lipgloss.Color("#363a52"),
		Highlight:  lipgloss.Color("#2c2250"),
		CopyBadge:  lipgloss.Color("#e0af68"),
		Running:    lipgloss.Color("#e0af68"),
		NeedsYou:   lipgloss.Color("#c79bff"),
		Working:    lipgloss.Color("#e5b567"),
		Done:       lipgloss.Color("#9ece6a"),
		Look:       lipgloss.Color("#c79bff"),
		Red:        lipgloss.Color("#f7768e"),
		Focus:      lipgloss.Color("#6cb6ff"),
		Plan:       lipgloss.Color("#4fc1c9"),
		Bar:        lipgloss.Color("#1a1c28"),
		Button:     lipgloss.Color("#282b3b"),
		KeyCap:     lipgloss.Color("#35394f"),
		Came:       lipgloss.Color("#1a2b20"),
		Gone:       lipgloss.Color("#361d27"),
		Waits:      lipgloss.Color("#231d36"),
		Hover:      lipgloss.Color("#4a5070"),
		HoverRow:   lipgloss.Color("#232636"),
		Open:       lipgloss.Color("#1c2f45"),
		Symbols: [8]color.Color{
			lipgloss.Color("#a98bff"), lipgloss.Color("#e0af68"), lipgloss.Color("#ff9e64"), lipgloss.Color("#7aa2f7"),
			lipgloss.Color("#9ece6a"), lipgloss.Color("#f7768e"), lipgloss.Color("#7dcfff"), lipgloss.Color("#ff7eb6"),
		},
		Edge: lipgloss.RoundedBorder(),
	}
}

// Light is the look on a light background. The window paints that background
// itself, over whatever the terminal's own is.
func Light() Theme {
	return Theme{
		Background: lipgloss.Color("#fbfbfd"),
		Surface:    lipgloss.Color("#f3f4f8"),
		Raised:     lipgloss.Color("#eceef5"),
		Border:     lipgloss.Color("#c5c9d9"),
		Muted:      lipgloss.Color("#5c6178"),
		Text:       lipgloss.Color("#1f2233"),
		Accent:     lipgloss.Color("#6b3fd4"),
		Selected:   lipgloss.Color("#d5d9ea"),
		Highlight:  lipgloss.Color("#e6dcfb"),
		CopyBadge:  lipgloss.Color("#8a5a00"),
		Running:    lipgloss.Color("#8a5a00"),
		NeedsYou:   lipgloss.Color("#7a2fd0"),
		Working:    lipgloss.Color("#8f6200"),
		Done:       lipgloss.Color("#3f7a1c"),
		Look:       lipgloss.Color("#7a2fd0"),
		Red:        lipgloss.Color("#c0264a"),
		Focus:      lipgloss.Color("#1c6fd6"),
		Plan:       lipgloss.Color("#0f7c86"),
		Bar:        lipgloss.Color("#eceef5"),
		Button:     lipgloss.Color("#dcdfeb"),
		KeyCap:     lipgloss.Color("#cbd0e1"),
		Came:       lipgloss.Color("#dff3dc"),
		Gone:       lipgloss.Color("#fbe0e5"),
		Waits:      lipgloss.Color("#efe7fc"),
		Hover:      lipgloss.Color("#b9c0da"),
		HoverRow:   lipgloss.Color("#e6e9f3"),
		Open:       lipgloss.Color("#d6e6fa"),
		Symbols: [8]color.Color{
			lipgloss.Color("#6b3fd4"), lipgloss.Color("#8a5a00"), lipgloss.Color("#b54e0f"), lipgloss.Color("#2a5fc4"),
			lipgloss.Color("#3f7a1c"), lipgloss.Color("#c0264a"), lipgloss.Color("#0b6e99"), lipgloss.Color("#b8246f"),
		},
		Edge: lipgloss.RoundedBorder(),
	}
}

// For is the theme the theme setting names: "light", else the default.
func For(name string) Theme {
	if name == "light" {
		return Light()
	}
	return Default()
}

var current atomic.Value // the name Use was last given

// Use sets the theme Current is, for the process that starts programs.
func Use(name string) { current.Store(name) }

// Current is the theme Use last set, the default before it has.
func Current() Theme {
	name, _ := current.Load().(string)
	return For(name)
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
