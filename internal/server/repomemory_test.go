package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
)

const overAndNot = "## For good\n- a rule\n\n## For now\n- over (until 2020-01-01)\n- not over (until 2999-01-01)\n"

// A session reading the repo's memory isn't told what is over, even when
// the main agent has been running since before it was. The file is that
// agent's to change, so reading leaves it alone.
func TestRepoMemoryLeavesOutWhatIsOver(t *testing.T) {
	srv, _, ids, _ := repoWorld(t)
	path := filepath.Join(paths.ProjectDir("home"), "memory.md")
	must(t, os.WriteFile(path, []byte(overAndNot), 0o600))
	got, fail := opCall(t, srv, "repo-memory", ids["onework"], nil)
	if fail != "" || strings.Contains(got, "- over") || !strings.Contains(got, "- a rule\n") || !strings.Contains(got, "- not over") {
		t.Fatalf("got %q, %q", got, fail)
	}
	wantMemoryFile(t, path, overAndNot)
}

// A repo's main agent starts with a tidied memory, and what was taken out is
// in memory-ended.md. A project that is no repo's home keeps its file as is.
func TestRepoMainAgentStartsWithATidyMemory(t *testing.T) {
	repo := gitRepo(t, "app")
	no := false
	for name, home := range map[string]*bool{"home": nil, "not a home": &no} {
		t.Run(name, func(t *testing.T) {
			srv, _, _ := standingServer(t)
			p, err := srv.work.Create("App", "", srv.clock())
			must(t, err)
			dir := paths.ProjectDir(p.ID)
			path := filepath.Join(dir, "memory.md")
			must(t, os.WriteFile(path, []byte(overAndNot), 0o600))
			srv.ensureStanding([]settings.StandingProject{{Name: "App", Cwd: repo, Home: home}})
			if home != nil {
				wantMemoryFile(t, path, overAndNot)
				return
			}
			wantMemoryFile(t, path, strings.Replace(overAndNot, "- over (until 2020-01-01)\n", "", 1))
			if b, err := os.ReadFile(filepath.Join(dir, "memory-ended.md")); err != nil || !strings.Contains(string(b), "- over (") {
				t.Fatalf("memory-ended.md is %q, %v", b, err)
			}
		})
	}
}
