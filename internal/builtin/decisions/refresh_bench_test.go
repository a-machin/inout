package decisions

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	claudecalls "github.com/AaronMachin/inout/internal/builtin/decisions/calls"
	"github.com/AaronMachin/inout/internal/builtin/decisions/deliver"
	"github.com/AaronMachin/inout/internal/builtin/decisions/store"
	"github.com/AaronMachin/inout/internal/builtin/decisions/threshold"
	"github.com/AaronMachin/inout/internal/builtin/decisions/tools"
)

// How long a refresh takes, by part. By default on a made-up store of 1,500
// decisions; DECISIONS_BENCH_HOME names a home folder holding a COPY of
// .claude/decisions (and, in DECISIONS_BENCH_DATA, a copy of the plugin's
// data folder) to time a real one:
//
//	go test -run '^$' -bench Refresh -benchtime 20x .
//
// Never point it at the real home folder: it rewrites decision files.

type quietHost struct{}

func (quietHost) Call(string, any, any) error { return nil }

// timedHome is the store to time, and the plugin's data folder.
func timedHome(b *testing.B) (home, data string) {
	log.SetOutput(io.Discard)
	b.Cleanup(func() { log.SetOutput(os.Stderr) })
	home, data = os.Getenv("DECISIONS_BENCH_HOME"), os.Getenv("DECISIONS_BENCH_DATA")
	if real, err := os.UserHomeDir(); home != "" && (err != nil || filepath.Clean(home) == filepath.Clean(real)) {
		b.Fatal("DECISIONS_BENCH_HOME is the real home folder: give it a copy")
	}
	if data == "" {
		data = b.TempDir()
	}
	if home == "" {
		home = b.TempDir()
		fillStore(b, home, 10, 150)
	}
	b.Setenv("HOME", home)
	return home, data
}

// fillStore writes repos folders of n decisions each: one in ten waits for
// the user, one in four is Claude's call, the rest were sent.
func fillStore(tb testing.TB, home string, repos, n int) {
	tb.Helper()
	long := "A walk through what someone sees today, long enough to be like a real one. "
	for r := range repos {
		st := store.Open(filepath.Join(store.Root(home), fmt.Sprintf("repo%d-%08x", r, r)))
		for s := range 5 {
			r := &store.SessionRecord{Version: 1, Session: fmt.Sprintf("s%d-%d", r, s), Title: "Work", Summary: long, Now: &store.SessionNow{Text: "building"}}
			if err := store.WriteSession(st.Dir(), r); err != nil {
				tb.Fatal(err)
			}
		}
		for i := 1; i <= n; i++ {
			one := 1
			d := &store.Decision{Version: 1, ID: fmt.Sprintf("d%d", i), Number: i, Section: "needs-you", Kind: "choice",
				Group: "Work", Title: fmt.Sprintf("Question %d", i), Scenario: long + long + long, Checked: long, IfNothing: long,
				Options: []store.Option{{ID: 1, Label: "One", Changes: long, Pros: []string{"a", "b"}, Cons: []string{"c"}},
					{ID: 2, Label: "Two", Changes: long, Pros: []string{"a"}, Cons: []string{"c", "d"}, NotChosen: long}},
				Recommendation: &store.Recommendation{Option: 1, Reason: long},
				Session:        fmt.Sprintf("s%d-%d", r, i%5), State: "sent",
				CreatedAt: time.Now().Add(-time.Duration(i) * time.Hour).UTC().Format(time.RFC3339Nano),
				Answer:    &store.Answer{Option: &one, AnsweredAt: "2026-12-20T10:00:00Z"}}
			switch {
			case i%10 == 0:
				d.State, d.Answer = "open", nil
			case i%4 == 0:
				d.DecidedBy, d.Section = "claude", "claudes-call"
			}
			if err := st.Write(d); err != nil {
				tb.Fatal(err)
			}
		}
	}
}

// benchRig is around and the panes over home, with a strip, the decisions
// tab's two lists connected, as one person has them, and a tab open for each of the
// eight sessions with the most decisions.
func benchRig(b *testing.B, home, data string) (*around, *panes, []store.Located) {
	b.Helper()
	every, _, err := readEvery(home)
	if err != nil || len(every) == 0 {
		b.Fatalf("no decisions to time: %v", err)
	}
	n := map[string]int{}
	for _, l := range every {
		n[l.Decision.Session]++
	}
	delete(n, "")
	seen, looked := claudecalls.NewSeen(data), NewLooked(data)
	ar := newAround(quietHost{}, store.Root(home), func() ([]store.Located, int, error) { return readEvery(home) }, seen.LastLooked, realClock{})
	for i := 1; i <= 8 && len(n) > 0; i++ {
		most := ""
		for s := range n {
			if most == "" || n[s] > n[most] || n[s] == n[most] && s < most {
				most = s
			}
		}
		delete(n, most)
		id := fmt.Sprintf("t%d", i)
		ar.tabs[id] = tabRecord{ID: id, Number: i, Order: i, Name: id, Session: most, ProjectID: "p", ProjectName: "p", State: "working"}
		if i == 1 {
			t := ar.tabs[id]
			t.Key = "main"
			ar.tabs[id] = t
		}
	}
	env := tools.Env{Steps: threshold.NewSteps(data)}
	h := &panes{
		build: func() world { return readWorld(ar, env, findHome(), seen.LastLooked, looked) }, host: quietHost{},
		deps:    paneDeps{root: store.Root(home), holds: deliver.NewHolds(deliver.RealClock(), deliver.HoldFor, func() {})},
		conns:   map[*paneConn]bool{},
		windows: map[string]string{"w": "t1", tabKey: "t1", tabBoardKey: "t1"},
	}
	for _, key := range []string{"w", tabKey, tabBoardKey} {
		ours, theirs := net.Pipe()
		go io.Copy(io.Discard, theirs)
		b.Cleanup(func() { ours.Close(); theirs.Close() })
		h.conns[&paneConn{c: ours, window: key, strip: key == "w"}] = true
	}
	return ar, h, every
}

// BenchmarkRefresh is a whole refresh of the badges and then the panes.
// "changed" rewrites one decision before each, "same" changes nothing.
func BenchmarkRefresh(b *testing.B) {
	home, data := timedHome(b)
	ar, h, every := benchRig(b, home, data)
	ar.refresh(false)
	h.Refresh()
	one := every[len(every)/2]
	st := store.Open(filepath.Join(store.Root(home), one.Repo))
	for _, changed := range []bool{true, false} {
		name := map[bool]string{true: "changed", false: "same"}[changed]
		b.Run(name, func(b *testing.B) {
			var around, panes time.Duration
			for i := range b.N {
				if changed {
					b.StopTimer()
					d, err := st.Read(one.Decision.ID)
					if err != nil {
						b.Fatal(err)
					}
					d.Title = fmt.Sprintf("Changed %d", i)
					if err := st.Write(d); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
				t0 := time.Now()
				ar.refresh(false)
				t1 := time.Now()
				h.Refresh()
				around, panes = around+t1.Sub(t0), panes+time.Since(t1)
			}
			b.ReportMetric(float64(around.Milliseconds())/float64(b.N), "around-ms/op")
			b.ReportMetric(float64(panes.Milliseconds())/float64(b.N), "panes-ms/op")
		})
	}
}

// BenchmarkRefreshParts times what a refresh is made of, on its own.
func BenchmarkRefreshParts(b *testing.B) {
	home, data := timedHome(b)
	ar, h, every := benchRig(b, home, data)
	ar.refresh(false)
	w := h.build()
	b.Logf("%d decisions, %d of Claude's calls listed, %d waiting", len(every), len(callsFor(w, w.looked)), waitingForUser(w))
	part := func(name string, f func()) {
		b.Run(name, func(b *testing.B) {
			for range b.N {
				f()
			}
		})
	}
	part("signature", func() { ar.signature(w.looked) })
	part("readEvery", func() { readEvery(home) })
	part("build", func() { h.build() })
	part("everyFor", func() { everyFor(w) })
	part("snapshotFor", func() { snapshotFor(w, "t1", nil) })
	part("callsFor", func() { callsFor(w, w.looked) })
	part("overlayFor", func() { overlayFor(w, "t1", nil) })
	part("toPane", func() { toPane(w.root, every[len(every)/2]) })
	s := snapshotFor(w, "t1", everyFor(w))
	s.Calls = callsFor(w, w.looked)
	part("marshal", func() { json.Marshal(s) })
}

// BenchmarkToolCall is decisions_list, and the reads decisions_add makes
// before its clarity check, in the repository with the most decisions. The
// check may then wait 8 of the 10 seconds InOut gives a call.
func BenchmarkToolCall(b *testing.B) {
	home, data := timedHome(b)
	every, _, err := readEvery(home)
	if err != nil || len(every) == 0 {
		b.Fatalf("no decisions to time: %v", err)
	}
	n := map[string]int{}
	most := every[0]
	for _, l := range every {
		if n[l.Repo]++; n[l.Repo] > n[most.Repo] {
			most = l
		}
	}
	st := store.Open(filepath.Join(store.Root(home), most.Repo))
	env := tools.Env{Steps: threshold.NewSteps(data), Store: func(string) (*store.Store, error) { return st, nil }}
	b.Run("list", func(b *testing.B) {
		for range b.N {
			if text, bad := tools.Call(env, tools.Request{Tool: "decisions_list", Session: most.Decision.Session, Cwd: home}); bad {
				b.Fatal(text)
			}
		}
	})
	b.Run("readsBeforeAnAdd", func(b *testing.B) {
		for range b.N {
			st.ForSession(most.Decision.Session)
			st.All()
		}
	})
}
