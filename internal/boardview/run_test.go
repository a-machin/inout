package boardview

import (
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/board"
)

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"a", "b"}} {
		err := Run(args, func(string) string { return "" })
		if err == nil || err.Error() != "usage: inout board <project id>" {
			t.Errorf("Run(%q) = %v, want the usage error", args, err)
		}
	}
}

func TestRunNeedsTab(t *testing.T) {
	err := Run([]string{"p1"}, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "board tab") {
		t.Errorf("Run with no tab = %v, want an error naming the board tab", err)
	}
}

func TestUpdateArgsOmitsNil(t *testing.T) {
	col, take := "doing", true
	got := updateArgs("b1", &col, &take)
	want := map[string]any{"id": "b1", "column": "doing", "take": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updateArgs = %v, want %v", got, want)
	}
	title := "t"
	got = editArgs("b2", board.Text{Title: "s"}, &title, nil)
	want = map[string]any{"id": "b2", "title": "t", "was": board.Text{Title: "s"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updateArgs = %v, want %v", got, want)
	}
}
