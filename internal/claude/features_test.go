package claude_test

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/activity"
	"github.com/AaronMachin/inout/internal/builtin/notes/record"
	"github.com/AaronMachin/inout/internal/claude"
	"github.com/AaronMachin/inout/internal/improve/digest"
	search "github.com/AaronMachin/inout/internal/said"
)

var update = flag.Bool("update", false, "write testdata/features again from what the features give now")

// TestFeaturesShowTheSame holds the features that read conversations to what
// each gave on 23 December 2026, when it still had a decoder of its own: the
// files in testdata/features were written by that code.
func TestFeaturesShowTheSame(t *testing.T) {
	root := t.TempDir()
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	keep := func(body string, path ...string) string {
		p := put(t, body, append([]string{root, "-work"}, path...)...)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		at = at.Add(-time.Minute)
		return p
	}
	var sessions, paths []string
	for seed := range uint64(6) {
		s := fmt.Sprintf("s%d", seed)
		r := rand.New(rand.NewPCG(seed, 11))
		body := made(r, s, 50)
		switch seed {
		case 4:
			body = strings.TrimSuffix(body, "\n")
		case 5:
			body = body[:len(body)-40]
		}
		sessions, paths = append(sessions, s), append(paths, keep(body, s+".jsonl"))
		side := strings.ReplaceAll(made(r, s, 20), `{"type":"`, `{"isSidechain":true,"type":"`)
		keep(side, s, "subagents", "agent-1.jsonl")
		keep(side, s, "subagents", "workflows", "wf_1", "agent-2.jsonl")
		keep("output", s, "tool-results", "1.txt")
	}

	same := func(name, got string) {
		t.Helper()
		path := filepath.Join("testdata", "features", name+".txt")
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got == string(want) {
			return
		}
		g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range min(len(g), len(w)) {
			if g[i] != w[i] {
				t.Fatalf("%s: line %d is\n%s\nnot\n%s", name, i+1, g[i], w[i])
			}
		}
		t.Fatalf("%s: %d lines, not %d", name, len(g), len(w))
	}
	shown := func(b *strings.Builder, s string, r activity.Result) {
		fmt.Fprintf(b, "%s, partial %v\n", s, r.Partial)
		for _, e := range r.Events {
			fmt.Fprintf(b, "%s %q %q %q %q %q edited %v written %v sub %v clipped %v\n", e.At.Format(time.RFC3339), e.Label, e.Detail, e.Path, e.Before, e.After, e.Edited, e.Written, e.Sub, e.Clipped)
		}
	}

	reader := claude.NewReader(root)
	var timeline, changes, turns strings.Builder
	for i, s := range sessions {
		got, err := activity.Read(t.Context(), reader, s)
		if err != nil {
			t.Fatal(err)
		}
		shown(&timeline, s, got)
		if got, err = activity.ReadEdits(t.Context(), reader, s); err != nil {
			t.Fatal(err)
		}
		shown(&changes, s, got)
		turn, ok, err := record.ReadTurn(reader, paths[i])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&turns, "== %s, found %v\n%s\n", s, ok, turn)
	}
	same("timeline", timeline.String())
	same("changes", changes.String())
	same("record", turns.String())

	dir := filepath.Join(t.TempDir(), "search")
	if _, err := search.Open(dir, reader).Update(t.Context(), sessions); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, "said-0.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// A conversation's number is whatever order they were found in.
	lines := strings.Split(string(text), "\n")
	numbers := map[string]string{}
	for i, l := range lines {
		if n, rest, ok := strings.Cut(l, "\t"); ok {
			if numbers[n] == "" {
				numbers[n] = fmt.Sprint(len(numbers))
			}
			lines[i] = numbers[n] + "\t" + rest
		}
	}
	same("search", strings.Join(lines, "\n"))

	week, err := digest.Build(t.Context(), digest.Options{Reader: reader, Outputs: root, Since: at.Add(-7 * 24 * time.Hour), Now: at.Add(24 * time.Hour), Excerpts: true})
	if err != nil {
		t.Fatal(err)
	}
	same("digest", string(week.Markdown()))
}
