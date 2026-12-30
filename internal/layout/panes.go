package layout

import "slices"

// The smallest a pane of a split gets, its border included.
const (
	PaneMinW = 42
	PaneMinH = 8
)

// Side is a side of a pane.
type Side int

const (
	SideLeft Side = iota
	SideDown
	SideUp
	SideRight
)

// Panes is how the tabs of a split share the session panel. A pane has Tab.
// A group has two or more Kids, side by side or, with Stacked, one above the
// other, and none of them is a group going the same way. It's a plain value:
// every change returns a new one.
type Panes struct {
	Tab     string  `json:"tab,omitempty"`
	Stacked bool    `json:"stacked,omitempty"`
	Kids    []Panes `json:"kids,omitempty"`
	// Share is how much of its group it has, against the others' shares.
	Share int `json:"share,omitempty"`
}

// Pane is a tab of a split and where it goes, its border included.
type Pane struct {
	Tab string
	Rect
}

// OnePane is tab on its own.
func OnePane(tab string) Panes { return Panes{Tab: tab} }

// Tabs is the tabs in p, left to right and top to bottom.
func (p Panes) Tabs() []string {
	if p.Tab != "" {
		return []string{p.Tab}
	}
	var out []string
	for _, k := range p.Kids {
		out = append(out, k.Tabs()...)
	}
	return out
}

// Has reports whether tab is in p.
func (p Panes) Has(tab string) bool { return tab != "" && slices.Contains(p.Tabs(), tab) }

// Beside is p with tab on a side of the pane at, taking half of its share. It's
// p as it was when at isn't in it.
func (p Panes) Beside(at, tab string, side Side) Panes {
	if !p.Has(at) {
		return p
	}
	stacked := side == SideDown || side == SideUp
	if p.Tab == at {
		kids := []Panes{{Tab: at, Share: 1}, {Tab: tab, Share: 1}}
		if side == SideLeft || side == SideUp {
			slices.Reverse(kids)
		}
		return Panes{Stacked: stacked, Kids: kids, Share: p.Share}
	}
	i := slices.IndexFunc(p.Kids, func(k Panes) bool { return k.Has(at) })
	kids := slices.Clone(p.Kids)
	if kids[i].Tab != at || p.Stacked != stacked {
		kids[i] = kids[i].Beside(at, tab, side)
		return group(p, kids)
	}
	for j := range kids {
		kids[j].Share = 2 * share(kids[j])
	}
	kids[i].Share /= 2
	to := i
	if side == SideRight || side == SideDown {
		to++
	}
	return group(p, slices.Insert(kids, to, Panes{Tab: tab, Share: kids[i].Share}))
}

// Without is p with tab taken out and the others filling its space, the zero
// Panes with none left.
func (p Panes) Without(tab string) Panes {
	if tab == "" || !p.Has(tab) {
		return p
	}
	if p.Tab == tab {
		return Panes{}
	}
	var kids []Panes
	for _, k := range p.Kids {
		if k = k.Without(tab); k.Tab != "" || len(k.Kids) > 0 {
			kids = append(kids, k)
		}
	}
	return group(p, kids)
}

// group is p with kids in place of its own, put in the one form a group has:
// one kid alone stands for the group, and a kid that has come to go the same
// way gives its own kids.
func group(p Panes, kids []Panes) Panes {
	if len(kids) == 1 {
		only := kids[0]
		only.Share = p.Share
		return only
	}
	// What a joined group had is shared among its kids, so every share is first
	// multiplied by that group's total, to stay whole.
	joins := func(k Panes) bool { return len(k.Kids) > 0 && k.Stacked == p.Stacked }
	total := func(k Panes) int {
		n := 0
		for _, g := range k.Kids {
			n += share(g)
		}
		return n
	}
	times := 1
	for _, k := range kids {
		if joins(k) {
			times *= total(k)
		}
	}
	var out []Panes
	for _, k := range kids {
		if !joins(k) {
			k.Share = share(k) * times
			out = append(out, k)
			continue
		}
		for _, g := range k.Kids {
			g.Share = share(g) * share(k) * times / total(k)
			out = append(out, g)
		}
	}
	by := 0
	for _, k := range out {
		by = divisor(by, k.Share)
	}
	for i := range out {
		out[i].Share /= by
	}
	p.Tab, p.Kids = "", out
	return p
}

// share is k's share, 1 for none given.
func share(k Panes) int { return max(k.Share, 1) }

func divisor(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// Least is the smallest p fits in.
func (p Panes) Least() (w, h int) {
	if len(p.Kids) == 0 {
		return PaneMinW, PaneMinH
	}
	for _, k := range p.Kids {
		kw, kh := k.Least()
		if p.Stacked {
			w, h = max(w, kw), h+kh
		} else {
			w, h = w+kw, max(h, kh)
		}
	}
	return w, h
}

// Rects is where each pane goes in area, in Tabs' order, by their shares but
// none under the minimum. fits is false when there's no room for that.
func (p Panes) Rects(area Rect) (panes []Pane, fits bool) {
	if w, h := p.Least(); area.W < w || area.H < h {
		return nil, false
	}
	if len(p.Kids) == 0 {
		return []Pane{{p.Tab, area}}, true
	}
	for i, r := range p.rooms(area) {
		got, _ := p.Kids[i].Rects(r)
		panes = append(panes, got...)
	}
	return panes, true
}

// rooms is each kid's share of area, which p fits in.
func (p Panes) rooms(area Rect) []Rect {
	shares, mins := make([]int, len(p.Kids)), make([]int, len(p.Kids))
	for i, k := range p.Kids {
		shares[i], mins[i] = share(k), p.along(k.Least())
	}
	out := make([]Rect, len(p.Kids))
	for i, n := range shareOut(p.along(area.W, area.H), shares, mins) {
		out[i] = area
		if p.Stacked {
			out[i].H = n
			area.Y += n
		} else {
			out[i].W = n
			area.X += n
		}
	}
	return out
}

// along is whichever of w and h p's kids share.
func (p Panes) along(w, h int) int {
	if p.Stacked {
		return h
	}
	return w
}

// Resized is p, shown in area, with an edge of the pane at moved cells towards
// side: the one after it that way, or the one before it when it's last. It
// stops where a pane by the edge would go under its minimum. The sizes hold in
// area, and in proportion in any other. It's p, and false, with no such edge.
func (p Panes) Resized(area Rect, at string, side Side, cells int) (Panes, bool) {
	i := slices.IndexFunc(p.Kids, func(k Panes) bool { return k.Has(at) })
	if w, h := p.Least(); i < 0 || area.W < w || area.H < h {
		return p, false
	}
	rooms, kids := p.rooms(area), slices.Clone(p.Kids)
	if kid, found := kids[i].Resized(rooms[i], at, side, cells); found {
		kids[i], p.Kids = kid, kids
		return p, true
	}
	if p.Stacked != (side == SideDown || side == SideUp) {
		return p, false
	}
	if side == SideLeft || side == SideUp {
		cells = -cells
	}
	p, _ = p.moved(area, min(i, len(kids)-2), cells)
	return p, true
}

// moved is p, shown in area, with the edge between its kids i and i+1 moved
// cells right, or down with them Stacked, as far as their minimums allow, and
// how far that was.
func (p Panes) moved(area Rect, i, cells int) (Panes, int) {
	rooms, kids := p.rooms(area), slices.Clone(p.Kids)
	size := func(i int) int { return p.along(rooms[i].W, rooms[i].H) }
	spare := func(i int) int { return size(i) - p.along(kids[i].Least()) }
	if cells = max(min(cells, spare(i+1)), -spare(i)); cells == 0 {
		return p, 0
	}
	for j := range kids {
		kids[j].Share = size(j)
	}
	kids[i].Share += cells
	kids[i+1].Share -= cells
	p.Kids = kids
	return p, cells
}

// Edge is the border between two neighbours in a group of a split, each a pane
// or a group of its own. It's that same border at any size, for as long as no
// pane is added to the split, swapped or taken out.
type Edge struct {
	Stacked bool   // the two are one above the other, so it moves up and down
	in      string // the way to its group: which kid at each level, a byte each
	at      int    // it's after this kid
}

// EdgeAt is the edge under cell x, y of p shown in area: the last column of what
// is left of it and the first of what's right, or the last row of what's above.
// The row under that has the title of the pane below.
func (p Panes) EdgeAt(area Rect, x, y int) (Edge, bool) {
	if w, h := p.Least(); area.W < w || area.H < h {
		return Edge{}, false
	}
	return p.edgeAt(area, x, y, "")
}

func (p Panes) edgeAt(area Rect, x, y int, in string) (Edge, bool) {
	if len(p.Kids) == 0 {
		return Edge{}, false
	}
	rooms := p.rooms(area)
	for i := range len(rooms) - 1 {
		if r := p.edgeRect(rooms[i]); x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return Edge{Stacked: p.Stacked, in: in, at: i}, true
		}
	}
	for i, r := range rooms {
		if e, ok := p.Kids[i].edgeAt(r, x, y, in+string([]byte{byte(i)})); ok {
			return e, true
		}
	}
	return Edge{}, false
}

// edgeRect is where the edge after a kid that has room is drawn.
func (p Panes) edgeRect(room Rect) Rect {
	if p.Stacked {
		return Rect{X: room.X, Y: room.Y + room.H - 1, W: room.W, H: 1}
	}
	return Rect{X: room.X + room.W - 1, Y: room.Y, W: 2, H: room.H}
}

// EdgeRect is where edge e of p is drawn with p shown in area.
func (p Panes) EdgeRect(area Rect, e Edge) (r Rect) {
	p.atEdge(area, e, func(g Panes, area Rect) Panes {
		r = g.edgeRect(g.rooms(area)[e.at])
		return g
	})
	return r
}

// EdgeMoved is p, shown in area, with edge e moved cells right, or down for one
// that's Stacked, and how far it went: it stops where Resized does.
func (p Panes) EdgeMoved(area Rect, e Edge, cells int) (to Panes, went int) {
	to = p.atEdge(area, e, func(g Panes, area Rect) Panes {
		g, went = g.moved(area, e.at, cells)
		return g
	})
	return to, went
}

// EdgeEven is p, shown in area, with the two on either side of edge e the same
// size, or as near as their minimums allow. The rest keep theirs.
func (p Panes) EdgeEven(area Rect, e Edge) Panes {
	return p.atEdge(area, e, func(g Panes, area Rect) Panes {
		rooms := g.rooms(area)
		one, other := g.along(rooms[e.at].W, rooms[e.at].H), g.along(rooms[e.at+1].W, rooms[e.at+1].H)
		g, _ = g.moved(area, e.at, (one+other)/2-one)
		return g
	})
}

// atEdge is p with the group e is in, and the room that has, given to do and
// replaced by what it returns. e must be one of p's, which fits in area.
func (p Panes) atEdge(area Rect, e Edge, do func(g Panes, area Rect) Panes) Panes {
	if e.in == "" {
		return do(p, area)
	}
	i := int(e.in[0])
	room := p.rooms(area)[i]
	p.Kids = slices.Clone(p.Kids)
	e.in = e.in[1:]
	p.Kids[i] = p.Kids[i].atEdge(room, e, do)
	return p
}

// Grown is p, shown in area, with the pane at cells bigger, or smaller when
// that's under 0: taller when down, else wider. The room comes from the pane
// after it, then the one before, then from round the group it's in, as far as
// their minimums allow. Edge is whether there's any pane beside it that way.
// Back is whether the same the other way undoes it: not when it took less than
// cells, or took it from further off than the first place.
func (p Panes) Grown(area Rect, at string, down bool, cells int) (to Panes, edge, back bool) {
	i := slices.IndexFunc(p.Kids, func(k Panes) bool { return k.Has(at) })
	if w, h := p.Least(); i < 0 || area.W < w || area.H < h {
		return p, false, false
	}
	rooms, kids := p.rooms(area), slices.Clone(p.Kids)
	width := func(q Panes, r Rect) int {
		panes, _ := q.Rects(r)
		for _, one := range panes {
			if one.Tab == at && down {
				return one.H
			} else if one.Tab == at {
				return one.W
			}
		}
		return 0
	}
	kid, inner, back := kids[i].Grown(rooms[i], at, down, cells)
	if inner && width(kid, rooms[i]) != width(kids[i], rooms[i]) {
		kids[i], p.Kids = kid, kids
		return p, true, back
	}
	if p.Stacked != down {
		return p, inner, false
	}
	size := func(i int) int { return p.along(rooms[i].W, rooms[i].H) }
	spare := func(i int) int { return size(i) - p.along(kids[i].Least()) }
	first := true
	for _, by := range []int{i + 1, i - 1} {
		if by < 0 || by >= len(kids) {
			continue
		}
		move := min(cells, spare(by))
		if cells < 0 {
			move = -min(-cells, spare(i))
		}
		if move != 0 {
			for j := range kids {
				kids[j].Share = size(j)
			}
			kids[i].Share += move
			kids[by].Share -= move
			p.Kids = kids
			return p, true, first && !inner && move == cells
		}
		first = false
	}
	return p, inner || len(kids) > 1, false
}

// Swapped is p with the tabs a and b in each other's place, or p as it was
// unless it has both.
func (p Panes) Swapped(a, b string) Panes {
	if !p.Has(a) || !p.Has(b) {
		return p
	}
	return p.renamed(map[string]string{a: b, b: a})
}

// renamed is p with each tab that's in to as the one it gives.
func (p Panes) renamed(to map[string]string) Panes {
	if tab, ok := to[p.Tab]; ok {
		p.Tab = tab
	}
	p.Kids = slices.Clone(p.Kids)
	for i, k := range p.Kids {
		p.Kids[i] = k.renamed(to)
	}
	return p
}

// shareOut divides room by shares, giving each at least its mins, which room
// is enough for.
func shareOut(room int, shares, mins []int) []int {
	out := make([]int, len(shares)) // those that get their minimum, 0 for the rest
	for {
		total, short := 0, false
		for i, s := range shares {
			if out[i] == 0 {
				total += s
			}
		}
		left := room
		for i, s := range shares {
			if out[i] == 0 && room*s/total < mins[i] {
				out[i], short = mins[i], true
				left -= mins[i]
			}
		}
		if room = left; short {
			continue
		}
		upTo, given := 0, 0
		for i, s := range shares {
			if out[i] == 0 {
				upTo += s
				out[i] = room*upTo/total - given
				given += out[i]
			}
		}
		return out
	}
}

// Towards is the pane next to from on a side: the one sharing most of that
// edge, the first of those that share as much. A cell more doesn't count, as
// that's only how an odd size was halved. "" for none.
func Towards(panes []Pane, from string, side Side) string {
	i := slices.IndexFunc(panes, func(p Pane) bool { return p.Tab == from })
	if i < 0 {
		return ""
	}
	f, best, tab := panes[i], 0, ""
	for _, p := range panes {
		var next bool
		var along int
		switch side {
		case SideLeft:
			next = p.X+p.W == f.X
		case SideRight:
			next = f.X+f.W == p.X
		case SideUp:
			next = p.Y+p.H == f.Y
		case SideDown:
			next = f.Y+f.H == p.Y
		}
		if side == SideLeft || side == SideRight {
			along = min(f.Y+f.H, p.Y+p.H) - max(f.Y, p.Y)
		} else {
			along = min(f.X+f.W, p.X+p.W) - max(f.X, p.X)
		}
		if next && along > 0 && (tab == "" || along > best+1) {
			best, tab = along, p.Tab
		}
	}
	return tab
}
