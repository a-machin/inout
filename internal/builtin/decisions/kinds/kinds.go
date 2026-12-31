// Package kinds is what the edit and order decisions need worked out the same
// way everywhere: what an answer to one is, and the few words that say so in a
// list. Claude gives an edit its draft and the person sends back the text; it
// gives an order its items and the person sends them back in their order.
package kinds

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/decisions/onuse"
)

const (
	Edit  = "edit"
	Order = "order"

	// DraftLines and DraftLength are the most an edit's draft takes.
	DraftLines, DraftLength = 40, 4000
	// ItemsLeast and ItemsMost are how many things an order has, and ItemLength
	// the most characters of each.
	ItemsLeast, ItemsMost, ItemLength = 2, 9, 80

	// AsWritten is what an edit sent back unchanged is said to be, and
	// AsSuggested an order.
	AsWritten   = "as written"
	AsSuggested = "in the order suggested"
)

// tab is what the box a draft is edited in has for each tab.
const tab = "    "

func untabbed(s string) string { return strings.ReplaceAll(s, "\t", tab) }

// Tidy is text as a draft or an answer is kept: no blank lines round it, no
// space after it, and every line ended the one way.
func Tidy(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(strings.TrimRight(text, " \t\n"), "\n")
	for len(lines) > 1 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}

// Edited is the person's text for draft. The box turns tabs into spaces, so
// what they left alone gets the draft's own back, and so does a line that is
// new where the draft only ever indents with tabs.
func Edited(draft, text string) string {
	text = Tidy(text)
	if !strings.Contains(draft, "\t") {
		return text
	}
	was, now := strings.Split(draft, "\n"), strings.Split(text, "\n")
	boxed := make([]string, len(was))
	tabs := strings.Contains(draft, "\n\t") || strings.HasPrefix(draft, "\t")
	for i, l := range was {
		boxed[i] = untabbed(l)
		tabs = tabs && !strings.HasPrefix(l, " ")
	}
	i, j := 0, 0
	for _, p := range append(matches(boxed, now), [2]int{len(was), len(now)}) {
		// Between two lines left alone, each changed line goes with the one
		// of the draft's most like it.
		for _, c := range pairs(boxed[i:p[0]], now[j:p[1]], alike) {
			now[j+c[1]] = mended(was[i+c[0]], now[j+c[1]])
		}
		for ; tabs && j < p[1]; j++ {
			now[j] = indented(now[j])
		}
		if p[1] < len(now) {
			now[p[1]] = was[p[0]]
		}
		i, j = p[0]+1, p[1]+1
	}
	return strings.Join(now, "\n")
}

// matches is the lines a and b have in common, in order, as pairs of indexes.
func matches(a, b []string) [][2]int {
	return pairs(a, b, func(x, y string) int {
		if x == y {
			return 1
		}
		return 0
	})
}

// alike is how much of the start and the end of a and b is the same.
func alike(a, b string) int {
	n := 0
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	a, b = a[n:], b[n:]
	m := 0
	for m < min(len(a), len(b)) && a[len(a)-1-m] == b[len(b)-1-m] {
		m++
	}
	return n + m
}

// pairs is a's lines beside b's, in order, so that score adds up to the most.
// Lines that score nothing are left out.
func pairs(a, b []string, score func(a, b string) int) [][2]int {
	scores, most := make([][]int, len(a)), make([][]int, len(a)+1)
	for i := range most {
		most[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		scores[i] = make([]int, len(b))
		for j := len(b) - 1; j >= 0; j-- {
			scores[i][j] = score(a[i], b[j])
			most[i][j] = max(most[i+1][j], most[i][j+1])
			if n := scores[i][j]; n > 0 {
				most[i][j] = max(most[i][j], n+most[i+1][j+1])
			}
		}
	}
	var out [][2]int
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch n := scores[i][j]; {
		case n > 0 && most[i][j] == n+most[i+1][j+1]:
			out = append(out, [2]int{i, j})
			i, j = i+1, j+1
		case most[i+1][j] >= most[i][j+1]:
			i++
		default:
			j++
		}
	}
	return out
}

// mended is now, a changed line, with was's own tabs where its start and its
// end are still was's.
func mended(was, now string) string {
	start, end := "", ""
	left := strings.Split(was, "")
	for len(left) > 0 && strings.HasPrefix(now, untabbed(left[0])) {
		start, now, left = start+left[0], now[len(untabbed(left[0])):], left[1:]
	}
	for n := len(left) - 1; n >= 0 && strings.HasSuffix(now, untabbed(left[n])); n-- {
		end, now = left[n]+end, now[:len(now)-len(untabbed(left[n]))]
	}
	return start + now + end
}

// indented is line with its indent in tabs.
func indented(line string) string {
	at := len(line) - len(strings.TrimLeft(line, " \t"))
	return strings.ReplaceAll(line[:at], tab, "\t") + line[at:]
}

// SaysEdit is a few words on what the person did with draft.
func SaysEdit(draft, text string) string {
	switch n := changed(strings.Split(draft, "\n"), strings.Split(text, "\n")); {
	case text == draft:
		return AsWritten
	case n == 1:
		return "edited, 1 line changed"
	default:
		return fmt.Sprintf("edited, %d lines changed", n)
	}
}

// changed is how many lines differ between a and b: a line replaced is one, as
// is a line added or taken out.
func changed(a, b []string) int { return max(len(a), len(b)) - len(matches(a, b)) }

// Suggested is Claude's order of n items: 1 to n.
func Suggested(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i + 1
	}
	return out
}

// IsOrder is whether order has each of n items once, by the number Claude gave
// it.
func IsOrder(order []int, n int) bool {
	sorted := slices.Clone(order)
	slices.Sort(sorted)
	return n > 0 && slices.Equal(sorted, Suggested(n))
}

// Moved is the fewest items that have to move to get from Claude's order to
// this one, by the number Claude gave each. Of two that swapped it is the one
// that went up.
func Moved(order []int) []int {
	stayed := 0
	for set := range 1 << len(order) {
		last, rises := 0, true
		for i, n := range order {
			if set&(1<<i) != 0 {
				rises = rises && n > last
				last = n
			}
		}
		if rises && (bits.OnesCount(uint(set)) > bits.OnesCount(uint(stayed)) ||
			bits.OnesCount(uint(set)) == bits.OnesCount(uint(stayed)) && sum(order, set) < sum(order, stayed)) {
			stayed = set
		}
	}
	var out []int
	for i, n := range order {
		if stayed&(1<<i) == 0 {
			out = append(out, n)
		}
	}
	return out
}

func sum(order []int, set int) (n int) {
	for i, x := range order {
		if set&(1<<i) != 0 {
			n += x
		}
	}
	return n
}

// OrderWords is order as "3,1,2", and OrderFrom that read back for n items,
// nil when it isn't one.
func OrderWords(order []int) string {
	out := make([]string, len(order))
	for i, n := range order {
		out[i] = strconv.Itoa(n)
	}
	return strings.Join(out, ",")
}

func OrderFrom(words string, n int) []int {
	var out []int
	for _, s := range strings.Split(words, ",") {
		at, _ := strconv.Atoi(s)
		out = append(out, at)
	}
	if !IsOrder(out, n) {
		return nil
	}
	return out
}

// bullet is what a line of a list may start with.
var bullet = onuse.Pattern(`^\s*(?:[-*•]|\d+[.):])\s+`)

// OrderSaid is the order a list of the items gives, one a line, nil when it
// isn't each of them once.
func OrderSaid(items []string, text string) []int {
	var out []int
	for _, l := range strings.Split(Tidy(text), "\n") {
		said := func(s string) int {
			return slices.IndexFunc(items, func(x string) bool { return strings.EqualFold(x, strings.TrimSpace(s)) }) + 1
		}
		n := said(l)
		if n == 0 {
			n = said(bullet().ReplaceAllString(l, ""))
		}
		out = append(out, n)
	}
	if !IsOrder(out, len(items)) {
		return nil
	}
	return out
}

// OrderText is items in order as Claude reads it back: numbered, with where
// each that moved was.
func OrderText(items []string, order []int) string {
	moved := Moved(order)
	lines := make([]string, len(order))
	for i, n := range order {
		lines[i] = fmt.Sprintf("%d. %s", i+1, items[n-1])
		if slices.Contains(moved, n) {
			lines[i] += fmt.Sprintf(" (moved, was %d)", n)
		}
	}
	return strings.Join(lines, "\n")
}

// SaysOrder is a few words on what the person did with Claude's order.
func SaysOrder(order []int) string {
	switch n := len(Moved(order)); n {
	case 0:
		return AsSuggested
	case 1:
		return "reordered, 1 item moved"
	default:
		return fmt.Sprintf("reordered, %d items moved", n)
	}
}
