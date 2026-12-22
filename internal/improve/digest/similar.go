package digest

import (
	"strings"
	"unicode"
)

const (
	// minContentWords is the fewest words that carry meaning a message needs
	// to be compared: "yes go ahead" has none.
	minContentWords = 2
	// maxContentWords is how many are compared, so a long brief is matched
	// on how it starts.
	maxContentWords = 60
	// sameShare is the share of their distinct words, taken together, that
	// two messages have in common when they ask for the same thing.
	sameShare = 0.6
)

// fillers are words that say nothing about what is asked for.
var fillers = wordSet(`a an the this that these those it its i you we they he she me my your our us them
	is are was were be been being am do does did done have has had can could would should will shall may might must
	and or but so if then than as at by for from in into of off on onto out to up with about over
	please thanks thank hi hey hello ok okay yes yeah no not now just also too again still really very quite
	there here what which who when where how all any some one more go ahead want need let lets make get
	looks look good great perfect fine nice sounds right sure do carry continue keep going next thing one two option
	i'd i'm i've i'll you're it's that's let's don't can't`)

// contentWords is the distinct words of text that carry meaning, in order,
// without their usual endings.
func contentWords(text string) []string {
	var out []string
	seen := map[string]bool{}
	text = strings.ReplaceAll(strings.ToLower(text), "’", "'")
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }) {
		w = strings.Trim(w, "'")
		if len(w) < 2 || fillers[w] {
			continue
		}
		for _, end := range []string{"'s", "ing", "ed", "es", "s"} {
			if len(w) > len(end)+3 && strings.HasSuffix(w, end) {
				w = strings.TrimSuffix(w, end)
				break
			}
		}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
		if len(out) == maxContentWords {
			break
		}
	}
	return out
}

// similar groups messages that ask for the same thing: each joins the group
// whose first message it shares most with, when that is enough. It gives
// the groups as positions in texts, and leaves out messages with too little
// in them.
func similar(texts []string) [][]int {
	var groups [][]int
	var sizes []int              // how many words each group's first message has
	having := map[string][]int{} // the groups whose first message has a word
	for i, text := range texts {
		words := contentWords(text)
		if len(words) < minContentWords {
			continue
		}
		shared := map[int]int{}
		for _, w := range words {
			for _, g := range having[w] {
				shared[g]++
			}
		}
		best, bestShare := -1, 0.0
		for g, n := range shared {
			share := float64(n) / float64(len(words)+sizes[g]-n)
			if share > bestShare || share == bestShare && g < best {
				best, bestShare = g, share
			}
		}
		if best >= 0 && bestShare >= sameShare {
			groups[best] = append(groups[best], i)
			continue
		}
		for _, w := range words {
			having[w] = append(having[w], len(groups))
		}
		groups = append(groups, []int{i})
		sizes = append(sizes, len(words))
	}
	return groups
}
