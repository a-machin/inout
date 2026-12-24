package app

// This file is which of a plugin's values are shown. Any text of a plugin's
// could be a password, so only what settings.PluginSettings says is safe is.

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/settings"
)

// hiddenText is said for a plugin's value that could be a password.
const hiddenText = "set, not shown"

func declaredOf(ps protocol.PluginSetting) settings.PluginSetting {
	return settings.PluginSetting{Type: ps.Type, Choices: ps.Choices, Min: ps.Min, Max: ps.Max, Shown: ps.Shown, Runs: ps.Runs}
}

// declared is what the plugins here say their settings can be.
func (m *Model) declared() settings.PluginSettings {
	out := settings.PluginSettings{}
	for _, ps := range m.plugins.Settings {
		out["plugins."+ps.Plugin+"."+ps.Key] = declaredOf(ps)
	}
	return out
}

// hides reports whether v, a value of r, isn't to be shown. A plugin's default
// is in its manifest, so that is.
func hides(r settingRow, v any) bool {
	if !strings.HasPrefix(r.key, "plugins.") || v == nil || v == "" {
		return false
	}
	if n, ok := wholeNumber(v); ok && n == r.def {
		return false
	}
	if word, ok := v.(string); ok && word == r.def {
		return false
	}
	raw, err := json.Marshal(v)
	return err != nil || !settings.PluginSettings{r.key: r.declared}.Shows(r.key, raw)
}

// hidden reports whether what the file has for r isn't shown.
func (r settingRow) hidden() bool { return r.misfit || hides(r, r.value) }

// mustBe is what a plugin's row takes, in words.
func (r settingRow) mustBe() string {
	switch r.kind {
	case rowBool:
		return r.choices[0].label + " or " + r.choices[1].label
	case rowChoice:
		return "one of its choices"
	case rowNumber:
		return strconv.Itoa(r.min) + " to " + strconv.Itoa(r.max)
	}
	return "text"
}

// hiddenNames is the plugins' settings in rows whose values are hidden, by
// name, as notes.token.
func hiddenNames(rows []settingRow) (names []string) {
	for _, r := range rows {
		if r.changed && r.hidden() {
			names = append(names, r.plugin+"."+r.name)
		}
	}
	return names
}
