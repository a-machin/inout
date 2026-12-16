package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// homeTabs is treeTabs with their Claudes running, as they are once started.
var homeTabs = func() []protocol.TabInfo {
	out := slices.Clone(treeTabs)
	for i := range out {
		out[i].Running = out[i].Kind == "claude"
	}
	return out
}()

// homeProjects is treeProjects with an archived project after them.
var homeProjects = append(slices.Clone(treeProjects), protocol.ProjectInfo{ID: "old", Name: "SD-500 Old work", Archived: true})

// projectOf is the project of treeTabs' tab id.
func projectOf(id string) string {
	for _, t := range treeTabs {
		if t.ID == id {
			return t.ProjectID
		}
	}
	return ""
}

// A tab's worktree folder is the folder of the nearest .git above it, a
// folder (the repo) or a file (a worktree), else the tab's own folder.
func TestWorktreeFolder(t *testing.T) {
	root := t.TempDir()
	repo, tree, loose := filepath.Join(root, "inout"), filepath.Join(root, "inout-1b"), filepath.Join(root, "notes")
	for _, d := range []string{filepath.Join(repo, ".git"), filepath.Join(repo, "internal", "app"), filepath.Join(tree, "docs"), loose} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: "+repo+"/.git/worktrees/inout-1b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{
		filepath.Join(repo, "internal", "app"): "inout",
		filepath.Join(tree, "docs"):            "inout-1b",
		loose:                                  "notes",
	} {
		if got := worktreeFolder(dir); got != want {
			t.Errorf("worktreeFolder(%s) = %q, want %q", dir, got, want)
		}
	}
}

// The settings page covers the tab: the show says so while it's open, and
// stops saying so when it closes.
func TestShowSaysCoveredUnderSettings(t *testing.T) {
	h := pickerWindow(t, "1b1")
	h.press("ctrl+b", ",")
	if s := h.srv.last(t, protocol.TypeShow); !s.Covered {
		t.Fatalf("under settings: %+v", s)
	}
	h.press("esc")
	if s := h.srv.last(t, protocol.TypeShow); s.Covered {
		t.Fatalf("settings closed: %+v", s)
	}
}
