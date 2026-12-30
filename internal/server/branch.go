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
	_, gitdir := gitDirOf(cwd)
	if gitdir == "" {
		return ""
	}
	return headOf(gitdir)
}

// gitDirOf is the top folder of the checkout cwd is in and where git keeps that
// checkout's HEAD, both "" when it's in none or that can't be read.
func gitDirOf(cwd string) (top, gitdir string) {
	if cwd == "" {
		return "", ""
	}
	dir := filepath.Clean(cwd)
	for {
		dotgit := filepath.Join(dir, ".git")
		if info, err := os.Lstat(dotgit); err == nil {
			if info.IsDir() {
				return dir, dotgit
			}
			// A worktree or submodule: .git is a file, "gitdir: <path>".
			data, err := os.ReadFile(dotgit)
			if err != nil {
				return "", ""
			}
			path, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
			if !ok {
				return "", ""
			}
			path = strings.TrimSpace(path)
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			return dir, path
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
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
