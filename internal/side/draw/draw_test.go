package draw

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

// Lines is v's lines at one width.
func Lines(v side.View, w int, s Styles) []string { return mustParse(v, s).Lay(w).Lines }

func mustParse(v side.View, s Styles) *Doc {
	d, err := Parse(context.Background(), v, s)
	if err != nil {
		panic(err)
	}
	return d
}

// prose is the lines of v's prose alone, which are the ones that wrap.
func prose(d *Doc, w int) []string {
	var flows []item
	for _, it := range d.items {
		if it.flow != nil {
			flows = append(flows, it)
		}
	}
	return (&Doc{items: flows, codes: d.codes}).Lay(w).Lines
}

// sgr is the one kind of escape sequence a line may have: colours and the like.
var sgr = regexp.MustCompile("\x1b\\[[0-9;:]*m")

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
	doc := mustParse(md(text), testStyles)
	for w := 1; w <= 130; w++ {
		quotes := 0
		for _, l := range prose(doc, w) {
			if strings.Contains(l, "│") {
				quotes++
			}
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("w=%d: %q is %d wide", w, ansi.Strip(l), got)
			}
		}
		if quotes < 3 && w > 1 {
			t.Fatalf("w=%d: %d lines of quotes, want all of them looked at", w, quotes)
		}
		for _, l := range Plain(md(text), testStyles, "a note that wraps too").Lay(w).Lines {
			if got := ansi.StringWidth(l); got > w {
				t.Fatalf("w=%d: plain, %q is %d wide", w, ansi.Strip(l), got)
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
	for _, l := range got {
		at, _, _ := strings.Cut(strings.Replace(ansi.Strip(l), "┼", "│", 1), "│")
		if ansi.StringWidth(at) != 6 {
			t.Errorf("the second column of %q starts %d cells along, want 6", ansi.Strip(l), ansi.StringWidth(at))
		}
	}
}

// The last column has spaces before its text, never after it.
func TestLastColumn(t *testing.T) {
	for align, want := range map[string]string{
		"---":  "a │ b|──┼───────|1 │ 2|1 │ longer",
		":--":  "a │ b|──┼───────|1 │ 2|1 │ longer",
		"--:":  "a │      b|──┼───────|1 │      2|1 │ longer",
		":--:": "a │   b|──┼───────|1 │   2|1 │ longer",
	} {
		got := Lines(md("|a|b|\n|-|"+align+"|\n|1|2|\n|1|longer|"), 40, testStyles)
		for i := range got {
			got[i] = ansi.Strip(got[i])
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%s drew\n%s, want\n%s", align, s, want)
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
		for _, l := range got {
			if strings.Count(ansi.Strip(l), "│") != strings.Count(ansi.Strip(got[0]), "│") && !strings.Contains(l, "─") {
				t.Errorf("%q: rows differ in columns: %q", text, got)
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
	if got := sgr.ReplaceAllString(strings.Join(Lines(v, 80, testStyles), "\n"), ""); strings.Contains(got, "\x1b") {
		t.Errorf("an escape got through: %q", got)
	}
}

// Plain is the text as it was sent, its spaces too, wrapped.
func TestPlain(t *testing.T) {
	for _, c := range []struct {
		text string
		w    int
		want string
	}{
		{"# a *b*\n\n    code  here\n", 40, "# a *b*||    code  here"},
		{"one two three", 8, "one two|three"},
		{"one two three", 7, "one two|three"},
		{"  one two", 5, "  one|two"},
		{"abcdefgh ij", 4, "abcd|efgh|ij"},
		{"    abcdef", 6, "    ab|cdef"},
		{"日本語", 4, "日本|語"},
		{"日a", 1, "…|a"},
		{"a\n\n \n", 4, "a"},
	} {
		got := Plain(md(c.text), testStyles, "").Lay(c.w).Lines
		for i := range got {
			got[i] = ansi.Strip(got[i])
		}
		if s := strings.Join(got, "|"); s != c.want {
			t.Errorf("%q at %d is %q, want %q", c.text, c.w, s, c.want)
		}
	}
	got := Plain(md("the text"), testStyles, "A note").Lay(40).Lines
	if len(got) != 2 || got[0] != testStyles.Muted.Render("A note") || ansi.Strip(got[1]) != "the text" {
		t.Errorf("with a note it's %q", got)
	}
}

// A line found by where it's from in the text is the same part of the text,
// plain or formatted.
func TestPlaces(t *testing.T) {
	text := strings.Repeat("Filler that wraps at a narrow width, as it's long enough to.\n\n", 20) + fixture +
		strings.Repeat("\nMore filler, which goes after the part that is looked for.\n", 20)
	for _, w := range []int{20, 40, 120} {
		formatted, plain := mustParse(md(text), testStyles).Lay(w), Plain(md(text), testStyles, "note").Lay(w)
		find := func(l *Layout, s string) int {
			for i, x := range l.Lines {
				if strings.Contains(ansi.Strip(x), s) {
					return i
				}
			}
			t.Fatalf("w=%d: no %q", w, s)
			return 0
		}
		for _, s := range []string{"How sign", "Steps", "Open the", "nested", "A quote", "a box", "apple", "raw html"} {
			p, f := find(plain, s), find(formatted, s)
			if got := formatted.Line(plain.Place(p)); got < f-1 || got > f {
				t.Errorf("w=%d: %q is line %d plain, and %d formatted, want %d", w, s, p, got, f)
			}
			if got := plain.Line(formatted.Place(f)); got < p-1 || got > p+1 {
				t.Errorf("w=%d: %q is line %d formatted, and %d plain, want %d", w, s, f, got, p)
			}
		}
		for _, l := range []*Layout{formatted, plain} {
			if l.Line(0) != 0 || l.Line(len(text)*2) > len(l.Lines) || l.Place(1<<30) > len(text) {
				t.Errorf("w=%d: a place outside the text", w)
			}
		}
	}
	// There and back is the same row, at every one of them.
	for w := 10; w <= 120; w += 7 {
		a, b := mustParse(md(text), testStyles).Lay(w), Plain(md(text), testStyles, "").Lay(w)
		for _, l := range []*Layout{a, b} {
			for n := range l.Lines {
				if got := l.Line(l.Place(n)); got != n {
					t.Fatalf("w=%d: row %d is found again at %d", w, n, got)
				}
			}
		}
	}
	// In one long paragraph it's as far along.
	long := mustParse(md(strings.Repeat("word ", 4000)), testStyles).Lay(40)
	if got := long.Place(len(long.Lines) / 2); got < 9000 || got > 11000 {
		t.Errorf("half way down 20,000 bytes is %d", got)
	}
}

// Near gives what cuts a line the same cells to cut.
func TestNear(t *testing.T) {
	line := Lines(md("| "+strings.Repeat("ab **cd** 日本 `x` ", 40)+" | z |\n|-|-|"), 40, testStyles)[0]
	total := ansi.StringWidth(line)
	for _, w := range []int{1, 5, 40} {
		for across := 0; across < total; across++ {
			part, at := Near(line, across, w)
			want := ansi.Strip(ansi.Cut(line, across, across+w+1))
			if got := ansi.Strip(ansi.Cut(part, at, at+w+1)); got != want {
				t.Fatalf("from %d, %d wide, it's %q, want %q", across, w, got, want)
			}
			if len(part) > 60*(w+10) {
				t.Fatalf("from %d, %d wide, it's %d bytes", across, w, len(part))
			}
		}
	}
}

// A table whose rows would be far longer than its text is its source.
func TestTableTooBig(t *testing.T) {
	ragged := strings.Repeat("|a", 2000) + "|\n" + strings.Repeat("|-", 2000) + "|\n" + strings.Repeat("|\n", 2000)
	padded := "|a|b|\n|-|-|\n|" + strings.Repeat("x", 40000) + "|y|\n" + strings.Repeat("|1|2|\n", 5000)
	small := "|a|b|\n|-|-|\n|1|2|"
	for name, big := range map[string]string{"cells": ragged, "padding": padded} {
		got := Lines(md("before\n"+big+"\n"+small), 40, testStyles)
		src := strings.Split(strings.TrimSuffix(big, "\n"), "\n")
		if len(got) != 1+1+len(src)+1+3 {
			t.Fatalf("%s: %d lines for %d of source", name, len(got), len(src))
		}
		for i, l := range src {
			if ansi.Strip(got[2+i]) != l {
				t.Fatalf("%s: line %d isn't the source's", name, i)
			}
		}
		if last := ansi.Strip(got[len(got)-1]); last != "1 │ 2" {
			t.Errorf("%s: the small table after it ends %q", name, last)
		}
	}
	// In a quote its lines have the bar, and not the quote's own marks.
	got := Lines(md("> "+strings.ReplaceAll(strings.TrimSuffix(padded, "\n"), "\n", "\n> ")), 40, testStyles)
	if s := ansi.Strip(got[1]); s != "│ |-|-|" {
		t.Errorf("in a quote it's %q", s)
	}
}

// One address used by many links shows until it comes to too much.
func TestReferences(t *testing.T) {
	addr := "http://" + strings.Repeat("x", 2000)
	got := strings.Join(Lines(md("[a]: "+addr+"\n\n"+strings.Repeat("[a]\n\n", 60000)), 3000, testStyles), "\n")
	if n := strings.Count(got, addr); n == 0 || n > maxRefs/2000 {
		t.Errorf("the address shows %d times", n)
	}
	if n := len(strings.Split(got, "\n")); n != 60000*2-1 {
		t.Errorf("%d of the 60,000 links show", n)
	}
}

func TestHuge(t *testing.T) {
	const most = side.MaxText
	fill := func(s string) string { return strings.Repeat(s, most/len(s)) }
	table := func(cols, rows int, row string) string {
		return strings.Repeat("|a", cols) + "|\n" + strings.Repeat("|-", cols) + "|\n" + strings.Repeat(row, rows)
	}
	cases := map[string]struct {
		view side.View
		// slow is a text that takes goldmark many seconds at this size, so
		// only the plain text is timed. TestParseStops has the formatting.
		slow bool
	}{
		"one 256 KB line":                 {view: md(strings.Repeat("word ", 52000))},
		"one 256 KB word":                 {view: md(fill("x"))},
		"one 256 KB word of wide letters": {view: md(fill("日"))},
		"one 256 KB text line":            {view: plain(fill("x"))},
		"100,000 lines":                   {view: md(strings.Repeat("a\n", 100000))},
		"100,000 text lines":              {view: plain(strings.Repeat("a\n", 100000))},
		"80,000 paragraphs":               {view: md(strings.Repeat("a\n\n", 80000))},
		"100,000 list items":              {view: md(strings.Repeat("-\n", 100000))},
		"5,000 nested quotes":             {view: md(strings.Repeat(">", 5000) + " deep")},
		"5,000 spaced quotes":             {view: md(strings.Repeat("> ", 5000) + "deep")},
		"5,000 nested lists":              {view: md(strings.Repeat("- ", 5000) + "deep")},
		"256 KB of nested quotes":         {view: md(fill(">")), slow: true},
		"256 KB of nested lists":          {view: md(fill("- ")), slow: true},
		"big table":                       {view: md("|a|b|\n|-|-|\n" + strings.Repeat("|1|2|\n", 40000))},
		"one 256 KB table cell":           {view: md("|a|\n|-|\n|" + strings.Repeat("x ", 120000) + "|")},
		"a 40,000 wide cell, 5,000 rows":  {view: md("|a|b|\n|-|-|\n|" + strings.Repeat("x", 40000) + "|y|\n" + strings.Repeat("|1|2|\n", 5000))},
		"a 40,000 wide cell alone":        {view: md("|a|\n|-|\n|" + strings.Repeat("x", 40000) + "|\n" + strings.Repeat("|1|\n", 5000))},
		"a 60,000 wide cell, 15,000 rows": {view: md("|a|\n|-:|\n|" + strings.Repeat("x", 60000) + "|\n" + strings.Repeat("|1|\n", 15000))},
		"2,000 columns by 2,000 rows":     {view: md(table(2000, 2000, "|\n"))},
		"100 tables of 300 by 600":        {view: md(strings.Repeat(table(300, 600, "|\n")+"\n", 100))},
		"256 KB of emphasis":              {view: md(strings.Repeat("*a* ", 60000))},
		"256 KB of code":                  {view: md("```\n" + strings.Repeat("c\n", 120000) + "```")},
		"256 KB of links":                 {view: md(strings.Repeat("[a](b) ", 30000))},
		"60,000 links to one address":     {view: md("[a]: http://" + strings.Repeat("x", 2000) + "\n\n" + strings.Repeat("[a] ", 60000))},
		"links never closed":              {view: md(fill("[a](b")), slow: true},
		"images never closed":             {view: md(fill("![a](b")), slow: true},
		"empty links never closed":        {view: md(fill("[](")), slow: true},
		"comments never closed":           {view: md(fill("a <!--")), slow: true},
	}
	// Far more than any of them takes, as -race and a busy machine can each
	// make it ten times as long. A table drawn whole takes 2 to 13 seconds
	// without either.
	quick := func(t *testing.T, what string, f func()) {
		start := time.Now()
		f()
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s took %v", what, d)
		}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			docs := map[string]*Doc{}
			quick(t, "plain", func() { docs["plain"] = Plain(c.view, testStyles, "a note") })
			if !c.slow {
				quick(t, "formatting", func() { docs["formatted"] = mustParse(c.view, testStyles) })
			}
			for kind, d := range docs {
				for _, w := range []int{45, 90, 1} {
					var lay *Layout
					quick(t, fmt.Sprintf("%s at %d", kind, w), func() { lay = d.Lay(w) })
					size := 0
					for _, l := range lay.Lines {
						size += len(l)
					}
					if size > 32<<20 { // styles too, which are most of it when lines are short
						t.Errorf("%s at %d it's %d MB", kind, w, size>>20)
					}
				}
			}
		})
	}
}

// Markdown that takes goldmark seconds to hours stops soon after its time.
func TestParseStops(t *testing.T) {
	fill := func(s string, n int) string { return strings.Repeat(s, n/len(s)) }
	const most = side.MaxText
	for name, text := range map[string]string{
		"links never closed":          fill("[a](b", most),
		"images never closed":         fill("![a](b", most),
		"empty links never closed":    fill("[](", most),
		"comments never closed":       fill("a <!--", most),
		"nested quotes":               fill(">", most),
		"nested lists":                fill("- ", most-1) + "x",
		"nested lists, then newlines": fill("+ ", most/2) + fill("\n", most/2),
		"emphasis of two kinds":       fill("*a_b ", most),
		"addresses":                   fill("[a]: b\n", most/4), // goldmark has no place to stop in these, and all 256 KB takes under a second whole
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			start := time.Now()
			doc, err := Parse(ctx, md(text), testStyles)
			d := time.Since(start)
			if err == nil && d < time.Second {
				return // it was quick enough to finish
			}
			if doc != nil || !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("after %v it gave %v", d, err)
			}
			if d > 15*time.Second { // under a second, but for -race and a busy machine
				t.Errorf("it took %v to stop", d)
			}
		})
	}
}

// A panic that isn't the stopping one is an error with what it was and where.
func TestParsePanics(t *testing.T) {
	styles := testStyles
	styles.Code = styles.Code.Transform(func(string) string { panic("a bug") })
	doc, err := Parse(context.Background(), md("text"), styles)
	if doc != nil || err == nil || !strings.Contains(err.Error(), "it panicked: a bug\n") || !strings.Contains(err.Error(), "draw_test.go") {
		t.Errorf("gave %v, %v", doc, err)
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
		doc := mustParse(v, testStyles)
		lay := doc.Lay(w)
		lines, wide := lay.Lines, 0
		for _, l := range prose(doc, w) {
			if ansi.StringWidth(l) > w {
				t.Fatalf("w=%d: prose %q is %d wide", w, l, ansi.StringWidth(l))
			}
		}
		for _, l := range Plain(v, testStyles, "note").Lay(w).Lines {
			if ansi.StringWidth(l) > w || strings.Contains(sgr.ReplaceAllString(l, ""), "\x1b") {
				t.Fatalf("w=%d: plain %q is %d wide", w, l, ansi.StringWidth(l))
			}
		}
		for _, l := range lines {
			s := sgr.ReplaceAllString(l, "")
			wide = max(wide, ansi.StringWidth(l))
			if strings.Contains(s, "\x1b") {
				t.Fatalf("w=%d: an escape in %q", w, l)
			}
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
		if lay.Wide < wide {
			t.Fatalf("w=%d: it says it's %d wide, and it's %d", w, lay.Wide, wide)
		}
		for n := range lines {
			if at := lay.Place(n); at < 0 || at > len(v.Text) || lay.Line(at) > len(lines) {
				t.Fatalf("w=%d: line %d is from %d, outside the text", w, n, at)
			}
		}
	})
}
