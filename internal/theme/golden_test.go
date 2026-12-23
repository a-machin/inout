package theme

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
)

// The dark and light InOut had when themes became files, value by value.
// Nobody who hasn't picked a theme sees a colour change.
func TestDarkAndLightAreAsTheyWere(t *testing.T) {
	dark, light := wasDark(), wasLight()
	dark.Hardest, light.Hardest = dark.Selected, light.Selected
	light.Paint = true
	for name, was := range map[string]Theme{"dark": dark, "light": light} {
		got, err := Load("", name)
		if err != nil || len(got.Warnings) > 0 {
			t.Fatalf("%s: %v %v", name, err, got.Warnings)
		}
		if got.Theme != was {
			t.Errorf("%s is\n%v\nand was\n%v", name, got.Theme, was)
		}
	}
	if Default() != dark || Light() != light || Current() != dark {
		t.Error("Default, Light or Current isn't the shipped file")
	}
}

func wasDark() Theme {
	return Theme{
		Background: lipgloss.Color("#101118"),
		Surface:    lipgloss.Color("#14151e"),
		Raised:     lipgloss.Color("#171826"),
		Border:     lipgloss.Color("#2a2d3c"),
		Muted:      lipgloss.Color("#969bb2"),
		Text:       lipgloss.Color("#d7d9e6"),
		Accent:     lipgloss.Color("#a98bff"),
		Selected:   lipgloss.Color("#2f3349"),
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
		Open:       lipgloss.Color("#1a2c41"),
		Symbols: [8]color.Color{
			lipgloss.Color("#a98bff"), lipgloss.Color("#e0af68"), lipgloss.Color("#ff9e64"), lipgloss.Color("#7aa2f7"),
			lipgloss.Color("#9ece6a"), lipgloss.Color("#f7768e"), lipgloss.Color("#7dcfff"), lipgloss.Color("#ff7eb6"),
		},
		Edge: lipgloss.RoundedBorder(),
	}
}

func wasLight() Theme {
	return Theme{
		Background: lipgloss.Color("#fbfbfd"),
		Surface:    lipgloss.Color("#f3f4f8"),
		Raised:     lipgloss.Color("#eceef5"),
		Border:     lipgloss.Color("#c5c9d9"),
		Muted:      lipgloss.Color("#545970"),
		Text:       lipgloss.Color("#1f2233"),
		Accent:     lipgloss.Color("#6b3fd4"),
		Selected:   lipgloss.Color("#dadeed"),
		Highlight:  lipgloss.Color("#e6dcfb"),
		CopyBadge:  lipgloss.Color("#755000"),
		Running:    lipgloss.Color("#755000"),
		NeedsYou:   lipgloss.Color("#7a2fd0"),
		Working:    lipgloss.Color("#755000"),
		Done:       lipgloss.Color("#326316"),
		Look:       lipgloss.Color("#7a2fd0"),
		Red:        lipgloss.Color("#ab1f40"),
		Focus:      lipgloss.Color("#1459b3"),
		Plan:       lipgloss.Color("#0b636b"),
		Bar:        lipgloss.Color("#eceef5"),
		Button:     lipgloss.Color("#dcdfeb"),
		KeyCap:     lipgloss.Color("#d0d5e4"),
		Came:       lipgloss.Color("#dff3dc"),
		Gone:       lipgloss.Color("#fbe0e5"),
		Waits:      lipgloss.Color("#efe7fc"),
		Hover:      lipgloss.Color("#b9c0da"),
		HoverRow:   lipgloss.Color("#e6e9f3"),
		Open:       lipgloss.Color("#d9e8fa"),
		Symbols: [8]color.Color{
			lipgloss.Color("#6b3fd4"), lipgloss.Color("#865600"), lipgloss.Color("#a74001"), lipgloss.Color("#265bc0"),
			lipgloss.Color("#336e10"), lipgloss.Color("#ba2044"), lipgloss.Color("#036691"), lipgloss.Color("#b4206b"),
		},
		Edge: lipgloss.RoundedBorder(),
	}
}
