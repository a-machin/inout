package app

// This file is which of a plugin's values are shown. Any text of a plugin's
// could be a password, so only what settings.PluginSettings says is safe is.

import (
	"encoding/json"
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

// hiddenNames is the plugins' settings in rows whose values are hidden, by
// name, as notes.token.
func hiddenNames(rows []settingRow) (names []string) {
	for _, r := range rows {
		if r.changed && hides(r, r.value) {
			names = append(names, r.plugin+"."+r.name)
		}
	}
	return names
}
