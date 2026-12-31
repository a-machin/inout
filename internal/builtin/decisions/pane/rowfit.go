package pane

import "strings"

// A row of a list keeps its title for as long as it can. Short of room, the
// clarity note goes first, then what follows "waits" in its tags, then the
// tags. Only then is the title cut, at a word.

// tagGap is the least columns between a title and the tags after it.
const tagGap = 2

// fitRow is what a row in room columns shows of its title with note after it,
// and the index of the first of tags that leaves the title whole: they go from
// the most said to the least, each with the columns before it. It's len(tags)
// when none does.
func fitRow(title, note string, tags []string, room int) (label string, at int) {
	fits := func(label, tags string) bool { return DisplayWidth(label)+DisplayWidth(tags) <= room }
	if len(tags) > 0 && fits(title+note, tags[0]) {
		return title + note, 0
	}
	for i, t := range tags {
		if fits(title, t) {
			return title, i
		}
	}
	return cutWords(title, room), len(tags)
}

// cutWords is text in width columns, cut with … after a whole word, or inside
// one when going back to a space would lose most of the row: a long path, or
// Chinese and Japanese, which don't put spaces between words.
func cutWords(text string, width int) string {
	if DisplayWidth(text) <= width {
		return text
	}
	kept, rest := SplitAtColumns(text, max(0, width-1))
	if DisplayWidth(kept) >= width {
		return "…" // not even one character fits beside it
	}
	if !strings.HasPrefix(rest, " ") {
		if i := strings.LastIndex(kept, " "); i > 0 && 2*DisplayWidth(kept[:i]) >= DisplayWidth(kept) {
			kept = kept[:i]
		}
	}
	return strings.TrimRight(kept, " ·,;:-") + "…"
}

// shortID is listID with only the end of the repository's name, for a row
// short of room. The end is what tells two of one family apart.
func (d Decision) shortID() string {
	const repoLeast = 8
	name := []rune(d.repo)
	if len(name) == 0 {
		return d.ID
	}
	if DisplayWidth(d.repo) > repoLeast {
		for DisplayWidth(string(name)) > repoLeast-1 {
			name = name[1:]
		}
		return "…" + string(name) + " " + d.ID
	}
	return d.listID()
}
