package server

import (
	"os"
	"path/filepath"
	"strings"
)

// branchOf is the git branch checked out in cwd's repo: the first 7
// characters of the commit when HEAD is detached, "" when cwd isn't in a
// repo or anything can't be read. It reads the files rather than running
// git, so it is cheap enough to ask every couple of seconds.
func branchOf(cwd string) string {
	if cwd == "" {
		return ""
	}
	dir := filepath.Clean(cwd)
	for {
		dotgit := filepath.Join(dir, ".git")
		if info, err := os.Lstat(dotgit); err == nil {
			gitdir := dotgit
			if !info.IsDir() {
				// A worktree or submodule: .git is a file, "gitdir: <path>".
				data, err := os.ReadFile(dotgit)
				if err != nil {
					return ""
				}
				path, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
				if !ok {
					return ""
				}
				gitdir = strings.TrimSpace(path)
				if !filepath.IsAbs(gitdir) {
					gitdir = filepath.Join(dir, gitdir)
				}
			}
			return headOf(gitdir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// headOf reads gitdir's HEAD: the branch it names, or a detached commit's
// first 7 characters.
func headOf(gitdir string) string {
	data, err := os.ReadFile(filepath.Join(gitdir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(data))
	if name, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
		return name
	}
	if len(head) == 40 && strings.Trim(head, "0123456789abcdef") == "" {
		return head[:7]
	}
	return ""
}
