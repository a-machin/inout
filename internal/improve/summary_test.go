package improve

import (
	"reflect"
	"testing"
)

func TestParseSummary(t *testing.T) {
	got := ParseSummary("# Week 52\n\n## highlights\r\n- one\r\n  carried on\n* two\n  - a detail\n\nnot a point\n\n## Changes\n\n### CLAUDE.md\n" +
		"- `.claude/CLAUDE.md` hunk 1: the reason\n  goes on\n- `a b.md`, hunk 12: x `c.md` hunk 3: y\n### Roles\n- no path\n\n## Not changed\n- `d.md` hunk 1: no\n")
	want := Summary{
		Highlights: []string{"one carried on", "two - a detail"},
		HasChanges: true,
		Changes:    []Reason{{".claude/CLAUDE.md", 1, "the reason goes on"}, {"a b.md", 12, "x `c.md` hunk 3: y"}},
		Unread:     []string{"no path"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
	if got := ParseSummary("## Changes\n"); !got.HasChanges || len(got.Changes)+len(got.Unread) != 0 {
		t.Errorf("%+v", got)
	}
}
