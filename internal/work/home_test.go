package work

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "work.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"First", "Second"} {
		if _, err := s.Create(name, "", time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	home := func(want string) {
		t.Helper()
		p, found := s.HomeOf("/r")
		if p.ID != want || found != (want != "") {
			t.Fatalf("HomeOf(/r) = %q %v, want %q", p.ID, found, want)
		}
	}
	home("")
	ok(s.SetHome("first", "/r"))
	home("first")
	if s.SetHome("second", "/r") == nil {
		t.Fatal("a second home for a repo was allowed")
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	home("first")
	ok(s.Archive("first"))
	home("")
	ok(s.SetHome("second", "/r"))
	ok(s.RestoreAt("first", time.Now()))
	home("second")
	if p, _ := s.Get("first"); p.Home != "" {
		t.Fatalf("restored project is still a home of %q", p.Home)
	}
}
