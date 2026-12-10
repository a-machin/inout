package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestPeekViewSaysEscCloses(t *testing.T) {
	v := newPeek(nil).View()
	if !strings.Contains(v.Content, "esc closes") {
		t.Errorf("view = %q, want it to say \"esc closes\"", v.Content)
	}
}

func TestPeekWithNothingCounted(t *testing.T) {
	if v := newPeek(nil).View(); !strings.Contains(v.Content, "No turns counted yet") {
		t.Errorf("view = %q", v.Content)
	}
}

func TestPeekShowsCounts(t *testing.T) {
	v := newPeek(map[string]int{"aaaa": 3, "bbbb": 4}).View()
	if !strings.Contains(v.Content, "7 turns") || strings.Contains(v.Content, "No turns") {
		t.Errorf("view = %q", v.Content)
	}
}

func TestPeekCountsSingularAndPlural(t *testing.T) {
	for _, c := range []struct {
		counts map[string]int
		want   string
	}{
		{map[string]int{"aaaa": 1}, "1 turn on 1 tab"},
		{map[string]int{"aaaa": 2}, "2 turns on 1 tab"},
		{map[string]int{"aaaa": 1, "bbbb": 0}, "1 turn on 2 tabs"},
		{map[string]int{"aaaa": 3, "bbbb": 4}, "7 turns on 2 tabs"},
	} {
		if v := newPeek(c.counts).View(); !strings.Contains(v.Content, c.want+"\n") {
			t.Errorf("view = %q, want %q", v.Content, c.want)
		}
	}
}

func TestPeekQuitsOnEscAndQ(t *testing.T) {
	for name, msg := range map[string]tea.KeyPressMsg{
		"esc": {Code: tea.KeyEscape},
		"q":   {Code: 'q', Text: "q"},
	} {
		_, cmd := newPeek(nil).Update(msg)
		if cmd == nil {
			t.Fatalf("%s: no command", name)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s: did not quit", name)
		}
	}
}

func TestReadPeekCounts(t *testing.T) {
	dir := t.TempDir()
	c := loadCounts(dir)
	c.add("aaaa")
	c.add("aaaa")
	if err := c.save(); err != nil {
		t.Fatal(err)
	}
	if got := readPeekCounts(dir); got["aaaa"] != 2 {
		t.Errorf("counts = %v", got)
	}
	if got := readPeekCounts(t.TempDir()); len(got) != 0 {
		t.Errorf("empty folder gave %v", got)
	}
}
