package check

import (
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
)

// How many earlier decisions the clarity prompt lists: the closest by what they
// are about, and the closest by title alone, which are often the same ones. A
// repository can have hundreds, and listing them all was four fifths of what a
// check cost. By about alone a repeat whose example is told quite differently is
// missed, and by title alone one that was given a new title.
const (
	closestByAbout = 20
	closestByTitle = 10
)

var plainWords = sync.OnceValue(func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields("a an the to of for and or in on is it we our should whether what how which that this with as at be by from not no when if can has have its are was one their they them then than so do does you your") {
		words[w] = true
	}
	return words
})

// wordsOf is the words of text that say what it is about, without their
// endings, so "restarting" is "restart" and "files" is "file".
func wordsOf(text string) map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if plainWords()[w] {
			continue
		}
		for _, end := range []string{"ing", "ed", "es", "s"} {
			if s, ok := strings.CutSuffix(w, end); ok && len(s) >= 4 {
				w = s
				break
			}
		}
		words[w] = true
	}
	return words
}

// closestTo is the ids of the texts closest to q, at most n of them. A word
// few of them have counts for more, and a long text doesn't win by its length.
// One that shares no word with q isn't close.
func closestTo(q string, texts map[string]string, n int) []string {
	words, having := map[string]map[string]bool{}, map[string]int{}
	for id, text := range texts {
		words[id] = wordsOf(text)
		for w := range words[id] {
			having[w]++
		}
	}
	weight := func(w string) float64 {
		return math.Log(1 + float64(len(texts))/float64(1+having[w]))
	}
	asked := wordsOf(q)
	score, ids := map[string]float64{}, []string{}
	for id, ws := range words {
		both, all := 0.0, 0.0
		for w := range ws {
			all += weight(w)
			if asked[w] {
				both += weight(w)
			}
		}
		if both > 0 {
			score[id] = both / math.Sqrt(all)
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		if score[ids[i]] != score[ids[j]] {
			return score[ids[i]] > score[ids[j]]
		}
		return ids[i] < ids[j]
	})
	return ids[:min(n, len(ids))]
}

// Closest is those of answered and open that d is most likely to repeat, in the
// order they came. all has the decisions they are.
func Closest(d *store.Decision, all []*store.Decision, answered, open []Answered) (closeAnswered, closeOpen []Answered) {
	if len(answered)+len(open) <= closestByAbout {
		return answered, open
	}
	about := func(d *store.Decision) string { return d.Title + " " + d.Scenario + " " + d.Group }
	listed := map[string]bool{}
	for _, a := range answered {
		listed[a.ID] = true
	}
	for _, a := range open {
		listed[a.ID] = true
	}
	abouts, titles := map[string]string{}, map[string]string{}
	for _, x := range all {
		if listed[x.ID] {
			abouts[x.ID], titles[x.ID] = about(x), x.Title
		}
	}
	near := map[string]bool{}
	for _, id := range closestTo(about(d), abouts, closestByAbout) {
		near[id] = true
	}
	for _, id := range closestTo(d.Title, titles, closestByTitle) {
		near[id] = true
	}
	pick := func(from []Answered) (out []Answered) {
		for _, a := range from {
			if near[a.ID] {
				out = append(out, a)
			}
		}
		return out
	}
	return pick(answered), pick(open)
}
