package theme

import (
	"image/color"
	"testing"

	"charm.land/lipgloss/v2"
)

// Everything written on a row can be read, whatever the row's colour says.
func TestTextReadsOnEveryRow(t *testing.T) {
	for _, name := range []string{"dark", "light"} {
		th := For(name)
		rows := map[string]color.Color{"background": th.Background, "surface": th.Surface, "raised": th.Raised, "bar": th.Bar,
			"selected": th.Selected, "open": th.Open, "waits": th.Waits, "hover row": th.HoverRow, "button": th.Button}
		words := map[string]color.Color{"text": th.Text, "muted": th.Muted, "focus": th.Focus, "needs you": th.NeedsYou,
			"working": th.Working, "done": th.Done, "red": th.Red, "plan": th.Plan}
		check := func(word string, c color.Color, row string, on color.Color) {
			t.Helper()
			if got := Contrast(c, on); got < ReadableRatio {
				t.Errorf("%s: %s on %s is %.1f", name, word, row, got)
			}
		}
		for row, on := range rows {
			for word, c := range words {
				check(word, c, row, on)
			}
		}
		for _, c := range th.Symbols {
			check("a tab's symbol", c, "selected", th.Selected)
		}
		check("a key", th.Focus, "its cap", th.KeyCap)
		check("an added line", th.Done, "its row", th.Came)
		check("a removed line", th.Red, "its row", th.Gone)
	}
}

func TestReadable(t *testing.T) {
	for _, name := range []string{"dark", "light"} {
		th := For(name)
		seen := map[string]string{}
		for _, repo := range RepoColours {
			c := Readable(lipgloss.Color(repo), th.Selected)
			if got := Contrast(c, th.Selected); got < ReadableRatio {
				t.Errorf("%s: %s is %.1f", name, repo, got)
			}
			if was, ok := seen[hex(c)]; ok {
				t.Errorf("%s: %s and %s are both %s", name, was, repo, hex(c))
			}
			seen[hex(c)] = repo
		}
		if c := Readable(th.Text, th.Background); hex(c) != hex(th.Text) {
			t.Errorf("%s: text that reads became %s", name, hex(c))
		}
	}
}
