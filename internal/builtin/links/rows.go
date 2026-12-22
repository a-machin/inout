package links

import (
	"slices"
	"strconv"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

// maxRows is the most rows a list holds.
const maxRows = 500

// entry is one link as the list shows it: what it is, when it was last
// seen in the tab, and when it was pinned (zero when it isn't).
type entry struct {
	Text   string
	Kind   linkscan.Kind
	Line   int
	Abs    string // a file's absolute path, when it could be worked out
	Seen   time.Time
	Pinned time.Time
}

// id is the link's id within a tab: its text, or a file's absolute path
// when it has one, so a/b.go and ./a/b.go are one link, and the line
// number after a # when it has one, so a file at two lines is two links.
func (e entry) id() string {
	text := e.Text
	if e.Abs != "" {
		text = e.Abs
	}
	if e.Line > 0 {
		return text + "#" + strconv.Itoa(e.Line)
	}
	return text
}

// order is es as the list shows them: pinned links first, the newest pin
// first, then the rest newest first, at most maxRows of them.
func order(es []entry) []entry {
	out := slices.Clone(es)
	slices.SortStableFunc(out, func(a, b entry) int {
		ap, bp := !a.Pinned.IsZero(), !b.Pinned.IsZero()
		switch {
		case ap && !bp:
			return -1
		case bp && !ap:
			return 1
		case ap && bp:
			return b.Pinned.Compare(a.Pinned)
		}
		return b.Seen.Compare(a.Seen)
	})
	if len(out) > maxRows {
		out = out[:maxRows]
	}
	return out
}

// row is one row of the list, as list/set takes it.
type row struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Detail    string `json:"detail"`
	When      int64  `json:"when"`
	Style     string `json:"style"`
	Tab       string `json:"tab"`
	Mark      string `json:"mark"`
	MarkStyle string `json:"markStyle"`
	Group     string `json:"group"`
}

// pinMark is the mark at a row's right edge: in the text colour on a
// pinned row, muted on the rest, and a click on it pins or unpins.
const pinMark = "📌"

// rowID is a row's id in the list, which every tab's rows share: the tab
// id, a space, then the link's id. Tab ids have no spaces.
func rowID(tab string, e entry) string { return tab + " " + e.id() }

// rowOf is e's row on tab.
func rowOf(tab string, e entry) row {
	r := row{
		ID:        rowID(tab, e),
		Text:      linkscan.Short(linkscan.Link{Text: e.Text, Kind: e.Kind, Line: e.Line}),
		Detail:    string(e.Kind),
		When:      e.Seen.Unix(),
		Tab:       tab,
		Mark:      pinMark,
		MarkStyle: "muted",
		Group:     "urls",
	}
	if e.Kind == linkscan.File {
		r.Group = "files"
	}
	if !e.Pinned.IsZero() {
		r.Style, r.MarkStyle = "accent", ""
	}
	return r
}
