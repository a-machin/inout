package server

import (
	"slices"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/work"
)

func TestRepoProjects(t *testing.T) {
	srv, _, _ := harnessTabServer(t)
	st, err := work.Open(paths.ProjectsFile())
	if err != nil {
		t.Fatal(err)
	}
	srv.work = st
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"One", "Elsewhere", "Gone", "Home"} {
		_, err := st.Create(name, "", time.Unix(1, 0))
		must(err)
	}
	must(st.SetRepo("one", "/r"))
	must(st.SetRepo("elsewhere", "/other"))
	must(st.SetRepo("gone", "/r"))
	must(st.Archive("gone"))
	must(st.SetHome("home", "/r"))
	var got []string
	for _, p := range srv.repoProjects("/r") {
		got = append(got, p.ID)
	}
	if want := []string{"home", "one"}; !slices.Equal(got, want) {
		t.Fatalf("repoProjects(/r) = %v, want %v", got, want)
	}
	if got := srv.repoProjects(""); got != nil {
		t.Fatalf("repoProjects of no repo = %v, want none", got)
	}
}
