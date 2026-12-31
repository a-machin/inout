package pane

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func flowText(lines []Line) string {
	var out []string
	for _, l := range lines {
		out = append(out, ansi.Strip(Theme{}.Render(l)))
	}
	return strings.Join(out, "\n")
}

func flowDec(id string, n int, group string, state string) DashDecision {
	d := dd("r", group, id, n, day(12, n))
	d.Title = "Title " + id
	d.State, d.Section = state, "needs-you"
	return d
}

func flowInt(i int) *int { return &i }

func flowAnswered(d DashDecision) DashDecision {
	d.Options = []Option{{ID: 1, Label: "Group, under its repo"}, {ID: 2, Label: "Flat"}}
	d.Answer = &Answer{Option: flowInt(1)}
	d.State = "sent"
	return d
}

func workOf(ds ...DashDecision) Work { return Works(ds)[0] }

func flowOf(ds ...DashDecision) ([]Line, []FlowBox, []FlowItem) {
	w := workOf(ds...)
	items := FlowItems(w, ds, AllFilters())
	lines, boxes := FlowLines(items, 80)
	return lines, boxes, items
}

func TestFlowWithOutcome(t *testing.T) {
	d := flowAnswered(flowDec("d1", 1, "G", "sent"))
	d.Outcomes = []Outcome{{Did: "wrote the spec", Commits: []string{"3f2a1c4e9999"}, Files: []string{"a", "b"}}}
	lines, _, _ := flowOf(d)
	s := flowText(lines)
	for _, want := range []string{"You: Group, under its repo", "wrote the spec · 3f2a1c4 · 2 files"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
}

func TestFlowWithoutOutcome(t *testing.T) {
	lines, _, _ := flowOf(flowAnswered(flowDec("d1", 1, "G", "sent")))
	if !strings.Contains(flowText(lines), "Nothing recorded yet") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowClaudesCallIsDashed(t *testing.T) {
	call := flowAnswered(flowDec("d1", 1, "G", "sent"))
	call.DecidedBy = "claude"
	call.Recommendation = &Recommendation{Option: 2}
	lines, _, _ := flowOf(call)
	s := flowText(lines)
	if !strings.HasPrefix(s, "╭┄") || !strings.Contains(s, "\n┆") || !strings.Contains(s, "Claude's call: Flat") {
		t.Fatalf("not dashed:\n%s", s)
	}
	lines, _, _ = flowOf(flowAnswered(flowDec("d2", 1, "G", "sent")))
	s = flowText(lines)
	if !strings.HasPrefix(s, "╭─") || !strings.Contains(s, "\n│") || strings.Contains(s, "┆") {
		t.Fatalf("not solid:\n%s", s)
	}
}

func TestFlowOverruledCall(t *testing.T) {
	d := flowAnswered(flowDec("d1", 1, "G", "sent"))
	d.DecidedBy, d.Overruled = "claude", true
	d.Recommendation = &Recommendation{Option: 2}
	lines, _, _ := flowOf(d)
	s := flowText(lines)
	if !strings.Contains(s, "You overruled: Group, under its repo") || !strings.HasPrefix(s, "╭┄") {
		t.Fatal(s)
	}
	d.Overruled, d.AgreedAt = false, "2026-12-01T10:00:00Z"
	lines, _, _ = flowOf(d)
	if !strings.Contains(flowText(lines), "You agreed") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowSupersededAndLedTo(t *testing.T) {
	d1 := flowDec("d1", 1, "G", "superseded")
	d1.SupersededBy = "d2"
	d2 := flowDec("d2", 2, "G", "open")
	d2.Supersedes = "d1"
	d3 := flowDec("d3", 3, "G", "open")
	d3.DependsOn = []string{"d1"}
	lines, _, items := flowOf(d1, d2, d3)
	got := ""
	for _, it := range items {
		got += it.D.ID + string(rune('0'+it.Depth)) + " "
	}
	// The replaced one is last, and what came after it says so.
	if got != "d20 d30 d10 " {
		t.Fatalf("got %q", got)
	}
	s := flowText(lines)
	if !strings.Contains(s, "Superseded by d2") {
		t.Fatal(s)
	}
	if strings.Count(s, "│ after d1 ") != 2 {
		t.Fatal(s)
	}
	// Superseded is dim throughout.
	for _, seg := range lines[len(lines)-1].Segs {
		if strings.TrimSpace(seg.Text) != "" && !seg.Style.Dim {
			t.Fatalf("not dim: %+v", seg)
		}
	}
}

func TestFlowSupersededByFoundFromAll(t *testing.T) {
	d1 := flowDec("d1", 1, "G", "superseded")
	d2 := flowDec("d2", 2, "G", "open")
	d2.Supersedes = "d1"
	lines, _, _ := flowOf(d1, d2)
	if !strings.Contains(flowText(lines), "Superseded by d2") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowMultipleParents(t *testing.T) {
	d1, d3 := flowDec("d1", 1, "G", "open"), flowDec("d3", 3, "G", "open")
	d4 := flowDec("d4", 4, "G", "open")
	d4.DependsOn = []string{"d1", "d3"}
	lines, _, items := flowOf(d1, d3, d4)
	if items[2].D.ID != "d4" || items[2].Depth != 1 || items[0].Depth != 0 || items[1].Depth != 0 {
		t.Fatalf("%+v", items)
	}
	if !strings.Contains(flowText(lines), "also after d1") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowCrossWork(t *testing.T) {
	d1 := flowDec("d1", 1, "G", "open")
	d5 := flowDec("d5", 5, "G2", "open")
	d5.DependsOn = []string{"d1"}
	all := []DashDecision{d1, d5}
	items := FlowItems(workOf(d5), all, AllFilters())
	if len(items) != 1 || items[0].Depth != 0 || items[0].After != "d1 (G)" {
		t.Fatalf("%+v", items)
	}
	lines, _ := FlowLines(items, 80)
	if !strings.Contains(flowText(lines), "after d1 (G)") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowCycleAndMissing(t *testing.T) {
	d6, d7, d8 := flowDec("d6", 6, "G", "open"), flowDec("d7", 7, "G", "open"), flowDec("d8", 8, "G", "open")
	d6.DependsOn = []string{"d7"}
	d7.DependsOn = []string{"d6"}
	d8.DependsOn = []string{"d99"}
	_, _, items := flowOf(d6, d7, d8)
	if len(items) != 3 {
		t.Fatalf("want 3, got %d", len(items))
	}
	seen := map[string]int{}
	for _, it := range items {
		seen[it.D.ID]++
	}
	for _, id := range []string{"d6", "d7", "d8"} {
		if seen[id] != 1 {
			t.Fatalf("%s drawn %d times", id, seen[id])
		}
	}
}

func TestFlowSelfReference(t *testing.T) {
	d := flowDec("d1", 1, "G", "open")
	d.DependsOn = []string{"d1"}
	_, _, items := flowOf(d)
	if len(items) != 1 || items[0].Depth != 0 {
		t.Fatalf("%+v", items)
	}
}

func TestFlowFilterMovesChildrenUp(t *testing.T) {
	d1 := flowAnswered(flowDec("d1", 1, "G", "sent"))
	d1.DecidedBy = "claude"
	d2 := flowAnswered(flowDec("d2", 2, "G", "sent"))
	d2.DependsOn = []string{"d1"}
	w := workOf(d1, d2)
	if it := FlowItems(w, []DashDecision{d1, d2}, AllFilters()); len(it) != 2 || it[1].Depth != 1 {
		t.Fatalf("%+v", it)
	}
	f := AllFilters()
	f.Calls = false
	it := FlowItems(w, []DashDecision{d1, d2}, f)
	if len(it) != 1 || it[0].D.ID != "d2" || it[0].Depth != 0 {
		t.Fatalf("%+v", it)
	}
}

func TestFlowFiltersShows(t *testing.T) {
	f := Filters{}
	for _, st := range []string{"open", "live", "ready", "withdrawn", "clarity-check", "parked"} {
		d := DashDecision{}
		d.State = st
		want := st != "ready"
		if f.Shows(d) != want {
			t.Fatalf("%s: want %v", st, want)
		}
	}
	sup := DashDecision{}
	sup.State = "superseded"
	if f.Shows(sup) || !AllFilters().Shows(sup) {
		t.Fatal("superseded follows its filter")
	}
}

func TestFlowBareDecision(t *testing.T) {
	d := DashDecision{}
	d.ID, d.Title, d.State, d.Section = "d1", "Bare", "open", "needs-you"
	lines, boxes, _ := flowOf(d)
	if !strings.Contains(flowText(lines), "Waiting for you") || len(boxes) != 1 {
		t.Fatal(flowText(lines))
	}
	if strings.Contains(flowText(lines), "\n│  │") {
		t.Fatalf("blank box row:\n%s", flowText(lines))
	}
}

func TestFlowLinesFitWidth(t *testing.T) {
	var ds []DashDecision
	prev := ""
	for i, id := range []string{"d1", "d2", "d3", "d4", "d5"} {
		d := flowAnswered(flowDec(id, i+1, "G", "sent"))
		d.Title = "A rather long title with Supercalifragilisticexpialidocious_words and 日本語の文字"
		d.Impact = "hard-to-undo"
		d.State = "open"
		d.Outcomes = []Outcome{{Did: strings.Repeat("long ", 20), Commits: []string{"abcdef0123"}, Files: []string{"x"}}}
		if prev != "" {
			d.DependsOn = []string{prev}
		}
		prev = id
		ds = append(ds, d)
	}
	items := FlowItems(workOf(ds...), ds, AllFilters())
	if items[4].Depth != 4 {
		t.Fatalf("want a chain, got %+v", items)
	}
	for _, w := range []int{30, 60, 120} {
		lines, _ := FlowLines(items, w)
		for _, l := range lines {
			if got := DisplayWidth(l.Text()); got > w {
				t.Fatalf("width %d: line %d wide: %q", w, got, l.Text())
			}
		}
	}
}

func TestFlowBoxesCoverRows(t *testing.T) {
	d1 := flowAnswered(flowDec("d1", 1, "G", "sent"))
	d2 := flowDec("d2", 2, "G", "open")
	d2.Title = strings.Repeat("wrapping title ", 12)
	d3 := flowDec("d3", 3, "G", "parked")
	lines, boxes, _ := flowOf(d1, d2, d3)
	if len(boxes) != 3 {
		t.Fatal(len(boxes))
	}
	next := 0
	for i, b := range boxes {
		if b.Top < next || b.Height < 3 {
			t.Fatalf("box %d: %+v after row %d", i, b, next)
		}
		if !strings.Contains(lines[b.Top].Text(), "╭") || !strings.Contains(lines[b.Top+b.Height-1].Text(), "╰") {
			t.Fatalf("box %d does not frame its rows", i)
		}
		next = b.Top + b.Height
	}
	if boxes[0].Key != "r/d2" || next != len(lines) {
		t.Fatalf("%+v, %d lines", boxes, len(lines))
	}
}

func TestFlowStateWords(t *testing.T) {
	for st, word := range map[string]string{"ready": "answered", "clarity-check": "being checked", "parked": "parked", "withdrawn": "withdrawn"} {
		d := flowDec("d1", 1, "G", st)
		lines, _, _ := flowOf(d)
		if !strings.Contains(flowText(lines), word) {
			t.Fatalf("%s: %s", st, flowText(lines))
		}
	}
	d := flowDec("d1", 1, "G", "open")
	d.Impact = "hard-to-undo"
	lines, _, _ := flowOf(d)
	if !strings.Contains(flowText(lines), "hard to undo") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowWithdrawnWordings(t *testing.T) {
	d := flowDec("d1", 1, "G", "withdrawn")
	d.WithdrawnBy, d.WithdrawnReason = "check", "too vague"
	lines, _, _ := flowOf(d)
	if !strings.Contains(flowText(lines), "Withdrawn by the check: too vague") {
		t.Fatal(flowText(lines))
	}
	d.WithdrawnBy = "person"
	lines, _, _ = flowOf(d)
	if !strings.Contains(flowText(lines), "Withdrawn by you") {
		t.Fatal(flowText(lines))
	}
	d.WithdrawnBy = ""
	lines, _, _ = flowOf(d)
	if !strings.Contains(flowText(lines), "│ Withdrawn  ") || strings.Contains(flowText(lines), "Withdrawn by") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowAnswerTextAndCondition(t *testing.T) {
	d := flowDec("d1", 1, "G", "ready")
	d.Answer = &Answer{Text: "do it my way", Condition: "tests pass"}
	lines, _, _ := flowOf(d)
	if !strings.Contains(flowText(lines), "You: do it my way · if tests pass") {
		t.Fatal(flowText(lines))
	}
}

func TestFlowTwoOlderDecisionsUnderOneNewer(t *testing.T) {
	d1, d2, d3 := flowDec("d1", 1, "G", "open"), flowDec("d2", 2, "G", "open"), flowDec("d3", 3, "G", "open")
	d1.DependsOn = []string{"d3"}
	d2.DependsOn = []string{"d3"}
	_, _, items := flowOf(d1, d2, d3)
	var got []string
	for _, it := range items {
		got = append(got, fmt.Sprintf("%s:%d", it.D.ID, it.Depth))
	}
	if strings.Join(got, " ") != "d3:0 d1:1 d2:1" {
		t.Fatalf("got %v", got)
	}
}

func TestFlowAfterAndLedToIgnoreAnotherCloneWithTheSameRepoName(t *testing.T) {
	a := flowDec("d1", 1, "Other", "open")
	a.Folder = "/s/r-11111111"
	b := flowDec("d2", 2, "G", "open")
	b.Folder = "/s/r-22222222"
	b.DependsOn = []string{"d1"}
	w := Works([]DashDecision{b})[0]
	items := FlowItems(w, []DashDecision{a, b}, Filters{})
	if items[0].After != "" {
		t.Fatalf("after %q", items[0].After)
	}
	if got := recordText(RecordLines(b, []DashDecision{a, b}, 60)); strings.Contains(got, "d1 Title d1") {
		t.Fatal(got)
	}
}
