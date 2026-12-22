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

// least is the smallest p fits in.
func (p Panes) least() (w, h int) {
	if len(p.Kids) == 0 {
		return PaneMinW, PaneMinH
	}
	for _, k := range p.Kids {
		kw, kh := k.least()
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
	if w, h := p.least(); area.W < w || area.H < h {
		return nil, false
	}
	if len(p.Kids) == 0 {
		return []Pane{{p.Tab, area}}, true
	}
	shares, mins := make([]int, len(p.Kids)), make([]int, len(p.Kids))
	for i, k := range p.Kids {
		w, h := k.least()
		if shares[i], mins[i] = share(k), w; p.Stacked {
			mins[i] = h
		}
	}
	room := area.W
	if p.Stacked {
		room = area.H
	}
	for i, n := range shareOut(room, shares, mins) {
		r := area
		if p.Stacked {
			r.H = n
			area.Y += n
		} else {
			r.W = n
			area.X += n
		}
		got, _ := p.Kids[i].Rects(r)
		panes = append(panes, got...)
	}
	return panes, true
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
