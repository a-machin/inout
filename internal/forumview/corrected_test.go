package forumview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/work"
)

// mapForum is a forum where 1A1 has put right some words of one post and all of
// another.
func mapForum(newFrom string) *fakeServer {
	at := func(h, min int) int64 { return time.Date(2026, 12, 15, h, min, 0, 0, time.UTC).Unix() }
	maps := work.From{Tab: "t1", Key: "1A1", Title: "Faster map"}
	return &fakeServer{newFrom: newFrom, posts: []work.Post{
		{ID: "p1", At: at(9, 5), From: maps, Kind: "status", Text: "Drawing the map is twice as fast.\n\nIt was `twice as fast` in both runs."},
		{ID: "p2", At: at(9, 6), From: work.From{Tab: "t2", Key: "main"}, Kind: "note", Text: "Good, that's in the notes.", ReplyTo: "p1"},
		{ID: "p3", At: at(9, 20), From: maps, Kind: "status", Text: "Every tile is kept."},
		{ID: "p4", At: at(9, 40), From: maps, Kind: "status", Text: "About a fifth faster.", Corrects: "p1", Wrong: "twice as fast", ReplyTo: "p1", UserSaw: true},
		{ID: "p5", At: at(9, 50), From: maps, Kind: "status", Text: "Only the last hundred tiles are kept.", Corrects: "p3", ReplyTo: "p3"},
	}}
}

func TestCorrectedGolden(t *testing.T) {
	for _, w := range []int{110, 60, 40} {
		m := view(t, mapForum("p4"), w, 20)
		golden(t, m, "corrected-"+map[int]string{110: "110", 60: "60", 40: "40"}[w])
		for y, l := range strings.Split(plain(m), "\n") {
			if n := ansi.StringWidth(l); n > w {
				t.Errorf("at %d wide row %d is %d", w, y, n)
			}
		}
	}
}

func TestTheOldLineIsStruckOut(t *testing.T) {
	m := view(t, mapForum("p4"), 110, 20)
	drawn := m.View().Content
	for _, want := range []string{strikeOn + "twice as fast" + strikeOff, strikeOn + "Every tile is kept." + strikeOff} {
		if !strings.Contains(drawn, want) {
			t.Errorf("%q isn't there", want)
		}
	}
	if n := strings.Count(plain(m), "●"); n != 2 {
		t.Errorf("%d rows are marked as new, want the two corrected ones", n)
	}
}

func TestStrike(t *testing.T) {
	for want, tc := range map[string]struct {
		lines []string
		words []string
	}{
		"a [b c] d":       {[]string{"a b c d"}, []string{"b c"}},
		"a [b]|[c] d":     {[]string{"a b", "c d"}, []string{"b c"}},
		"a|[b c]|[d e] f": {[]string{"a", "b c", "d e f"}, []string{"b c d e"}},
		"a b":             {[]string{"a b"}, []string{"z"}},
		"[a] b [c]":       {[]string{"a b c"}, []string{"c", "a"}},
		"[a b c]":         {[]string{"a b c"}, []string{"a b", "b c"}},
		"[é] b":           {[]string{"é b"}, []string{"é"}},
	} {
		got := strings.NewReplacer(strikeOn, "[", strikeOff, "]").Replace(strings.Join(strike(tc.lines, tc.words...), "|"))
		if got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

// The open post says what was wrong, what it is now and who knows, as it changes.
func TestOpenCorrectedPost(t *testing.T) {
	srv := mapForum("")
	srv.told = map[string]work.Told{"p4": {Told: []string{"main"}, Waiting: []string{"1B1 Release notes"}}}
	m := view(t, srv, 100, 24)
	m.show("p1")
	golden(t, m, "corrected-open")
	drawn := m.View().Content
	if !strings.Contains(m.strikeText("p1", m.posts[0].Text), "is ~~twice as fast~~.\n\nIt was `twice as fast`") {
		t.Error("the words aren't struck out in the text")
	}
	m.took(readMsg{ForumView: work.ForumView{Told: map[string]work.Told{"p4": {Told: []string{"1B1 Release notes", "main"}}}}})
	if now := m.View().Content; now == drawn || strings.Contains(plain(m), "not told yet") {
		t.Error("it doesn't say 1B1 has been told since")
	}
	m.show("p4")
	if got := plain(m); !strings.Contains(got, "corrects 1A1 Faster map") || !strings.Contains(got, "✓ told") || !strings.Contains(got, "whoever read it") {
		t.Errorf("the correction is\n%s", got)
	}
	m.close()
	if i := m.cursorRow(); m.laid().rows[i].id != "p1" {
		t.Errorf("closing it goes to %s", m.laid().rows[i].id)
	}
	if !slices.Contains(m.laid().order, m.at["p4"]) {
		t.Error("stepping through doesn't reach the correction")
	}
}

// A post read in this view is marked as new again when it's corrected.
func TestACorrectionMarksAReadPost(t *testing.T) {
	srv := mapForum("p1")
	later := srv.posts[3:]
	srv.posts = srv.posts[:3]
	m := view(t, srv, 110, 20)
	m.show("p1")
	m.close()
	was := strings.Count(plain(m), "●")
	m.took(readMsg{ForumView: work.ForumView{Posts: later[:1], NewFrom: "p1"}})
	if now := strings.Count(plain(m), "●"); now != was+1 {
		t.Errorf("%d marks, was %d", now, was)
	}
}

// Putting some words right doesn't answer what the post asked the user. Taking
// it back does.
func TestACorrectedQuestionStillNeedsYou(t *testing.T) {
	for wrong, needs := range map[string]bool{"twice as fast": true, "": false} {
		srv := mapForum("p1")
		srv.posts[0].NeedsUser, srv.posts[3].Wrong = true, wrong
		m := view(t, srv, 110, 20)
		if got := strings.Contains(plain(m), "NEEDS YOU"); got != needs {
			t.Errorf("with %q wrong it needs the user: %v", wrong, got)
		}
	}
}

// Going to a correction from elsewhere in the window opens it, and closing it
// leaves the cursor on the row of the post it corrects.
func TestGoingToACorrection(t *testing.T) {
	srv := mapForum("")
	m := view(t, srv, 100, 30)
	srv.goTo = "p4"
	run(m, m.fetch(false))
	if m.open != "p4" {
		t.Fatalf("open: %q", m.open)
	}
	press(m, "esc")
	if i := m.cursorRow(); m.open != "" || m.laid().rows[i].id != "p1" {
		t.Errorf("open %q, on the row of %q", m.open, m.laid().rows[i].id)
	}
}
