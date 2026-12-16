package links

import (
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/linkscan"
)

func TestPinToggleAndPersist(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1765000000, 0)
	s := loadPins(dir, nil)
	e := entry{Text: "internal/app/app.go", Kind: linkscan.File, Line: 40}
	if !s.toggle("session:s1", e, now) {
		t.Fatal("first toggle didn't pin")
	}
	// A second store on the same folder reads the pin back.
	got := loadPins(dir, nil).pins("session:s1")
	if len(got) != 1 || got[0].Text != e.Text || got[0].Kind != e.Kind || got[0].Line != 40 || !got[0].Pinned.Equal(now) {
		t.Fatalf("pins after reload %+v", got)
	}
	if s.toggle("session:s1", e, now.Add(time.Minute)) {
		t.Fatal("second toggle didn't unpin")
	}
	if got := loadPins(dir, nil).pins("session:s1"); len(got) != 0 {
		t.Fatalf("pins after unpinning %+v", got)
	}
}

func TestForgetTabKeepsSessionPins(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1765000000, 0)
	s := loadPins(dir, nil)
	e := entry{Text: "https://github.com/o/r/pull/41", Kind: linkscan.PR}
	s.toggle("tab:t1", e, now)
	s.toggle("session:t1", e, now)
	s.forgetTab("t1")
	if got := s.pins("tab:t1"); len(got) != 0 {
		t.Errorf("tab pins kept %+v", got)
	}
	if got := s.pins("session:t1"); len(got) != 1 {
		t.Errorf("session pins %+v", got)
	}
	if got := loadPins(dir, nil).pins("tab:t1"); len(got) != 0 {
		t.Errorf("tab pins kept on disk %+v", got)
	}
}

// A file pinned by the path it was shown as, before pins kept absolute
// paths, still unpins.
func TestPinToggleUnpinsOlderRelativePin(t *testing.T) {
	s := loadPins(t.TempDir(), nil)
	now := time.Unix(1765000000, 0)
	s.toggle("tab:t1", entry{Text: "a/b.go", Kind: linkscan.File, Line: 3}, now)
	if s.toggle("tab:t1", entry{Text: "a/b.go", Abs: "/w/a/b.go", Kind: linkscan.File, Line: 3}, now) {
		t.Fatal("it pinned again rather than unpinning")
	}
	if got := s.pins("tab:t1"); len(got) != 0 {
		t.Fatalf("pins %+v", got)
	}
}
