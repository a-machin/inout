// Package inout holds what the app carries from the repository's root: the
// pages of docs/ on using InOut, which the help page shows.
package inout

import (
	"embed"
	"strings"
)

//go:embed docs/install.md docs/keys.md docs/window.md docs/splits.md docs/sessions.md docs/projects.md docs/copying.md docs/using-plugins.md docs/settings.md docs/commands.md docs/troubleshooting.md
var pages embed.FS

// Guide is the pages of docs/ on using InOut as one text, in the order the
// help page shows them. Each page's title and the line under it are left out,
// so it goes from one "## " section to the next.
var Guide = guide("install", "keys", "window", "splits", "sessions", "projects", "copying",
	"using-plugins", "settings", "commands", "troubleshooting")

func guide(names ...string) string {
	var b strings.Builder
	for _, name := range names {
		page, err := pages.ReadFile("docs/" + name + ".md")
		if err != nil {
			panic(err) // it's built in, so only a wrong name gets here
		}
		if _, sections, ok := strings.Cut(string(page), "\n## "); ok {
			b.WriteString("\n## " + sections)
		}
	}
	return b.String()
}
