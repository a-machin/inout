package draw

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/side"
	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// testStyles are four different colours, so a golden shows which style
// each part of a view was drawn in.
var testStyles = Styles{
	Text:    lipgloss.NewStyle().Foreground(lipgloss.Color("15")),
	Muted:   lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	Heading: lipgloss.NewStyle().Foreground(lipgloss.Color("6")),
	Code:    lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
}

func md(text string) side.View    { return side.View{Title: "t", Text: text, Format: side.Markdown} }
func plain(text string) side.View { return side.View{Title: "t", Text: text, Format: side.Text} }

// fixture has every construct the drawing handles.
const fixture = `# How sign-in works

A paragraph with **bold**, *italic*, ~~struck~~ and ` + "`inline code`" + ` words, a [link to the docs](https://example.com/docs/sign-in) and a bare <https://example.com> address. It is long enough that it has to wrap at forty columns.

## Steps

1. Open the console
2. Pick a partner
   - nested bullet one
   - nested bullet two with enough words to wrap onto a second line
3. Sign in

- [x] done task
- [ ] open task

> A quote that runs on for a while so that it wraps.
>
> > Quoted again.

---

` + "```" + `
+------------------------+
| a box wider than forty |
+------------------------+
` + "```" + `

| Name | Qty | Note |
|:-----|----:|:----:|
| apple | 3 | ripe |
| 日本 | 12 | 👩‍💻 |

<div>raw html</div>

![a chart](chart.png)
`

func golden(t *testing.T, name string, lines []string) {
	t.Helper()
	got := strings.ReplaceAll(strings.Join(lines, "\n"), "\x1b", "␛") + "\n"
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden (run with -update to see it):\n%s", name, got)
	}
}

func TestGolden(t *testing.T) {
	for _, w := range []int{40, 120} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			golden(t, fmt.Sprintf("markdown-%d", w), Lines(md(fixture), w, testStyles))
		})
	}
	golden(t, "text-40", Lines(plain("one\n\n  two  \n\n\n"), 40, testStyles))
}

func TestEmpty(t *testing.T) {
	for _, v := range []side.View{md(""), md("\n\n  \n"), plain(""), plain("\n \n")} {
		if got := Lines(v, 40, testStyles); len(got) != 0 {
			t.Errorf("%+v gave %q, want no lines", v, got)
		}
	}
}

func TestProseFits(t *testing.T) {
	text := fixture + "\n" + strings.Repeat("x", 300) + "\n\n- " + strings.Repeat("日本", 50) +
		"\n\n> > > > > > > > > > > deep " + strings.Repeat("word ", 40) + "\n\n" +
		"- - - - - - - - - - - deep " + strings.Repeat("word ", 40)
	for w := 1; w <= 130; w++ {
		for _, l := range Lines(md(text), w, testStyles) {
			s := ansi.Strip(l)
			isTable := strings.Contains(s, "│") || strings.Contains(s, "─┼─")
			isCode := strings.Contains(s, "+--") || strings.Contains(s, "| a box") || strings.Contains(s, "<div>")
			if isTable || isCode {
				continue
			}
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("w=%d: %q is %d wide", w, s, got)
			}
		}
	}
}

func TestDiagramKeepsItsLines(t *testing.T) {
	box := []string{
		"+" + strings.Repeat("-", 58) + "+",
		"| " + strings.Repeat("box ", 14) + "  |",
		"+" + strings.Repeat("-", 58) + "+",
	}
	for _, v := range []side.View{
		md("```\n" + strings.Join(box, "\n") + "\n```"),
		plain(strings.Join(box, "\n")),
	} {
		got := Lines(v, 40, testStyles)
		if len(got) != len(box) {
			t.Fatalf("%d lines, want %d: %q", len(got), len(box), got)
		}
		for i := range box {
			if ansi.Strip(got[i]) != box[i] {
				t.Errorf("line %d = %q, want %q", i, ansi.Strip(got[i]), box[i])
			}
		}
	}
}

func TestWideCharacters(t *testing.T) {
	got := Lines(md("| a | b |\n|---|---|\n| 日本 | x |\n| 👩‍💻 | longer cell |\n| plain | y |"), 40, testStyles)
	if len(got) != 5 {
		t.Fatalf("%d lines: %q", len(got), got)
	}
	for _, l := range got[1:] {
		if ansi.StringWidth(l) != ansi.StringWidth(got[0]) {
			t.Errorf("rows differ in width: %q (%d) and %q (%d)", ansi.Strip(got[0]), ansi.StringWidth(got[0]), ansi.Strip(l), ansi.StringWidth(l))
		}
	}
}

func TestRaggedTable(t *testing.T) {
	for _, text := range []string{
		"| a | b | c |\n|---|---|---|\n| 1 |\n| 1 | 2 | 3 | 4 | 5 |\n|",
		"| a |\n|---|\n| 1 | 2 | 3 |\n| 4 |",
		"|a|b|\n|-|-|\n",
	} {
		got := Lines(md(text), 30, testStyles)
		if len(got) == 0 {
			t.Errorf("%q drew nothing", text)
		}
		for _, l := range got[1:] {
			if ansi.StringWidth(l) != ansi.StringWidth(got[0]) {
				t.Errorf("%q: rows differ in width: %q", text, got)
				break
			}
		}
	}
}

func TestStandAlone(t *testing.T) {
	for _, l := range Lines(md(fixture), 30, testStyles) {
		if strings.Contains(l, "\x1b") && !strings.HasSuffix(l, "\x1b[m") {
			t.Errorf("%q leaves a style open", l)
		}
	}
}

func TestNoTrailingBlank(t *testing.T) {
	for _, text := range []string{"a\n\n\n", "- a\n\n", "> a\n>\n", "```\ncode\n\n\n```", "# h\n\n---\n\n"} {
		got := Lines(md(text), 40, testStyles)
		if last := ansi.Strip(got[len(got)-1]); strings.TrimSpace(strings.Trim(last, "│")) == "" {
			t.Errorf("%q ends with a blank line: %q", text, got)
		}
	}
}

func TestLinks(t *testing.T) {
	cases := map[string]string{
		"[the docs](https://example.com/x)":          "the docs (https://example.com/x)",
		"[https://example.com](https://example.com)": "https://example.com",
		"<https://example.com>":                      "https://example.com",
		"[no address]()":                             "no address",
		"![alt text](pic.png)":                       "![alt text](pic.png)",
	}
	for in, want := range cases {
		got := Lines(md(in), 80, testStyles)
		if len(got) != 1 || ansi.Strip(got[0]) != want {
			t.Errorf("%q drew %q, want %q", in, got, want)
		}
	}
}

func TestDecodedControlCharacters(t *testing.T) {
	v, err := side.New("t", "&#27;]52;c;x&#7; and [a](&#27;]52;c;x&#7;) and `&#27;` and\n\n&#x1b;[31m red &#0; &#8238;", side.Markdown, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{10, 80} {
		for _, l := range Lines(v, w, testStyles) {
			for _, r := range ansi.Strip(l) {
				if claude.Unsafe(r) {
					t.Errorf("w=%d: %q has %U", w, ansi.Strip(l), r)
				}
			}
		}
	}
	// Strip removes only what lipgloss wrote: any other escape would remain.
	if got := Lines(v, 80, testStyles); strings.Contains(ansi.Strip(strings.Join(got, "\n")), "\x1b") {
		t.Errorf("an escape got through: %q", got)
	}
}

func TestHuge(t *testing.T) {
	cases := map[string]side.View{
		"one 256 KB line":       md(strings.Repeat("word ", 52000)),
		"one 256 KB word":       md(strings.Repeat("x", 256<<10)),
		"one 256 KB text line":  plain(strings.Repeat("x", 256<<10)),
		"100,000 lines":         md(strings.Repeat("a\n", 100000)),
		"100,000 text lines":    plain(strings.Repeat("a\n", 100000)),
		"100,000 paragraphs":    md(strings.Repeat("a\n\n", 80000)),
		"100,000 list items":    md(strings.Repeat("-\n", 100000)),
		"5,000 nested quotes":   md(strings.Repeat(">", 5000) + " deep"),
		"5,000 spaced quotes":   md(strings.Repeat("> ", 5000) + "deep"),
		"5,000 nested lists":    md(strings.Repeat("- ", 5000) + "deep"),
		"big table":             md("|a|b|\n|-|-|\n" + strings.Repeat("|1|2|\n", 40000)),
		"one 256 KB table cell": md("|a|\n|-|\n|" + strings.Repeat("x ", 120000) + "|"),
		"256 KB of emphasis":    md(strings.Repeat("*a* ", 60000)),
		"256 KB of code":        md("```\n" + strings.Repeat("c\n", 120000) + "```"),
		"256 KB of links":       md(strings.Repeat("[a](b) ", 30000)),
	}
	for name, v := range cases {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			Lines(v, 45, testStyles)
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

func FuzzLines(f *testing.F) {
	f.Add(fixture, 40, true)
	f.Add("| a |\n|---|\n| 日本 | 👩‍💻 | x |", 7, true)
	f.Add("- - - > > ```\nx\n", 3, true)
	f.Add("\x1b]8;;http://x\x07link\x1b]8;;\x07 &#27;[1m", 1, true)
	f.Add("one\ntwo  \n\n", 200, false)
	f.Fuzz(func(t *testing.T, text string, w int, markdown bool) {
		format := side.Text
		if markdown {
			format = side.Markdown
		}
		v, err := side.New("t", text, format, time.Unix(1, 0))
		if err != nil {
			return
		}
		w = 1 + (w%200+200)%200
		lines := Lines(v, w, testStyles)
		for _, l := range lines {
			s := ansi.Strip(l)
			if strings.ContainsFunc(s, claude.Unsafe) {
				t.Fatalf("w=%d: unsafe character in %q", w, l)
			}
			if strings.Contains(l, "\x1b") && !strings.HasSuffix(l, "\x1b[m") {
				t.Fatalf("w=%d: %q leaves a style open", w, l)
			}
		}
		if n := len(lines); n > 0 && strings.TrimSpace(ansi.Strip(lines[n-1])) == "" {
			t.Fatalf("w=%d: blank last line in %q", w, lines)
		}
	})
}
