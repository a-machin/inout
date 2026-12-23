package settings

import (
	"encoding/json"
	"errors"
)

// ThemeChoice is the theme setting: one theme's name, or a pair, one for
// when the computer is light and one for when it's dark. A name is a theme
// file's, which is looked for when the theme is read (theme.Load).
type ThemeChoice struct {
	Name        string
	Light, Dark string // set when it's a pair
}

// NamedTheme is the choice of one theme.
func NamedTheme(id string) ThemeChoice { return ThemeChoice{Name: id} }

// Pair reports whether there's one for light and one for dark.
func (c ThemeChoice) Pair() bool { return c.Light != "" || c.Dark != "" }

// For is the name of the theme to use when the computer is light, or isn't.
func (c ThemeChoice) For(light bool) string {
	name := c.Name
	if c.Pair() {
		if name = c.Dark; light {
			name = c.Light
		}
	}
	if name == "" {
		return "dark"
	}
	return name
}

type themePair struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

func (c ThemeChoice) MarshalJSON() ([]byte, error) {
	if c.Pair() {
		return json.Marshal(themePair{c.Light, c.Dark})
	}
	return json.Marshal(c.Name)
}

// UnmarshalJSON reads "nord" or {"light": "light", "dark": "nord"}. A side
// that's left out is light or dark.
func (c *ThemeChoice) UnmarshalJSON(data []byte) error {
	var name string
	if json.Unmarshal(data, &name) == nil {
		if *c = NamedTheme(name); name == "" {
			c.Name = "dark"
		}
		return nil
	}
	pair := themePair{"light", "dark"}
	if json.Unmarshal(data, &pair) != nil {
		return errors.New(`theme has to be a theme's name, or {"light": "a name", "dark": "a name"}`)
	}
	if pair.Light == "" {
		pair.Light = "light"
	}
	if pair.Dark == "" {
		pair.Dark = "dark"
	}
	*c = ThemeChoice{Light: pair.Light, Dark: pair.Dark}
	return nil
}
