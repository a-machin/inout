package pane

import (
	"reflect"
	"testing"
)

func TestWideCharactersTakeTwoColumnsCombiningMarksNone(t *testing.T) {
	for _, c := range []struct {
		text string
		want int
	}{
		{"abc", 3}, {"共有", 4}, {"レシピ", 6}, {"한글", 4}, {"🔗🍲", 4}, {"é", 1}, {"★ › … ⤷", 7},
	} {
		if got := DisplayWidth(c.text); got != c.want {
			t.Errorf("DisplayWidth(%q) = %d, want %d", c.text, got, c.want)
		}
	}
}

func TestACutTextFitsAndAWideCharacterIsNeverCutInHalf(t *testing.T) {
	for _, c := range []struct {
		text    string
		columns int
		want    string
	}{
		{"short", 10, "short"}, {"レシピ共有", 6, "レシ…"}, {"ab🔗cd", 4, "ab…"}, {"共有", 1, "…"}, {"abc", 0, "…"},
	} {
		if got := CutToWidth(c.text, c.columns); got != c.want {
			t.Errorf("CutToWidth(%q, %d) = %q, want %q", c.text, c.columns, got, c.want)
		}
	}
	if w := DisplayWidth(CutToWidth("レシピ共有", 6)); w > 6 {
		t.Errorf("cut to 6 is %d wide", w)
	}
}

func TestSplittingKeepsCombiningMarksAndAlwaysMovesOn(t *testing.T) {
	for _, c := range []struct {
		text       string
		columns    int
		head, tail string
	}{
		{"aéb", 2, "aé", "b"}, {"共有", 3, "共", "有"}, {"共有", 1, "共", "有"},
	} {
		head, tail := SplitAtColumns(c.text, c.columns)
		if head != c.head || tail != c.tail {
			t.Errorf("SplitAtColumns(%q, %d) = %q, %q", c.text, c.columns, head, tail)
		}
	}
}

func TestPaddingCountsColumns(t *testing.T) {
	if got := PadToWidth("共有", 6); got != "共有  " {
		t.Errorf("PadToWidth = %q", got)
	}
}

func TestWrapAndCapLines(t *testing.T) {
	if got := wrapLines("one two three", 7); !reflect.DeepEqual(got, []string{"one two", "three"}) {
		t.Errorf("wrapLines = %q", got)
	}
	got, cut := capLines("one two three four five", 7, 2)
	if !cut || !reflect.DeepEqual(got, []string{"one two", "three…"}) {
		t.Errorf("capLines = %q, %v", got, cut)
	}
}
