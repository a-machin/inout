package projectfolder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/setupfile"
)

// page is one file of a folder, by its path in it.
type page struct{ path, text string }

func (g Gathered) pages() ([]page, error) {
	out := []page{{"README.md", g.readme()}, {"brief.md", g.briefPage()}, {"forum.md", g.forumPage()}, {"board.md", g.boardPage()},
		{"decisions.md", g.decisionsPage()}}
	if g.Notes != "" {
		out = append(out, page{"notes.md", g.Notes})
	}
	if g.Mine != "" {
		out = append(out, page{"my-notes.md", g.Mine})
	}
	for i, name := range pageNames(g.Sessions) {
		out = append(out, page{"sessions/" + name, g.Sessions[i].page()})
	}
	for _, f := range g.Files {
		out = append(out, page{"files/" + f.Path, f.Text})
	}
	posts, err := lines(g.Posts)
	if err != nil {
		return nil, err
	}
	out = append(out, page{"data/forum.jsonl", posts})
	for _, d := range []struct {
		path string
		v    any
	}{{"data/project.json", g.About}, {"data/board.json", boardFile{append([]board.Card{}, g.Cards...)}}, {"data/decisions.json", g.Decisions}, {"data/sessions.json", g.Sessions}} {
		text, err := encoded(d.v)
		if err != nil {
			return nil, err
		}
		out = append(out, page{d.path, text})
	}
	return out, nil
}

// encoded is v as JSON to read, with < and & as they are.
func encoded(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	if b.String() == "null\n" {
		return "[]\n", err
	}
	return b.String(), err
}

func lines[T any](all []T) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, v := range all {
		if err := enc.Encode(v); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// ErrThere is that the folder to write to has something in it.
var ErrThere = errors.New("it isn't empty")

// Place is where a folder is going: to as a whole path, once it's been checked
// that it can go there. own are InOut's folders, and home the user's, which may
// be a repo of its own.
func Place(to, home string, own ...string) (string, error) {
	to, err := filepath.Abs(to)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(to))
	if err != nil {
		return "", fmt.Errorf("there's no folder %s to put it in", filepath.Dir(to))
	}
	to = filepath.Join(parent, filepath.Base(to))
	switch fi, err := os.Lstat(to); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", err
	case !fi.IsDir():
		return "", errors.New("it's there already, and isn't a folder")
	default:
		all, err := os.ReadDir(to)
		if err != nil {
			return "", err
		}
		if len(all) > 0 {
			return "", ErrThere
		}
	}
	for _, dir := range own {
		mine, err := os.Stat(dir)
		if err != nil {
			continue // it isn't there to be in
		}
		// The folders themselves, as a disk may take STATE for state.
		for in := to; ; in = filepath.Dir(in) {
			if fi, err := os.Stat(in); err == nil && os.SameFile(fi, mine) {
				return "", errors.New("it's in a folder InOut keeps things in")
			}
			if in == filepath.Dir(in) {
				break
			}
		}
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	for dir := to; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil && dir != home {
			return "", fmt.Errorf("it's in the git repo %s, where it could be pushed with everything else", dir)
		}
		if dir == filepath.Dir(dir) {
			return to, nil
		}
	}
}

// Write writes g to the folder to, from Place. It's written beside it and then
// renamed, so there's never part of one there. It clears up when ctx ends.
func (g Gathered) Write(ctx context.Context, to string) error {
	pages, err := g.pages()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(to), "."+filepath.Base(to)+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // gone already once it's renamed
	if err := writePages(ctx, tmp, pages); err != nil {
		return err
	}
	if err := os.Remove(to); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err // it's no longer empty
	}
	return os.Rename(tmp, to)
}

// writePages writes each page in dir, which only the user can read. None can be
// outside it, or in the place of one that's there.
func writePages(ctx context.Context, dir string, pages []page) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range pages {
		if ctx.Err() != nil {
			return errors.New("it was stopped")
		}
		path := filepath.FromSlash(p.path)
		if in := filepath.Dir(path); in != "." {
			if err := root.MkdirAll(in, 0o700); err != nil {
				return err
			}
		}
		f, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(p.text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Says is what the user is told once it's written to the folder shown.
func (g Gathered) Says(shown string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s is written to %s\n\n", line(g.About.Name), shown)
	width := 0
	for _, r := range g.contents() {
		width = max(width, len(r[0]))
	}
	for _, r := range g.contents() {
		fmt.Fprintf(&b, "  %-*s   %s\n", width, r[0], r[1])
	}
	var secret, other []string
	for _, l := range g.About.LeftOut {
		if l.Secret {
			secret = append(secret, line(l.Where))
		} else {
			other = append(other, line(l.String()))
		}
	}
	if len(secret) > 0 {
		fmt.Fprintf(&b, "\nTaken out, as it looks like a password, key or token (%s):\n", count(len(secret), "place"))
		some(&b, secret, ", all in its README.md")
	}
	b.WriteString("\nNot in it:\n")
	for _, text := range g.missing() {
		b.WriteString("  " + text + "\n")
	}
	some(&b, other, ", all in its README.md")
	b.WriteString("\n" + MayMiss + " It hasn't been sent anywhere.\n")
	return setupfile.Shown(b.String()) // a file's name can have escape codes in it
}

// some writes the first few of all, and how many more, with where they are.
func some(b *strings.Builder, all []string, where string) {
	const most = 12
	for i, text := range all {
		if i == most {
			fmt.Fprintf(b, "  and %d more%s\n", len(all)-most, where)
			return
		}
		b.WriteString("  " + text + "\n")
	}
}
