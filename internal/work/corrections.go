package work

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/unseen"
)

// A correction is an ordinary post that says which earlier post of its author's
// it puts right (Corrects), and which words of it were wrong (Wrong) unless it
// takes back all of it. It answers that post too, so an InOut from before
// corrections shows it as a reply. The first version is never changed.

// WrongMax is the most characters of a post that Wrong can quote.
const WrongMax = 200

// Fixes is the corrections among a forum's posts.
type Fixes struct {
	posts []Post
	at    map[string]int
	of    map[string][]int // by the id of the post they correct, oldest first
	all   []Post           // the corrections, oldest first
}

// FixesOf finds the corrections in posts, which are all of a forum's, oldest
// first. One can only correct an earlier post, so none goes round in a circle.
// In a file edited by hand two can have one id: the first is the post, and the
// others correct nothing.
func FixesOf(posts []Post) Fixes {
	f := Fixes{posts: posts}
	if !slices.ContainsFunc(posts, func(p Post) bool { return p.Corrects != "" }) {
		return f // most forums have none, and this is asked at every hook
	}
	f.at, f.of = make(map[string]int, len(posts)), map[string][]int{}
	for i := range posts {
		p := &posts[i]
		if _, twice := f.at[p.ID]; twice {
			continue
		}
		if _, ok := f.at[p.Corrects]; ok && p.Corrects != "" {
			f.of[p.Corrects] = append(f.of[p.Corrects], i)
			f.all = append(f.all, *p)
		}
		f.at[p.ID] = i
	}
	return f
}

// Any is whether there are corrections at all.
func (f Fixes) Any() bool { return len(f.of) > 0 }

// Post is the post with id, which must be one of them.
func (f Fixes) Post(id string) (Post, bool) {
	i, ok := f.at[id]
	if !ok {
		return Post{}, false
	}
	return f.posts[i], true
}

// All is every correction, oldest first. The slice is not to be changed.
func (f Fixes) All() []Post { return f.all }

// Corrects is whether p corrects a post that's here.
func (f Fixes) Corrects(p Post) bool {
	i, ok := f.at[p.Corrects]
	return ok && p.Corrects != "" && i < f.at[p.ID]
}

// TakenBack is whether a correction takes back all of post id.
func (f Fixes) TakenBack(id string) bool { return f.lastWhole(id) >= 0 }

// lastWhole is where in of[id] the newest correction that takes back all of it
// is, or -1.
func (f Fixes) lastWhole(id string) int {
	of := f.of[id]
	for n := len(of) - 1; n >= 0; n-- {
		if f.posts[of[n]].Wrong == "" {
			return n
		}
	}
	return -1
}

// Standing is the corrections of post id that hold now, oldest first: not one
// that was itself taken back, whose own correction stands in for it, nor one
// from before the whole post was.
func (f Fixes) Standing(id string) []Post {
	var out []Post
	for _, i := range f.of[id][max(f.lastWhole(id), 0):] {
		c := f.posts[i]
		if !f.TakenBack(c.ID) {
			out = append(out, c)
		}
		out = append(out, f.Standing(c.ID)...)
	}
	return out
}

// Stands is whether the correction c still holds, as Standing has it.
func (f Fixes) Stands(c Post) bool {
	first := c
	for f.Corrects(first) {
		first, _ = f.Post(first.Corrects)
	}
	return slices.ContainsFunc(f.Standing(first.ID), func(p Post) bool { return p.ID == c.ID })
}

// Replaces is the earlier corrections that c takes the place of besides the post
// it corrects, newest first: when it takes back a whole post, those of that post,
// and theirs.
func (f Fixes) Replaces(c Post) []Post {
	if c.Wrong != "" {
		return nil
	}
	var out []Post
	for _, p := range slices.Backward(f.all) {
		if f.at[p.ID] >= f.at[c.ID] {
			continue
		}
		for up := p; f.Corrects(up); up, _ = f.Post(up.Corrects) {
			if up.Corrects == c.Corrects {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// WrongIn is the words of post id that were corrected, when not all of it was.
func (f Fixes) WrongIn(id string) []string {
	if f.TakenBack(id) {
		return nil
	}
	var out []string
	for _, i := range f.of[id] {
		out = append(out, f.posts[i].Wrong)
	}
	return out
}

// Correcting is p as a correction of the post old: of the words wrong in it, or
// of all of it for "".
func (p Post) Correcting(old Post, wrong string) (Post, error) {
	wrong = OneLine(unseen.Out(ansi.Strip(wrong)))
	if !old.has(wrong) {
		if w := OneLine(unseen.Unnoted(wrong)); w != "" { // copied with what InOut said of it
			wrong = w
		}
	}
	if wrong != "" && !old.has(wrong) {
		return Post{}, fmt.Errorf("%s doesn't have the words %q: give them exactly as they are there, or leave wrong out to take back all of it", old.ID, cut(wrong))
	}
	if len([]rune(wrong)) > WrongMax {
		return Post{}, errors.New("wrong is too long: give only the words that were wrong, or leave it out to take back all of the post")
	}
	p.Corrects, p.Wrong, p.ReplyTo = old.ID, wrong, old.ID
	return p, nil
}

// has is whether the post has words in it, whatever its line ends and markdown.
func (p Post) has(words string) bool {
	p.Summary, p.Text = unseen.Out(ansi.Strip(p.Summary)), unseen.Out(ansi.Strip(p.Text)) // as it was read
	if strings.Contains(OneLine(p.Summary), words) || strings.Contains(OneLine(p.Text), words) {
		return true
	}
	var plain []string
	for _, l := range strings.Split(p.Text, "\n") {
		plain = append(plain, plainLine(l))
	}
	return strings.Contains(OneLine(strings.Join(plain, " ")), words)
}

// ShortOf is s on one line, cut at a word to at most n characters.
func ShortOf(s string, n int) string {
	r := []rune(OneLine(s))
	if len(r) <= n {
		return string(r)
	}
	s = string(r[:n-1])
	if i := strings.LastIndex(s, " "); i > n/2 {
		s = s[:i]
	}
	return s + "…"
}
