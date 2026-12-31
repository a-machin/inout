package pane

import (
	"fmt"
	"maps"
)

// Decisions that don't count as waiting (Overlay.Off) are under both lists in a
// greyed group for each reason, folded until the user opens it.

// offGroups is the order of the folded groups, with the words for each.
var offGroups = []struct{ off, name, tag, reason string }{
	{OffEnded, "Session ended", "session ended", "session ended"},
	{OffArchived, "Archived project", "archived", "project archived"},
}

// offTag is what a decision that doesn't count is marked with, "" for one that
// does.
func offTag(off string) string {
	for _, o := range offGroups {
		if o.off == off {
			return o.tag
		}
	}
	return ""
}

// offReason is why x says such a decision isn't needed.
func offReason(off string) string {
	for _, o := range offGroups {
		if o.off == off {
			return o.reason
		}
	}
	return ""
}

// counted is the groups whose decisions count.
func counted(gs []OverlayGroup) []OverlayGroup {
	out := make([]OverlayGroup, 0, len(gs))
	for _, g := range gs {
		if g.Off == "" {
			out = append(out, g)
		}
	}
	return out
}

func foldStop(off string) string { return "off:" + off }

// offRows adds the folded groups: a row for each, and when it is open its
// sessions' headings (nil for none) and decisions.
func (m OverlayModel) offRows(gs []OverlayGroup, width int, add func(Line, overlayStop), heading func(OverlayGroup) Line, row func(OverlayGroup, Decision) Line) {
	for _, o := range offGroups {
		n := 0
		for _, g := range gs {
			if g.Off == o.off {
				n += len(g.Decisions)
			}
		}
		if n == 0 {
			continue
		}
		mark := "▸"
		if m.offOpen[o.off] {
			mark = "▾"
		}
		key := foldStop(o.off)
		text := fmt.Sprintf("%s %s %s (%d)", ringMark(key, m.ring, !m.blurred), mark, o.name, n)
		l := Line{Key: key, Name: key, Segs: []Seg{{Text: CutToWidth(text, width), Style: m.greyed(key)}}}
		if l.selected() {
			l = band(l, width)
		}
		add(zone(l, key, width), overlayStop{Fold: o.off})
		if !m.offOpen[o.off] {
			continue
		}
		for _, g := range gs {
			if g.Off != o.off {
				continue
			}
			if heading != nil {
				l := heading(g)
				for i := range l.Segs {
					l.Segs[i].Style = Style{Dim: true}
				}
				add(l, overlayStop{})
			}
			for _, d := range g.Decisions {
				l := row(g, d)
				for i := range l.Segs {
					l.Segs[i].Style = m.greyed(l.Key)
				}
				add(l, overlayStop{Dec: d, Group: g})
			}
		}
	}
}

// greyed is a folded group's style for the row key, in colour and filled when it's the one
// the user is on.
func (m OverlayModel) greyed(key string) Style {
	if !m.blurred && key == m.ring {
		return Style{Colour: "suggestion", Bold: true, Selected: true}
	}
	return Style{Dim: true}
}

// toggleOff opens a folded group, or folds it again.
func (m OverlayModel) toggleOff(off string) OverlayModel {
	open := maps.Clone(m.offOpen)
	if open == nil {
		open = map[string]bool{}
	}
	open[off] = !open[off]
	m.offOpen = open
	return m
}

func (m OverlayModel) foldHint(off string) Hint {
	if m.offOpen[off] {
		return enterHint("hide")
	}
	return enterHint("show")
}
