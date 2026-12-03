// Package emoji gives each tab an emoji, never two the same while there are
// spare ones.
package emoji

import "math/rand"

// Set is the floatterm's list (M.SET in lua/floatterm/emoji.lua), in the same
// order: easy to tell apart, each one character two columns wide with no
// variation selector, all from Unicode 11 or earlier.
var Set = []string{
	"🦊", "🐙", "🌵", "🍋", "🐝", "🦉", "🍄", "🌻", "🐢", "🦀", "🍉", "🎈",
	"🧩", "🎲", "🚀", "🌙", "🔥", "🌊", "🍀", "🐳", "🦋", "🍒", "🥑", "🎯",
	"🧲", "🔔", "🌈", "🐌", "🦔", "🍩", "🎸", "🛶", "🏮", "🧸", "🦜", "🦄",
	"🦢", "🐧", "🐸", "🐼", "🐨", "🦁", "🐯", "🦒", "🦓", "🐘", "🦚", "🐞",
	"🦞", "🐠", "🍓", "🍍", "🥝", "🥕", "🌽", "🍕", "🧁", "🍪", "🥨", "🧀",
	"🍇", "🍑", "🎺", "🎻", "🥁", "🎨", "🎭", "🛸", "🚂", "🏰", "🗿", "💎",
	"🔮", "🧭", "🏆", "🌋", "🌷", "🌲", "🍁", "🌀", "🧿", "🐉",
}

var inSet = func() map[string]bool {
	m := make(map[string]bool, len(Set))
	for _, e := range Set {
		m[e] = true
	}
	return m
}()

// Pick returns a random emoji not in used, or any from Set once all are used.
func Pick(used map[string]bool, r *rand.Rand) string {
	free := make([]string, 0, len(Set))
	for _, e := range Set {
		if !used[e] {
			free = append(free, e)
		}
	}
	if len(free) == 0 {
		free = Set
	}
	return free[r.Intn(len(free))]
}

// Dedupe returns emojis in the same order with every empty one, one not in
// Set and one already used by a tab above replaced by a fresh Pick. A fresh
// pick never takes one a tab further down keeps.
func Dedupe(emojis []string, r *rand.Rand) []string {
	out := make([]string, len(emojis))
	kept := map[string]bool{}
	var replace []int
	for i, e := range emojis {
		if e == "" || !inSet[e] || kept[e] {
			replace = append(replace, i)
			continue
		}
		kept[e] = true
		out[i] = e
	}
	for _, i := range replace {
		out[i] = Pick(kept, r)
		kept[out[i]] = true
	}
	return out
}
