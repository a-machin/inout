package pane

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

var counter int

func mk(over ...func(*Decision)) Decision {
	counter++
	d := Decision{
		ID: fmt.Sprintf("d%d", counter), Number: counter, Group: "Config file plan", Section: "needs-you",
		Kind: "choice", Title: fmt.Sprintf("Decision %d", counter), State: "open",
		Options:   []Option{{ID: 1, Label: "Project root"}, {ID: 2, Label: "Vitest"}},
		CreatedAt: "t",
	}
	for _, f := range over {
		f(&d)
	}
	return d
}

func intp(n int) *int { return &n }

func answered(option int) func(*Decision) {
	return func(d *Decision) { d.Answer = &Answer{Option: intp(option), AnsweredAt: "t"} }
}

func state(s string) func(*Decision) { return func(d *Decision) { d.State = s } }
func group(g string) func(*Decision) { return func(d *Decision) { d.Group = g } }
func section(s string) func(*Decision) {
	return func(d *Decision) { d.Section = s }
}
func kind(k string) func(*Decision)  { return func(d *Decision) { d.Kind = k } }
func title(t string) func(*Decision) { return func(d *Decision) { d.Title = t } }

func keysOf(groups []Group) []string {
	var out []string
	for _, g := range groups {
		out = append(out, g.Key)
	}
	return out
}

func ids(ds []Decision) []string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return out
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func TestGroupsFollowFirstAppearanceThenOtherThenParked(t *testing.T) {
	counter = 0
	all := []Decision{
		mk(group("Sharing links")),
		mk(group("")),
		mk(group("Config file plan")),
		mk(group("Sharing links"), state("parked"), func(d *Decision) { d.ParkedReason = "later" }),
		mk(group("Config file plan"), state("withdrawn")),
		mk(group("Sharing links")),
	}
	groups := groupsFor(all)
	eq(t, "keys", keysOf(groups), []string{"g:Sharing links", "g:Config file plan", "other", "parked"})
	eq(t, "first", ids(groups[0].Decisions), []string{"d1", "d6"})
	eq(t, "parked", ids(groups[3].Decisions), []string{"d4"})
	eq(t, "second", len(groups[1].Decisions), 1)
}

func TestATaskHasItsOwnGroupBeforeParked(t *testing.T) {
	counter = 0
	all := []Decision{mk(), mk(kind("go-ahead"), func(d *Decision) { d.IsTask = true }), mk(state("parked"))}
	var labels []string
	for _, g := range groupsFor(all) {
		labels = append(labels, g.Label)
	}
	eq(t, "labels", labels, []string{"Config file plan", "For you to do", "Parked"})
	eq(t, "group", len(groupsFor(all)[0].Decisions), 1)
}

func review() []Decision {
	counter = 0
	var all []Decision
	for range 3 {
		all = append(all, mk())
	}
	for range 5 {
		all = append(all, mk(section("claudes-call")))
	}
	for range 2 {
		all = append(all, mk(section("already-decided")))
	}
	all = append(all, mk(section("claudes-call"), state("ready"), answered(1)), mk(state("sent"), answered(1)))
	return all
}

func TestSectionsHoldTheRightDecisionsAndAnAnsweredOneLeaves(t *testing.T) {
	g := sectionsFor(groupsFor(review())[0])
	eq(t, "sizes", []int{len(g.NeedsYou), len(g.ClaudesCall), len(g.AlreadyDecided), len(g.Answered)}, []int{3, 5, 2, 2})
	all := review()
	all[3].State, all[3].Answer = "ready", &Answer{Option: intp(1)}
	after := sectionsFor(groupsFor(all)[0])
	eq(t, "claude's call", len(after.ClaudesCall), 4)
	eq(t, "answered", len(after.Answered), 3)

	counter = 0
	s := sectionsFor(Group{Decisions: []Decision{mk(), mk(state("live")), mk(state("ready")), mk(state("sent"))}})
	eq(t, "needs you", len(s.NeedsYou), 2)
	eq(t, "answered states", []string{s.Answered[0].State, s.Answered[1].State}, []string{"ready", "sent"})
}

func TestCountsCountOnlyWhatNeedsThePerson(t *testing.T) {
	eq(t, "review", countsOf(review()), counts{Open: 3, Ready: 1})
	counter = 0
	eq(t, "open and live", countsOf([]Decision{mk(), mk(state("live"))}).Open, 2)
}

func TestNeedsYouIsNeverFolded(t *testing.T) {
	counter = 0
	g := groupsFor([]Decision{mk(section("claudes-call"))})[0]
	eq(t, "needs you", len(sectionsFor(g).NeedsYou), 0)
	eq(t, "folded", len(foldedRows(g, "claudes-call")), 1)
}

func TestOpeningOneSectionFoldsTheOther(t *testing.T) {
	opened := toggleSection(listView{SectionPage: 2}, "claudes-call")
	eq(t, "open", opened.OpenSection, "claudes-call")
	eq(t, "page", opened.SectionPage, 0)
	eq(t, "other", toggleSection(opened, "already-decided").OpenSection, "already-decided")
	eq(t, "again", toggleSection(opened, "claudes-call").OpenSection, "")
	eq(t, "fold all", foldAll(opened).OpenSection, "")
}

func TestPaging(t *testing.T) {
	eq(t, "size", pageSize(30, 12), 18)
	eq(t, "floor", pageSize(10, 12), 4)
	counter = 0
	var rows []Decision
	for range 10 {
		rows = append(rows, mk())
	}
	first := pageOf(rows, 0, 4)
	eq(t, "first", []any{len(first.Rows), first.HasEarlier, first.HasNext, first.Remaining}, []any{4, false, true, 6})
	last := pageOf(rows, 9, 4)
	eq(t, "last", []any{last.Page, len(last.Rows), last.HasNext, last.HasEarlier}, []any{2, 2, false, true})
	v := listView{}
	for range 3 {
		v = movePage(v, 1, 10, 4)
	}
	eq(t, "forward", v.SectionPage, 2)
	eq(t, "back", movePage(movePage(v, -1, 10, 4), -1, 10, 4).SectionPage, 0)
	eq(t, "before the start", movePage(listView{}, -1, 10, 4).SectionPage, 0)
	// A stale page after the section shrank is clamped before moving.
	eq(t, "stale back", movePage(listView{SectionPage: 5}, -1, 10, 4).SectionPage, 1)
	eq(t, "stale on", movePage(listView{SectionPage: 5}, 1, 10, 4).SectionPage, 2)
}

func TestTheRingStartsOnTheFirstWaitingThenAFoldedHeadingThenAnswered(t *testing.T) {
	counter = 0
	eq(t, "waiting", firstKey(groupsFor([]Decision{mk(), mk(section("claudes-call"))})[0]), "row:d1")
	counter = 0
	eq(t, "folded", firstKey(groupsFor([]Decision{mk(section("claudes-call"))})[0]), "section:claudes-call")
	counter = 0
	eq(t, "answered", firstKey(groupsFor([]Decision{mk(state("ready"), answered(1))})[0]), "row:d1")
}

func TestRowsFitTheWidthWithTheStateAtTheRightOnAWidePane(t *testing.T) {
	counter = 0
	long := mk(title("What happens when a shared recipe link expires after a week"))
	if r := rowText(long, 49); DisplayWidth(r) > 47 || !strings.HasSuffix(r, "…") {
		t.Errorf("long row %q", r)
	}
	ready := mk(state("ready"), answered(2), title("Which test runner"))
	if r := rowText(ready, 96); !strings.HasSuffix(r, "✓ 2 Vitest · not sent yet") || DisplayWidth(r) != 94 {
		t.Errorf("wide row %q (%d)", r, DisplayWidth(r))
	}
	if r := rowText(ready, 49); !strings.HasSuffix(r, "✓ 2 Vitest  not sent") {
		t.Errorf("narrow row %q", r)
	}
	told := mk(state("ready"), answered(2), title("Which test runner"), func(d *Decision) { d.ToldAt = "t" })
	if r := rowText(told, 96); strings.Contains(r, "not sent") || !strings.HasSuffix(r, "✓ 2 Vitest · sent") {
		t.Errorf("told wide row %q", r)
	}
	if r := rowText(told, 49); strings.Contains(r, "not sent") || !strings.HasSuffix(r, "✓ 2 Vitest  sent") {
		t.Errorf("told narrow row %q", r)
	}
	eq(t, "cut", CutToWidth("abcdef", 4), "abc…")
}

func TestAWideRowSaysTypeAnAnswerAndBlocking(t *testing.T) {
	counter = 0
	eq(t, "question", rowMeta(mk(kind("question"), func(d *Decision) { d.Options = nil }), 96), "type an answer · open")
	eq(t, "blocking", rowMeta(mk(func(d *Decision) { d.Blocks = "the plan" }), 96), "2 options · open · blocking")
	eq(t, "parked", rowMeta(mk(state("parked")), 49), "")
}

func TestARowDropsItsMetaBeforeCuttingTheTitle(t *testing.T) {
	counter = 0
	r := rowText(mk(title("What a recipe card shows when shared"), state("ready"), answered(1)), 49)
	if !strings.Contains(r, "What a recipe card shows when shared") || strings.Contains(r, "ready") {
		t.Errorf("row %q", r)
	}
	if r := rowText(mk(title("Units")), 80); !strings.Contains(r, "2 options · open") {
		t.Errorf("short row %q", r)
	}
}

func TestTheMetaSaysSomethingElseForATypedAnswer(t *testing.T) {
	counter = 0
	typed := mk(state("ready"), func(d *Decision) { d.Answer = &Answer{Text: "a QR code"} })
	if m := rowMeta(typed, 90); !strings.HasPrefix(m, "✓ Something else") {
		t.Errorf("typed %q", m)
	}
	settled := mk(state("ready"), func(d *Decision) { d.Answer = &Answer{Text: settledText} })
	if m := rowMeta(settled, 90); !strings.HasPrefix(m, "✓ discussed") {
		t.Errorf("settled %q", m)
	}
}

func TestParkedAndReopenedRowsCarryASecondLine(t *testing.T) {
	counter = 0
	parked := mk(state("parked"), group("Search review"), func(d *Decision) { d.ParkedReason = "waiting on the product owner" })
	eq(t, "parked tab", secondLine(parked, true), "Search review · waiting on the product owner")
	eq(t, "own group", secondLine(parked, false), "parked: waiting on the product owner")
	parked.ParkedAt = "2026-11-06T09:30:00"
	eq(t, "dated", secondLine(parked, true), "Search review · waiting on the product owner · parked 6 Nov")
	eq(t, "dated own", secondLine(parked, false), "parked: waiting on the product owner · parked 6 Nov")
	reopened := mk(func(d *Decision) { d.ReopenedBy = &ReopenedBy{ID: "d3", At: "t"} })
	eq(t, "reopened", secondLine(reopened, false), "reopened because d3 changed")
	reopened.State = "ready"
	eq(t, "answered since", secondLine(reopened, false), "")
	eq(t, "plain", secondLine(mk(), false), "")
}

func TestAgoAndWhen(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.Local)
	at := func(day, h, m, s int) string {
		return time.Date(2026, 11, day, h, m, s, 0, time.Local).UTC().Format(time.RFC3339)
	}
	eq(t, "just now", ago(at(12, 11, 59, 40), now), "just now")
	eq(t, "minutes", ago(at(12, 11, 58, 0), now), "2m ago")
	eq(t, "hours", ago(at(12, 9, 0, 0), now), "3h ago")
	eq(t, "days", ago(at(10, 9, 5, 0), now), "10 Nov 09:05")
	eq(t, "not a time", ago("t", now), "")
	eq(t, "today", when(at(12, 9, 5, 0), now), "09:05")
	eq(t, "another day", when(at(4, 10, 42, 0), now), "4 Nov 10:42")
}

func minutesAgo(now time.Time, n int) string {
	return now.Add(-time.Duration(n) * time.Minute).UTC().Format(time.RFC3339)
}

func TestTheDimLine(t *testing.T) {
	counter = 0
	now := time.Now()
	asked := minutesAgo(now, 4)
	eq(t, "waiting", rowSecondLine(mk(func(d *Decision) { d.CreatedAt = asked }), now, false), "choice · asked 4m ago")
	red := []Option{{ID: 1, Label: "Red"}}
	conditioned := mk(func(d *Decision) {
		d.CreatedAt, d.Options, d.State = asked, red, "ready"
		d.Answer = &Answer{Option: intp(1), Condition: "in stock"}
	})
	eq(t, "condition", rowSecondLine(conditioned, now, false), "choice · asked 4m ago · 1 Red · only if in stock")
	q := mk(kind("question"), state("ready"), func(d *Decision) { d.CreatedAt, d.Answer = asked, &Answer{Text: "blue"} })
	eq(t, "question answered", rowSecondLine(q, now, false), "question · asked 4m ago · blue")
	open := mk(kind("question"), func(d *Decision) { d.CreatedAt, d.Options = asked, nil })
	eq(t, "question waiting", rowSecondLine(open, now, false), "question · type an answer · asked 4m ago")
	typed := mk(state("ready"), func(d *Decision) { d.CreatedAt, d.Answer = asked, &Answer{Text: "blue"} })
	if s := rowSecondLine(typed, now, false); !strings.Contains(s, "Something else: blue") {
		t.Errorf("typed %q", s)
	}
	noon := time.Date(now.Year(), now.Month(), now.Day(), 12, 4, 0, 0, time.Local).UTC().Format(time.RFC3339)
	sent := mk(state("sent"), answered(1), func(d *Decision) { d.Options, d.SentAt = red, noon })
	eq(t, "sent", rowSecondLine(sent, now, false), "↗ sent 12:04 · 1 Red")
}

func TestTheDimLineLeadsWithTheProblem(t *testing.T) {
	counter = 0
	now := time.Now()
	asked := minutesAgo(now, 4)
	p := func(d *Decision) { d.CreatedAt, d.Problem = asked, "Where settings are read from" }
	eq(t, "waiting", rowSecondLine(mk(p), now, false), "Where settings are read from · choice · asked 4m ago")
	eq(t, "ready", rowSecondLine(mk(p, state("ready"), answered(1)), now, false), "Where settings are read from · choice · asked 4m ago · 1 Project root")
}

func TestRingMark(t *testing.T) {
	eq(t, "ringed", ringMark("row:d1", "row:d1", true), "›")
	eq(t, "no keys", ringMark("row:d1", "row:d1", false), " ")
	eq(t, "another", ringMark("row:d1", "row:d2", true), " ")
	eq(t, "none", ringMark("row:d1", "", true), " ")
}

func TestToggleGroup(t *testing.T) {
	once := toggleGroup(listView{}, "g:Shed")
	eq(t, "once", once.OpenGroups, []string{"g:Shed"})
	eq(t, "again", toggleGroup(once, "g:Shed").OpenGroups, []string{})
}

// draw builds the list as the pane draws it.
func draw(all []Decision, v listView, rows, width int, focused bool) listOut {
	return listLines(all, v, width, rows, focused, 0, time.Now())
}

// buttons is what the mod's tests call the buttons: the stops and the
// hotkeys, in drawing order.
func buttons(out listOut) []string {
	var keys []string
	for _, l := range out.all() {
		if l.Key != "" {
			keys = append(keys, l.Key)
		}
		keys = append(keys, l.Hotkeys...)
	}
	return keys
}

func rowKeys(out listOut) []string {
	var keys []string
	for _, k := range buttons(out) {
		if strings.HasPrefix(k, "row:") {
			keys = append(keys, k)
		}
	}
	return keys
}

// seg finds the first piece of text drawn exactly so.
func seg(out listOut, text string) *Seg {
	for _, l := range out.all() {
		for i := range l.Segs {
			if l.Segs[i].Text == text {
				return &l.Segs[i]
			}
		}
	}
	return nil
}

// line finds the line with that key or name.
func line(out listOut, key string) *Line {
	for _, l := range out.all() {
		if l.Key == key || l.Name == key {
			return &l
		}
	}
	return nil
}

func hasText(out listOut, part string) bool {
	for _, l := range out.all() {
		if strings.Contains(l.Text(), part) {
			return true
		}
	}
	return false
}

func TestTheListDrawsEveryGroupNewestWaitingFirstWithTheRingOnTheFirstRow(t *testing.T) {
	counter = 0
	all := []Decision{mk(), mk(), mk(state("ready"), answered(2)), mk(group("Sharing links"))}
	out := draw(all, listView{}, 30, 49, true)
	eq(t, "keys", buttons(out), []string{"row:d4", "row:d1", "row:d2", "row:d3", "s", "h"})
	eq(t, "first", out.First, "row:d4")
	eq(t, "stops", out.Stops, []string{"row:d4", "row:d1", "row:d2", "row:d3"})
	if seg(out, "◆ Config file plan · 2 waiting") == nil || seg(out, "◆ Sharing links · 1 waiting") == nil {
		t.Errorf("headings missing:\n%s", out)
	}
}

func TestNoSendKeyWhenNothingIsReadyAndSaysSoWhenThereIsNothing(t *testing.T) {
	counter = 0
	out := listLines([]Decision{mk()}, listView{}, 49, 30, true, 1, time.Now())
	if contains(buttons(out), "s") {
		t.Error("a send key with nothing ready")
	}
	if !hasText(out, "1 decision file couldn't be read") {
		t.Errorf("no unreadable line:\n%s", out)
	}
	out = draw(nil, listView{}, 30, 49, true)
	if !hasText(out, "No decisions yet. Claude adds them here when it needs you.") || !contains(buttons(out), "h") {
		t.Errorf("empty:\n%s", out)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func bigReview() []Decision {
	counter = 0
	var all []Decision
	for range 2 {
		all = append(all, mk(kind("finding")))
	}
	for range 9 {
		all = append(all, mk(kind("finding"), section("claudes-call")))
	}
	for range 3 {
		all = append(all, mk(kind("finding"), section("already-decided")))
	}
	return all
}

func TestClaudesCallAndAlreadyDecidedAreFoldedSubHeadings(t *testing.T) {
	out := draw(bigReview(), listView{}, 40, 49, true)
	eq(t, "keys", buttons(out), []string{"row:d1", "row:d2", "section:g:Config file plan:claudes-call", "section:g:Config file plan:already-decided", "h"})
	heading := seg(out, "◆ Config file plan · 2 waiting")
	if heading == nil || !heading.Style.Bold {
		t.Errorf("waiting heading %+v", heading)
	}
	sub := seg(out, "  ▸ Claude's call · 9")
	if sub == nil || !sub.Style.Dim || seg(out, "  ▸ Already decided · 3") == nil {
		t.Errorf("sub-headings:\n%s", out)
	}
}

func TestWhenNothingNeedsThePersonTheGroupFoldsAndItsHeadingTakesTheRing(t *testing.T) {
	counter = 0
	out := draw([]Decision{mk(section("claudes-call"))}, listView{}, 40, 49, true)
	if seg(out, "✓ Nothing needs you") == nil || seg(out, "▸ Config file plan · nothing waiting") == nil {
		t.Errorf("idle:\n%s", out)
	}
	eq(t, "first", out.First, "group:g:Config file plan")
}

func TestAnOpenSubSectionShowsOnePageWithN(t *testing.T) {
	out := draw(bigReview(), listView{OpenSection: "claudes-call", SectionTab: "g:Config file plan"}, 19, 49, true)
	rows := rowKeys(out)
	eq(t, "first rows", rows[:3], []string{"row:d1", "row:d2", "row:d3"})
	if len(rows) >= 11 || !contains(buttons(out), "n") || contains(buttons(out), "o") {
		t.Errorf("rows %v keys %v", rows, buttons(out))
	}
	if seg(out, "  ▾ Claude's call · 9") == nil {
		t.Errorf("open sub-heading:\n%s", out)
	}
	last := draw(bigReview(), listView{OpenSection: "claudes-call", SectionTab: "g:Config file plan", SectionPage: 20}, 19, 49, true)
	if !contains(rowKeys(last), "row:d11") || !contains(buttons(last), "o") || contains(buttons(last), "n") {
		t.Errorf("last page keys %v", buttons(last))
	}
}

func TestParkedIsAFoldedHeadingAtTheBottom(t *testing.T) {
	counter = 0
	all := []Decision{mk(state("parked"), func(d *Decision) { d.ParkedReason = "later" })}
	out := draw(all, listView{}, 40, 49, true)
	if seg(out, "▸ Parked · 1 parked") == nil || line(out, "row:d1") != nil {
		t.Errorf("folded:\n%s", out)
	}
	out = draw(all, listView{OpenGroups: []string{"parked"}}, 40, 49, true)
	if seg(out, "▾ Parked · 1 parked") == nil || !hasText(out, "Config file plan · later") {
		t.Errorf("unfolded:\n%s", out)
	}
}

// fortySeven is a review with 47 findings: 12 for the person,
// 24 Claude's call, 11 already decided, over one group.
func fortySeven() []Decision {
	counter = 0
	var all []Decision
	for i := range 47 {
		s := "needs-you"
		switch {
		case i%4 == 1 || i%4 == 2:
			s = "claudes-call"
		case i%4 == 3:
			s = "already-decided"
		}
		all = append(all, mk(kind("finding"), group("Search review"), section(s), title(fmt.Sprintf("Search ranking: finding %d", i+1))))
	}
	return all
}

func TestThe47FindingReviewInAShortPaneKeepsTheKeyRow(t *testing.T) {
	all := fortySeven()
	n := 0
	for i := range all {
		if n < 12 && all[i].Section == "needs-you" {
			all[i].State, all[i].Answer = "ready", &Answer{Option: intp(1)}
			n++
		}
	}
	out := draw(all, listView{OpenSection: "claudes-call"}, 24, 49, true)
	if len(rowKeys(out)) > 24-8 || !contains(buttons(out), "h") {
		t.Errorf("rows %d keys %v", len(rowKeys(out)), buttons(out))
	}
}

func TestThirtyFindingsInAShortPaneArePagedAndNReachesTheLast(t *testing.T) {
	counter = 0
	var thirty []Decision
	for range 30 {
		thirty = append(thirty, mk(kind("finding")))
	}
	seen := map[string]bool{}
	v := listView{}
	for range 10 {
		out := draw(thirty, v, 23, 49, true)
		rows := rowKeys(out)
		if len(rows) > 23-12 || !contains(buttons(out), "h") {
			t.Fatalf("page %d: rows %d keys %v", v.SectionPage, len(rows), buttons(out))
		}
		for _, k := range rows {
			seen[k] = true
		}
		if !contains(buttons(out), "n") {
			break
		}
		v.SectionPage++
	}
	if len(seen) != 30 || !seen["row:d30"] {
		t.Errorf("saw %d rows", len(seen))
	}
}

func TestALongGroupWithASubSectionOpenKeepsTheKeyLine(t *testing.T) {
	counter = 0
	var all []Decision
	for range 30 {
		all = append(all, mk(kind("finding")))
	}
	all = append(all, mk(kind("finding"), section("claudes-call")))
	out := draw(all, listView{OpenSection: "claudes-call", SectionTab: "g:Config file plan"}, 20, 49, true)
	if !contains(buttons(out), "h") {
		t.Errorf("keys %v", buttons(out))
	}
}

func TestRulesSitAboveTheGroupsAndAboveTheKeys(t *testing.T) {
	counter = 0
	out := draw([]Decision{mk()}, listView{}, 40, 49, true)
	rules := 0
	for _, l := range out.all() {
		if txt := l.Text(); txt != "" && strings.Trim(txt, "─") == "" {
			rules++
		}
	}
	eq(t, "rules", rules, 2)
}

func TestTheRingedRowGetsTheSelectionAndKeepsItsBar(t *testing.T) {
	counter = 0
	all := []Decision{mk(), mk()}
	out := draw(all, listView{Ring: "row:d2"}, 30, 90, true)
	d2, d1 := line(out, "row:d2"), line(out, "row:d1")
	if !d2.selected() || d1.selected() {
		t.Errorf("selected: d2 %v d1 %v", d2.selected(), d1.selected())
	}
	eq(t, "bar", d2.Segs[0], Seg{Text: "▌", Style: Style{Colour: "suggestion"}})
	compact := draw(all, listView{Ring: "row:d2"}, 9, 90, true)
	if l := line(compact, "row:d2"); !strings.HasPrefix(l.Text(), "▌› d2") || !l.selected() {
		t.Errorf("compact ringed row %q", l.Text())
	}
}

func TestThirtyFindingsOnANineRowPaneFit(t *testing.T) {
	counter = 0
	var thirty []Decision
	for range 30 {
		thirty = append(thirty, mk(kind("finding")))
	}
	out := draw(thirty, listView{Ring: "row:d1"}, 9, 90, true)
	if n := len(out.all()); n > 8 || !contains(buttons(out), "h") || !contains(buttons(out), "n") {
		t.Errorf("%d lines, keys %v", n, buttons(out))
	}
}

func TestNothingNeedsYouWithAnswersReadyWarnsTheyAreNotSent(t *testing.T) {
	counter = 0
	out := draw([]Decision{mk(state("ready"))}, listView{}, 40, 49, true)
	s := seg(out, "1 answer not sent yet · s sends them")
	if s == nil || s.Style.Colour != "warning" {
		t.Errorf("warning %+v:\n%s", s, out)
	}
}

func TestAGroupWithNothingWaitingWhileAnotherHasSomething(t *testing.T) {
	counter = 0
	out := draw([]Decision{mk(group("A"), state("sent")), mk(group("B"))}, listView{}, 40, 49, true)
	if seg(out, "✓ Nothing needs you") != nil {
		t.Errorf("said nothing needs you:\n%s", out)
	}
}

const longTitle = "Delivery notes: the summer rota still has six vans and leaves out Sunday mornings"

func TestALongTitleWrapsOnATallPaneAndIsCutOnACompactOne(t *testing.T) {
	counter = 0
	out := draw([]Decision{mk(title(longTitle))}, listView{}, 30, 49, true)
	if !hasText(out, "leaves out Sunday mornings") || hasText(out, "…") {
		t.Errorf("tall:\n%s", out)
	}
	counter = 0
	out = draw([]Decision{mk(title(longTitle))}, listView{}, 9, 49, true)
	if l := line(out, "row:d1"); !strings.HasSuffix(l.Text(), "…") {
		t.Errorf("compact row %q", l.Text())
	}
}

func TestARowStartsWithItsBarTheIDIsBoldAndATallPaneAddsTheDimLine(t *testing.T) {
	counter = 0
	now := time.Now()
	all := []Decision{mk(func(d *Decision) { d.CreatedAt = minutesAgo(now, 4) }), mk(kind("finding")), mk(state("ready"), answered(1))}
	out := draw(all, listView{}, 30, 49, true)
	for id, colour := range map[string]string{"d1": "suggestion", "d2": "claude", "d3": "success"} {
		if bar := line(out, "row:"+id).Segs[0]; bar.Text != "▌" || bar.Style.Colour != colour {
			t.Errorf("%s bar %+v", id, bar)
		}
	}
	if id := seg(out, "d1"); id == nil || !id.Style.Bold {
		t.Errorf("id %+v", id)
	}
	eq(t, "dim line", line(out, "under:d1").Text(), "▌  choice · asked 4m ago")
	counter = 0
	compact := draw([]Decision{mk()}, listView{}, 9, 49, true)
	if line(compact, "row:d1").Segs[0].Text != "▌" || line(compact, "under:d1") != nil {
		t.Errorf("compact:\n%s", compact)
	}
}

func TestWithNothingWaitingTheLastSendItsRowsAndWhereNewOnesLand(t *testing.T) {
	counter = 0
	now := time.Now()
	at := func(h, m int) string {
		return time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, time.Local).UTC().Format(time.RFC3339)
	}
	sent := func(sentAt string) Decision {
		return mk(state("sent"), answered(1), func(d *Decision) { d.SentAt = sentAt })
	}
	all := []Decision{sent(at(11, 0)), sent(at(11, 30)), sent(at(12, 4)), sent(at(12, 4))}
	eq(t, "all clear", ids(allClear(all)), []string{"d3", "d4", "d2"})
	out := draw(all, listView{}, 40, 49, true)
	if seg(out, "✓ Nothing needs you") == nil || seg(out, "Last sent "+when(at(12, 4), now)+" · 2 answers") == nil {
		t.Errorf("idle lines:\n%s", out)
	}
	rows := rowKeys(out)
	eq(t, "rows", rows[:3], []string{"row:d3", "row:d4", "row:d2"})
	uniq := map[string]bool{}
	for _, r := range rows {
		uniq[r] = true
	}
	eq(t, "no row twice", len(uniq), len(rows))
	if s := seg(out, "New decisions land here."); s == nil || !s.Style.Dim {
		t.Errorf("land here %+v", s)
	}
}

func TestLongTitlesKeepTheKeyLineInTheRows(t *testing.T) {
	long := func(n int) []Decision {
		counter = 0
		var all []Decision
		for range n {
			all = append(all, mk(title("A title long enough to need two lines at forty-nine columns wide")))
		}
		return all
	}
	out := draw(long(6), listView{Ring: "row:d1"}, 9, 49, true)
	if n := len(out.all()); n > 8 || !contains(buttons(out), "h") {
		t.Errorf("49x9: %d lines, keys %v", n, buttons(out))
	}
	out = draw(long(12), listView{Ring: "row:d1"}, 20, 49, true)
	if n := len(out.all()); n > 19 || !contains(buttons(out), "h") {
		t.Errorf("49x20: %d lines, keys %v", n, buttons(out))
	}
}

// A decision being checked before it is taken as Claude's call says so
// after its title, on a short pane, a tall one and in every session.
func TestACheckingDecisionSaysSo(t *testing.T) {
	counter = 0
	checking := mk(title("Rename the helper"), func(d *Decision) { d.Checking = true })
	if r := rowText(checking, 49); !strings.HasPrefix(r, "d1  Rename the helper · checking") {
		t.Errorf("row %q", r)
	}
	if r := rowText(mk(title("Units")), 49); strings.Contains(r, "checking") {
		t.Errorf("row %q", r)
	}
	tall := draw([]Decision{checking}, listView{}, 30, 49, true)
	if !hasText(tall, "Rename the helper · checking") {
		t.Errorf("tall:\n%s", tall)
	}
	if !waitsForUser(checking) {
		t.Error("a checking decision doesn't wait for the user")
	}
	every := everyLines([]Project{{Name: "p", Tabs: []EveryTab{{ID: "t1", Number: 1, Name: "x", Decisions: []Decision{checking}}}}}, "", 60, true)
	found := false
	for _, l := range every.Lines {
		if strings.Contains(l.Text(), "d1  Rename the helper · checking") {
			found = true
		}
	}
	if !found {
		t.Errorf("every session:\n%v", every.Lines)
	}
}

func TestAToldRowGetsTheSentBarColour(t *testing.T) {
	counter = 0
	told := mk(state("ready"), answered(2), func(d *Decision) { d.ToldAt = "t" })
	unsent := mk(state("ready"), answered(2))
	sent := mk(state("sent"), answered(2))
	if barColour(told) != barColour(sent) || barColour(told) == barColour(unsent) {
		t.Errorf("told %+v sent %+v unsent %+v", barColour(told), barColour(sent), barColour(unsent))
	}
}
