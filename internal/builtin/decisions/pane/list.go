package pane

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// This tab's list: what waits, what has been answered and what is parked.

// settledText is the answer the mod's old "settled in the discussion"
// answers carry.
const settledText = "settled in the discussion, see below"

// Group is one heading of the list: a group of decisions, "Other" (no
// group), "For you to do" (tasks) or "Parked".
type Group struct {
	Key       string
	Label     string
	Decisions []Decision
}

// Waiting is isWaiting, for serve.
func Waiting(d Decision) bool { return isWaiting(d) }

func isWaiting(d Decision) bool { return d.State == "open" || d.State == "live" }

// waitsForUser is a decision the user has to answer: waiting, in Needs you.
func waitsForUser(d Decision) bool { return isWaiting(d) && d.Section == "needs-you" }

// groupsFor is one group per group name in the order each first appeared,
// then Other, then For you to do, then Parked. A parked decision shows only
// in Parked; superseded and withdrawn ones not at all.
func groupsFor(all []Decision) []Group {
	sorted := append([]Decision(nil), all...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Number < sorted[j].Number })
	var groups []Group
	at := map[string]int{}
	var other, tasks, parked []Decision
	for _, d := range sorted {
		switch {
		case d.State == "superseded" || d.State == "withdrawn":
		case d.State == "parked":
			parked = append(parked, d)
		case d.IsTask:
			tasks = append(tasks, d)
		case strings.TrimSpace(d.Group) == "":
			other = append(other, d)
		default:
			i, ok := at[d.Group]
			if !ok {
				i = len(groups)
				at[d.Group] = i
				groups = append(groups, Group{Key: "g:" + d.Group, Label: d.Group})
			}
			groups[i].Decisions = append(groups[i].Decisions, d)
		}
	}
	if len(other) > 0 {
		groups = append(groups, Group{Key: "other", Label: "Other", Decisions: other})
	}
	if len(tasks) > 0 {
		groups = append(groups, Group{Key: "todo", Label: "For you to do", Decisions: tasks})
	}
	if len(parked) > 0 {
		groups = append(groups, Group{Key: "parked", Label: "Parked", Decisions: parked})
	}
	return groups
}

type counts struct{ Open, Ready, Parked int }

// countsOf counts what waits for the user, what is answered and not sent, and
// what is parked.
func countsOf(all []Decision) counts {
	var c counts
	for _, d := range all {
		switch {
		case waitsForUser(d):
			c.Open++
		case d.State == "ready":
			c.Ready++
		case d.State == "parked":
			c.Parked++
		}
	}
	return c
}

// sections are the parts of a group.
type sections struct {
	NeedsYou, ClaudesCall, AlreadyDecided, Answered, Parked []Decision
}

func sectionsFor(g Group) sections {
	var s sections
	for _, d := range g.Decisions {
		switch {
		case isWaiting(d) && d.Section == "needs-you":
			s.NeedsYou = append(s.NeedsYou, d)
		case isWaiting(d) && d.Section == "claudes-call":
			s.ClaudesCall = append(s.ClaudesCall, d)
		case isWaiting(d) && d.Section == "already-decided":
			s.AlreadyDecided = append(s.AlreadyDecided, d)
		case d.State == "ready" || d.State == "sent":
			s.Answered = append(s.Answered, d)
		case d.State == "parked":
			s.Parked = append(s.Parked, d)
		}
	}
	return s
}

// folded is the sections drawn as folded sub-headings inside a group.
var folded = []struct{ section, name string }{
	{"claudes-call", "Claude's call"},
	{"already-decided", "Already decided"},
}

func foldedRows(g Group, section string) []Decision {
	s := sectionsFor(g)
	if section == "claudes-call" {
		return s.ClaudesCall
	}
	return s.AlreadyDecided
}

// listView is where the user is in this tab's list.
type listView struct {
	Ring        string   // the stop the ring is on
	OpenGroups  []string // folded groups the user unfolded
	OpenSection string   // the open sub-section, claudes-call or already-decided
	SectionTab  string   // the group it is open in
	SectionPage int
}

// toggleSection opens a sub-section and folds the other, or folds it when
// it is the open one. The page goes back to the first.
func toggleSection(v listView, section string) listView {
	if v.OpenSection == section {
		v.OpenSection = ""
	} else {
		v.OpenSection = section
	}
	v.SectionPage = 0
	return v
}

func foldAll(v listView) listView {
	v.OpenSection, v.SectionPage = "", 0
	return v
}

// toggleGroup unfolds a folded group's heading, or folds it again.
func toggleGroup(v listView, key string) listView {
	open := []string{}
	found := false
	for _, k := range v.OpenGroups {
		if k == key {
			found = true
			continue
		}
		open = append(open, k)
	}
	if !found {
		open = append(open, key)
	}
	v.OpenGroups = open
	return v
}

// pageSize is the rows an open section may show: what the pane has left
// once the fixed rows are counted, never fewer than 4.
func pageSize(bodyRows, fixedRows int) int { return max(4, bodyRows-fixedRows) }

type page struct {
	Rows                []Decision
	Page                int
	HasEarlier, HasNext bool
	Remaining           int
}

func lastPage(total, size int) int {
	return max(0, int(math.Ceil(float64(total)/float64(size)))-1)
}

// pageOf is one page of rows; a page past either end is clamped.
func pageOf(rows []Decision, n, size int) page {
	last := lastPage(len(rows), size)
	at := min(max(0, n), last)
	end := min(len(rows), (at+1)*size)
	start := min(at*size, end)
	return page{
		Rows: rows[start:end], Page: at,
		HasEarlier: at > 0, HasNext: at < last,
		Remaining: max(0, len(rows)-(at+1)*size),
	}
}

// movePage is n (by 1, toward the end) and o (by -1). Both stay inside the
// pages there are.
func movePage(v listView, by, total, size int) listView {
	last := lastPage(total, size)
	shown := min(max(0, v.SectionPage), last)
	v.SectionPage = min(max(0, shown+by), last)
	return v
}

// firstKey is where the ring starts in a group: the first waiting decision,
// else a folded heading, else the first answered row.
func firstKey(g Group) string {
	s := sectionsFor(g)
	if len(s.NeedsYou) > 0 {
		return "row:" + s.NeedsYou[0].ID
	}
	if len(s.Parked) > 0 {
		return "row:" + s.Parked[0].ID
	}
	for _, f := range folded {
		if len(foldedRows(g, f.section)) > 0 {
			return "section:" + f.section
		}
	}
	if len(s.Answered) > 0 {
		return "row:" + s.Answered[0].ID
	}
	return ""
}

// answeredRoom is how many answered rows to draw, so the keys under them
// stay in view.
func answeredRoom(rows, needsYouLines int, hasOpenSection bool) int {
	if hasOpenSection {
		return 3
	}
	return max(3, rows-9-needsYouLines)
}

func openCount(g Group) int {
	n := 0
	for _, d := range g.Decisions {
		if waitsForUser(d) {
			n++
		}
	}
	return n
}

// newestOpen is the group holding the newest decision that waits for the user,
// or -1.
func newestOpen(groups []Group) int {
	best, number := -1, 0
	for i, g := range groups {
		for _, d := range g.Decisions {
			if waitsForUser(d) && (best == -1 || d.Number > number) {
				best, number = i, d.Number
			}
		}
	}
	return best
}

func optionOf(d Decision) *Option {
	if d.Answer == nil || d.Answer.Option == nil {
		return nil
	}
	for i := range d.Options {
		if d.Options[i].ID == *d.Answer.Option {
			return &d.Options[i]
		}
	}
	return nil
}

func chosenText(d Decision) string {
	if o := optionOf(d); o != nil {
		return fmt.Sprintf("✓ %d %s", o.ID, o.Label)
	}
	text := ""
	if d.Answer != nil {
		text = d.Answer.Text
		if d.Answer.Says != "" {
			return "✓ " + d.Answer.Says
		}
	}
	if d.Kind == "question" && text != "" && text != settledText {
		return "✓ " + text
	}
	if text != "" && text != settledText {
		return "✓ Something else"
	}
	return "✓ discussed"
}

// rowMeta is the right-hand part of a row: wide panes say more.
func rowMeta(d Decision, width int) string {
	if d.Holding && d.State == "ready" {
		if width >= 70 {
			return chosenText(d) + " · sending"
		}
		return chosenText(d) + "  sending"
	}
	meta := rowState(d, width)
	if !d.Drafted {
		return meta
	}
	if meta == "" {
		return "draft"
	}
	return "draft · " + meta
}

// rowState is rowMeta but for what the row itself is doing.
func rowState(d Decision, width int) string {
	wide := width >= 70
	switch d.State {
	case "ready":
		if d.ToldAt != "" {
			if wide {
				return chosenText(d) + " · sent"
			}
			return chosenText(d) + "  sent"
		}
		if wide {
			return chosenText(d) + " · not sent yet"
		}
		return chosenText(d) + "  not sent"
	case "sent":
		if wide {
			return chosenText(d) + " · sent"
		}
		return chosenText(d) + "  sent"
	case "parked":
		return ""
	}
	if !wide {
		return ""
	}
	what := fmt.Sprintf("%d options", len(d.Options))
	switch {
	case d.Kind == "question":
		what = "type an answer"
	case isEdit(d):
		what = "a draft to correct"
	case isOrder(d):
		what = fmt.Sprintf("%d items to put in order", len(d.Items))
	}
	parts := []string{what, d.State}
	if d.Blocks != "" {
		parts = append(parts, "blocking")
	}
	return strings.Join(parts, " · ")
}

// shownTitle is a decision's title as a row shows it: " · checking" after
// it while it is checked before it is taken as Claude's call.
func shownTitle(d Decision) string {
	if d.Checking {
		return d.Title + " · checking"
	}
	return d.Title
}

// rowText is one row, padded so the meta sits at the right edge. The meta is
// left out when the title wouldn't fit whole beside it.
func rowText(d Decision, width int) string {
	meta := rowMeta(d, width)
	left := d.ID + "  " + shownTitle(d)
	room := width - 2
	if meta != "" {
		room -= DisplayWidth(meta) + 2
	}
	if meta == "" || DisplayWidth(left) > room {
		return CutToWidth(left, width-2)
	}
	return PadToWidth(left, room) + "  " + meta
}

var months = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// parseTime reads a stored time: the store's ISO times, or a local time
// without a zone as the mod's tests write them.
func parseTime(at string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
		return t.Local(), true
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05", at, time.Local); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func dayMonth(t time.Time) string { return fmt.Sprintf("%d %s", t.Day(), months[t.Month()-1]) }

// ago is how long ago a time was: just now, minutes, hours, then the date
// and time.
func ago(at string, now time.Time) string {
	t, ok := parseTime(at)
	if !ok {
		return ""
	}
	minutes := int(math.Floor(now.Sub(t).Minutes()))
	switch {
	case minutes < 1:
		return "just now"
	case minutes < 60:
		return fmt.Sprintf("%dm ago", minutes)
	case minutes < 24*60:
		return fmt.Sprintf("%dh ago", minutes/60)
	}
	return dayMonth(t) + " " + t.Format("15:04")
}

// when is 10:42 for today and 4 Nov 10:42 for any other day.
func when(at string, now time.Time) string {
	t, ok := parseTime(at)
	if !ok {
		return ""
	}
	now = now.Local()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return dayMonth(t) + " " + t.Format("15:04")
}

// secondLine is the dim line under a parked or reopened row, or "". The
// Parked group adds the group, as it holds every group's parked decisions.
func secondLine(d Decision, isParkedGroup bool) string {
	if d.State == "parked" {
		reason := d.ParkedReason
		if reason == "" {
			reason = "parked"
		}
		on := ""
		if t, ok := parseTime(d.ParkedAt); ok {
			on = " · parked " + dayMonth(t)
		}
		if isParkedGroup {
			g := d.Group
			if g == "" {
				g = "Other"
			}
			return g + " · " + reason + on
		}
		return "parked: " + reason + on
	}
	if d.ReopenedBy != nil && isWaiting(d) {
		return "reopened because " + d.ReopenedBy.ID + " changed"
	}
	return ""
}

// answerWords is the answer in the user's words: "1 Red · only if in stock",
// "Something else: …" or "discussed".
func answerWords(d Decision) string {
	if o := optionOf(d); o != nil {
		if d.Answer.Condition != "" {
			return fmt.Sprintf("%d %s · only if %s", o.ID, o.Label, d.Answer.Condition)
		}
		return fmt.Sprintf("%d %s", o.ID, o.Label)
	}
	if d.Answer == nil || d.Answer.Text == "" {
		return ""
	}
	if d.Answer.Text == settledText {
		return "discussed"
	}
	if d.Kind == "question" || d.Answer.Says != "" {
		return d.Answer.inBrief()
	}
	return "Something else: " + d.Answer.Text
}

func joinSome(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// rowSecondLine is a row's second line on a tall pane: a parked or
// reopened row's own line; a sent row's "↗ sent 12:04 · <answer>"; else the
// problem, the kind, how long ago it was asked and, once answered, the
// answer.
func rowSecondLine(d Decision, now time.Time, isParkedGroup bool) string {
	if own := secondLine(d, isParkedGroup); own != "" {
		return own
	}
	answer := answerWords(d)
	if d.State == "sent" {
		sent := "↗ sent"
		if d.SentAt != "" {
			sent += " " + when(d.SentAt, now)
		}
		return joinSome(sent, answer)
	}
	k := d.Kind
	switch {
	case d.IsTask:
		k = "to do"
	case d.Kind == "question" && isWaiting(d):
		k = "question · type an answer"
	}
	asked := ""
	if a := ago(d.CreatedAt, now); a != "" {
		asked = "asked " + a
	}
	if d.State != "ready" {
		answer = ""
	}
	return joinSome(d.Problem, k, asked, answer)
}

// allClear is up to three of the latest sent decisions, newest first.
func allClear(all []Decision) []Decision {
	var sent []Decision
	for _, d := range all {
		if d.State == "sent" && d.SentAt != "" {
			sent = append(sent, d)
		}
	}
	sort.SliceStable(sent, func(i, j int) bool { return sent[i].SentAt > sent[j].SentAt })
	if len(sent) > 3 {
		sent = sent[:3]
	}
	return sent
}

// lastSentLine is "Last sent 12:04 · 2 answers": the newest send and how
// many answers went with it.
func lastSentLine(all []Decision, now time.Time) string {
	recent := allClear(all)
	if len(recent) == 0 {
		return ""
	}
	at := recent[0].SentAt
	n := 0
	for _, d := range all {
		if d.State == "sent" && d.SentAt == at {
			n++
		}
	}
	word := "answers"
	if n == 1 {
		word = "answer"
	}
	return fmt.Sprintf("Last sent %s · %d %s", when(at, now), n, word)
}

func titleLines(d Decision, room int) []string {
	lines, _ := capLines(d.ID+" "+shownTitle(d), room, 2)
	return lines
}

// receiptOf is the first line of what Claude did next with a sent decision.
func receiptOf(d Decision) string {
	if d.State != "sent" {
		return ""
	}
	for i := len(d.Thread) - 1; i >= 0; i-- {
		if d.Thread[i].Who == "receipt" {
			return d.Thread[i].Text
		}
	}
	return ""
}

// rowLines is the lines a row takes: one on a compact pane; tall, its title
// lines, the second line and a sent row's receipt.
func rowLines(d Decision, width int, compact bool) int {
	if compact {
		return 1
	}
	n := len(titleLines(d, width-5)) + 1
	if receiptOf(d) != "" {
		n++
	}
	return n
}

// compactBelow is the pane height under which each row takes one line.
const compactBelow = 14

func isCompact(rows int) bool { return rows < compactBelow }

// groupOrder is the list's group order: groups with waiting decisions
// (newest first), then the folded ones, then For you to do and Parked at the
// bottom.
func groupOrder(groups []Group) []Group {
	newest := func(g Group) int {
		n := 0
		for _, d := range g.Decisions {
			if waitsForUser(d) && d.Number > n {
				n = d.Number
			}
		}
		return n
	}
	rank := func(g Group) int {
		switch {
		case g.Key == "todo" || g.Key == "parked":
			return 3
		case openCount(g) > 0:
			return 1
		}
		return 2
	}
	out := append([]Group(nil), groups...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if rank(a) <= 1 && newest(a) != newest(b) {
			return newest(a) > newest(b)
		}
		return a.Key == "todo" && b.Key != "todo"
	})
	return out
}

func isGroupOpen(g Group, v listView) bool {
	if openCount(g) > 0 {
		return true
	}
	for _, k := range v.OpenGroups {
		if k == g.Key {
			return true
		}
	}
	return false
}

// groupHeading is "◆ <group> · N waiting", or folded "▸ <group> · N
// answered" or "· nothing waiting".
func groupHeading(g Group, v listView) (string, bool) {
	if n := openCount(g); n > 0 {
		return fmt.Sprintf("◆ %s · %d waiting", g.Label, n), true
	}
	answered := 0
	for _, d := range g.Decisions {
		if d.State == "ready" || d.State == "sent" {
			answered++
		}
	}
	mark := "▸"
	if isGroupOpen(g, v) {
		mark = "▾"
	}
	rest := "nothing waiting"
	switch {
	case g.Key == "parked":
		rest = fmt.Sprintf("%d parked", len(g.Decisions))
	case answered > 0:
		rest = fmt.Sprintf("%d answered", answered)
	}
	return fmt.Sprintf("%s %s · %s", mark, g.Label, rest), false
}

// listFirstKey is where the ring starts on the list: the first waiting row,
// else the first heading.
func listFirstKey(ordered []Group) string {
	for _, g := range ordered {
		if s := sectionsFor(g); len(s.NeedsYou) > 0 {
			return "row:" + s.NeedsYou[0].ID
		}
	}
	for _, g := range ordered {
		if k := firstKey(g); k != "" {
			if openCount(g) > 0 {
				return k
			}
			return "group:" + g.Key
		}
	}
	return ""
}

// ringMark is › on the stop the ring is on, while the pane has the keys.
func ringMark(key, ring string, focused bool) string {
	if focused && key != "" && key == ring {
		return "›"
	}
	return " "
}

// pager is what n and o page: the total rows and the page size.
type pager struct{ Total, Size int }

// listOut is a drawn list: its lines (Foot the rule and keys under them),
// the stops in drawing order, where the ring starts, and what n and o page.
type listOut struct {
	Lines []Line
	Foot  []Line
	Stops []string
	First string
	Pager *pager
	// Targets is what each stop of the every-session view is about.
	Targets map[string]target
	// Ready is the answers s would send.
	Ready []Decision
}

func (o listOut) all() []Line { return append(append([]Line(nil), o.Lines...), o.Foot...) }

func (o listOut) String() string {
	var b strings.Builder
	for _, l := range o.all() {
		b.WriteString(l.Text())
		b.WriteByte('\n')
	}
	return b.String()
}

func rule(width int) Line {
	return plain(strings.Repeat("─", max(1, width)), Style{Colour: "subtle"})
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// listLines draws this tab's list in width columns and rows rows. focused
// is whether the pane has the keys, unreadable how many files couldn't be
// read.
func listLines(all []Decision, v listView, width, rows int, focused bool, unreadable int, now time.Time) listOut {
	var out listOut
	groups := groupOrder(groupsFor(all))
	idle := newestOpen(groups) == -1
	compact := isCompact(rows)
	out.First = listFirstKey(groups)
	out.Ready = readyOf(all)
	add := func(l Line) {
		if l.Key != "" {
			out.Stops = append(out.Stops, l.Key)
		}
		out.Lines = append(out.Lines, l)
	}
	mark := func(key string) Seg { return Seg{Text: ringMark(key, v.Ring, focused) + " "} }

	row := func(d Decision, g Group) {
		key := "row:" + d.ID
		look := Style{Dim: d.State == "sent", Selected: focused && v.Ring == key}
		room := width - 3
		if compact {
			add(Line{Key: key, Segs: []Seg{bar(d), mark(key), {Text: rowText(d, room+2), Style: look}}})
			return
		}
		lines := titleLines(d, room)
		first := d.ID
		if len(lines) > 0 {
			first = lines[0]
		}
		bold := look
		bold.Bold = true
		add(Line{Key: key, Segs: []Seg{bar(d), mark(key), {Text: d.ID, Style: bold}, {Text: strings.TrimPrefix(first, d.ID), Style: look}}})
		for _, l := range lines[min(1, len(lines)):] {
			add(Line{Segs: []Seg{bar(d), {Text: "  " + l, Style: look}}})
		}
		second := rowSecondLine(d, now, g.Key == "parked")
		add(Line{Name: "under:" + d.ID, Segs: []Seg{bar(d), {Text: CutToWidth("  "+second, width-1), Style: Style{Dim: true}}}})
		if r := receiptOf(d); r != "" {
			add(Line{Segs: []Seg{bar(d), {Text: CutToWidth("  claude: "+r, width-1), Style: Style{Dim: true}}}})
		}
	}
	lines := func(d Decision) int { return rowLines(d, width, compact) }
	perRow := func(list []Decision) int {
		if compact {
			return 1
		}
		n := 2
		for _, d := range list {
			n = max(n, lines(d))
		}
		return n
	}

	var recent []Decision
	lastSent := ""
	if idle {
		recent = allClear(all)
		lastSent = lastSentLine(all, now)
	}
	recentIDs := map[string]bool{}
	for _, d := range recent {
		recentIDs[d.ID] = true
	}
	lookRows := 1
	if compact {
		lookRows = -2
	}
	clearRows := 0
	if idle {
		clearRows = 2
		if lastSent != "" {
			clearRows++
		}
		for _, d := range recent {
			clearRows += lines(d)
		}
	}
	fixed := 5 + lookRows + clearRows + len(groups)
	if v.OpenSection != "" {
		fixed += 5
	}
	var needsAll []Decision
	for _, g := range groups {
		needsAll = append(needsAll, sectionsFor(g).NeedsYou...)
	}
	pageRows := max(1, pageSize(rows, fixed)/perRow(needsAll))
	paged := -1
	for i, g := range groups {
		if isGroupOpen(g, v) && len(sectionsFor(g).NeedsYou) > pageRows {
			paged = i
			break
		}
	}
	var pg page
	if paged >= 0 {
		n := v.SectionPage
		if v.OpenSection != "" {
			n = 0
		}
		pg = pageOf(sectionsFor(groups[paged]).NeedsYou, n, pageRows)
		if pg.HasEarlier || pg.HasNext {
			out.Pager = &pager{Total: len(sectionsFor(groups[paged]).NeedsYou), Size: pageRows}
		}
	}
	answeredBudget := answeredRoom(rows, fixed-9, v.OpenSection != "")

	pagingLine := func(p page, next string) Line {
		l := Line{}
		if p.HasEarlier {
			l.Hotkeys = append(l.Hotkeys, "o")
			l.Segs = append(l.Segs, Seg{Text: "o earlier  "})
		}
		if p.HasNext {
			l.Hotkeys = append(l.Hotkeys, "n")
			l.Segs = append(l.Segs, Seg{Text: next})
		}
		return l
	}
	subSection := func(g Group, section, name string) {
		rowsIn := foldedRows(g, section)
		if len(rowsIn) == 0 {
			return
		}
		isOpen := v.OpenSection == section && v.SectionTab == g.Key
		size := max(1, pageSize(rows, fixed+4)/perRow(rowsIn))
		sub := pageOf(rowsIn, v.SectionPage, size)
		key := "section:" + g.Key + ":" + section
		arrow := "▸"
		if isOpen {
			arrow = "▾"
		}
		add(Line{Key: key, Segs: []Seg{mark(key), {Text: fmt.Sprintf("  %s %s · %d", arrow, name, len(rowsIn)), Style: Style{Dim: true}}}})
		if !isOpen {
			return
		}
		for _, d := range sub.Rows {
			row(d, g)
		}
		if sub.HasEarlier || sub.HasNext {
			add(pagingLine(sub, fmt.Sprintf("n next %d more", min(size, sub.Remaining))))
			// The open sub-section's pages take n and o over the group's.
			out.Pager = &pager{Total: len(rowsIn), Size: size}
		}
	}
	group := func(i int, g Group) {
		text, waiting := groupHeading(g, v)
		isOpen := isGroupOpen(g, v)
		s := sectionsFor(g)
		needs := s.NeedsYou
		if i == paged {
			needs = pg.Rows
		}
		var answered []Decision
		for _, d := range s.Answered {
			if !recentIDs[d.ID] {
				answered = append(answered, d)
			}
		}
		var shown []Decision
		for _, d := range answered {
			if len(shown) > 0 && answeredBudget-lines(d) < 0 {
				break
			}
			shown = append(shown, d)
			answeredBudget -= lines(d)
		}
		hidden := len(answered) - len(shown)
		if waiting {
			add(plain(text, Style{Bold: true}))
		} else {
			key := "group:" + g.Key
			add(Line{Key: key, Segs: []Seg{mark(key), {Text: text, Style: Style{Dim: true}}}})
		}
		if !isOpen {
			return
		}
		for _, d := range needs {
			row(d, g)
		}
		if i == paged && (pg.HasEarlier || pg.HasNext) {
			add(pagingLine(pg, fmt.Sprintf("n next %d more in %s", min(pageRows, pg.Remaining), CutToWidth(g.Label, 24))))
		}
		for _, f := range folded {
			subSection(g, f.section, f.name)
		}
		for _, d := range s.Parked {
			row(d, g)
		}
		for _, d := range shown {
			row(d, g)
		}
		if hidden > 0 {
			add(plain(fmt.Sprintf("     %d more answered", hidden), Style{Dim: true}))
		}
	}

	keyLine := func(withSend bool) Line {
		l := Line{}
		var parts []string
		if withSend && len(out.Ready) > 0 {
			l.Hotkeys = append(l.Hotkeys, "s")
			parts = append(parts, fmt.Sprintf("s send %d", len(out.Ready)))
		}
		if withSend {
			// Not a stop of its own: it parks the row the ring is on.
			parts = append(parts, "p park")
		}
		l.Hotkeys = append(l.Hotkeys, "h")
		parts = append(parts, "h hide", "tab every session")
		l.Segs = []Seg{{Text: CutToWidth(strings.Join(parts, " · "), width), Style: Style{Dim: true}}}
		return l
	}

	if len(groups) == 0 {
		add(plain("No decisions yet. Claude adds them here when it needs you.", Style{Dim: true}))
		out.Foot = []Line{keyLine(false)}
		return out
	}
	if !compact {
		add(rule(width))
	}
	if idle {
		if n := len(out.Ready); n > 0 {
			add(plain(CutToWidth(plural(n, "answer", "answers")+" not sent yet · s sends them", width), Style{Colour: "warning"}))
		} else {
			add(plain(CutToWidth("✓ Nothing needs you", width), Style{Colour: "success"}))
		}
	}
	if lastSent != "" {
		add(plain(CutToWidth(lastSent, width), Style{Dim: true}))
	}
	for _, d := range recent {
		g := groups[0]
		for _, gg := range groups {
			for _, x := range gg.Decisions {
				if x.ID == d.ID {
					g = gg
				}
			}
		}
		row(d, g)
	}
	if idle {
		add(plain("New decisions land here.", Style{Dim: true}))
	}
	for i, g := range groups {
		group(i, g)
	}
	if unreadable > 0 {
		add(plain(fmt.Sprintf("%s couldn't be read", plural(unreadable, "decision file", "decision files")), Style{Dim: true}))
	}
	if !compact {
		out.Foot = append(out.Foot, rule(width))
	}
	out.Foot = append(out.Foot, keyLine(true))
	return out
}
