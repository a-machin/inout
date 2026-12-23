package claude

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AaronMachin/inout/internal/conversation"
)

// Reader reads Claude Code's conversations, each a transcript at
// <projects>/<folder>/<id>.jsonl, with its subagents' in
// <projects>/<folder>/<id>/subagents.
type Reader struct{ projects string }

var _ conversation.Reader = (*Reader)(nil)

// NewReader is the reader of the conversations under projects, which is
// ~/.claude/projects but for tests. Read and ReadBack take any path.
func NewReader(projects string) *Reader { return &Reader{projects} }

const transcriptExt = ".jsonl"

// plainID reports whether id is a file's name and nothing more.
func plainID(id string) bool {
	return id != "" && !strings.HasPrefix(id, ".") && !strings.ContainsAny(id, "/\\*?[\x00")
}

// folderFor is the name of the folder Claude Code keeps the conversations of
// sessions started in dir in.
func folderFor(dir string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, dir)
}

// foldersFor is the folders that may have the conversations of sessions started
// in cwd. Claude Code names one after the real directory: /tmp/x on a Mac is
// /private/tmp/x.
func (r *Reader) foldersFor(cwd string) []string {
	out := []string{filepath.Join(r.projects, folderFor(cwd))}
	if real, err := filepath.EvalSymlinks(cwd); err == nil && real != cwd {
		out = append(out, filepath.Join(r.projects, folderFor(real)))
	}
	return distinct(out)
}

// distinct is dirs with one of each folder, whatever links lead to it.
func distinct(dirs []string) []string {
	seen := map[string]bool{}
	return slices.DeleteFunc(dirs, func(dir string) bool {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			real = dir
		}
		was := seen[real]
		seen[real] = true
		return was
	})
}

// folders is every folder of conversations there is.
func (r *Reader) folders() ([]string, error) {
	if r.projects == "" {
		return nil, fs.ErrNotExist
	}
	list, err := os.ReadDir(r.projects)
	if err != nil {
		return nil, err
	}
	var out, links []string
	for _, d := range list {
		path := filepath.Join(r.projects, d.Name())
		if d.IsDir() {
			out = append(out, path)
		} else if d.Type()&fs.ModeSymlink != 0 {
			links = append(links, path) // as when they're kept with someone's settings
		}
	}
	if len(links) == 0 {
		return out, nil
	}
	return distinct(append(out, links...)), nil // a folder itself before a link to it
}

// source is the transcript at path, never a link, which could lead anywhere.
func source(path, parent string) (conversation.Source, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return conversation.Source{}, err
	}
	if !info.Mode().IsRegular() {
		return conversation.Source{}, fs.ErrNotExist
	}
	return conversation.Source{
		Path: path, ID: strings.TrimSuffix(filepath.Base(path), transcriptExt), Parent: parent,
		Size: info.Size(), Modified: info.ModTime(),
	}, nil
}

func (r *Reader) Find(id, cwd string) (conversation.Source, error) {
	if !plainID(id) {
		return conversation.Source{}, fs.ErrInvalid
	}
	if cwd != "" && r.projects != "" {
		for _, dir := range r.foldersFor(cwd) {
			if s, err := source(filepath.Join(dir, id+transcriptExt), ""); err == nil {
				return s, nil
			}
		}
	}
	dirs, err := r.folders()
	if err != nil {
		return conversation.Source{}, err
	}
	for _, dir := range dirs {
		if s, err := source(filepath.Join(dir, id+transcriptExt), ""); err == nil {
			return s, nil
		}
	}
	return conversation.Source{}, fs.ErrNotExist
}

func (r *Reader) List(q conversation.Query) (found []conversation.Source, unread int, err error) {
	var dirs []string
	if q.Cwd != "" && r.projects != "" {
		dirs = r.foldersFor(q.Cwd)
	} else if dirs, err = r.folders(); errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	} else if err != nil {
		return nil, 0, err
	}
	ids := map[string]bool{}
	for _, id := range q.IDs {
		ids[id] = true
	}
	for _, dir := range dirs {
		list, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unread++
		}
		for _, f := range list {
			id, transcript := strings.CutSuffix(f.Name(), transcriptExt)
			if q.IDs != nil && !ids[id] {
				continue
			}
			switch {
			case transcript && f.Type().IsRegular():
				if s, err := source(filepath.Join(dir, f.Name()), ""); err == nil && !s.Modified.Before(q.Since) {
					found = append(found, s)
				}
			case q.Subagents && f.IsDir():
				// Its own transcript may be older than Since, or gone.
				subs, n, err := r.Subagents(filepath.Join(dir, f.Name()+transcriptExt))
				unread += n
				if err != nil {
					unread++
				}
				for _, s := range subs {
					if !s.Modified.Before(q.Since) {
						found = append(found, s)
					}
				}
			}
		}
	}
	return found, unread, nil
}

func (r *Reader) Subagents(path string) (found []conversation.Source, unread int, err error) {
	session := strings.TrimSuffix(path, transcriptExt)
	root := filepath.Join(session, "subagents")
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			unread++
			return nil
		}
		if d.Type().IsRegular() && filepath.Ext(path) == transcriptExt {
			if s, err := source(path, filepath.Base(session)); err == nil {
				found = append(found, s)
			}
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return found, unread, err
}

// isSubagent reports whether the transcript at path is a subagent's, by where
// it is.
func (r *Reader) isSubagent(path string) bool {
	rel, err := filepath.Rel(r.projects, path)
	if r.projects == "" || err != nil {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) > 3 && parts[2] == "subagents"
}

// openTranscript opens the file at path and gives its size. It is checked
// first, as opening a pipe would wait for a writer.
func openTranscript(path string) (*os.File, int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	if info, err = f.Stat(); err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// giver hands a caller the entries it wants.
type giver struct {
	want     conversation.Want
	subagent bool
	entry    func(*conversation.Entry) bool
}

// give gives the line at offset, if there's anything in it to give, and reports
// whether to go on.
func (g *giver) give(line []byte, offset int64, provisional bool) bool {
	line = bytes.TrimRight(line, "\r\n")
	if len(bytes.TrimSpace(line)) == 0 || !mayHave(line, g.want) {
		return true
	}
	e := conversation.Entry{Offset: offset, Raw: line, Provisional: provisional}
	decodeEntry(line, g.subagent, &e)
	return !g.want.Keep(&e) || g.entry(&e)
}

func (r *Reader) Read(path string, cursor conversation.Cursor, want conversation.Want, entry func(*conversation.Entry) bool) (conversation.Cursor, error) {
	f, size, err := openTranscript(path)
	if err != nil {
		return cursor, err
	}
	defer f.Close()
	at := int64(cursor)
	if at < 0 || at > size {
		return cursor, conversation.ErrRewritten
	}
	if at > 0 {
		// A cursor is always just after a line end.
		var before [1]byte
		if _, err := f.ReadAt(before[:], at-1); err != nil {
			return cursor, err
		}
		if before[0] != '\n' {
			return cursor, conversation.ErrRewritten
		}
	}
	g := giver{want: want, subagent: r.isSubagent(path), entry: entry}
	// Not ReadLines, which opens the file again and might get another one.
	in := bufio.NewReaderSize(io.NewSectionReader(f, at, math.MaxInt64-at), 64<<10)
	var long []byte // a line longer than in's buffer, put together here
	for {
		line, err := in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = append(long, line...)
			continue
		}
		if err != nil && err != io.EOF {
			return conversation.Cursor(at), err
		}
		if len(long) > 0 {
			long = append(long, line...)
			line, long = long, long[:0]
		}
		if err == io.EOF {
			g.give(line, at, true) // no line end yet
			return conversation.Cursor(at), nil
		}
		start := at
		at += int64(len(line))
		if !g.give(line, start, false) {
			return conversation.Cursor(at), nil
		}
	}
}

// backChunk is how much of a file ReadBack reads at a time.
const backChunk = 256 << 10

func (r *Reader) ReadBack(path string, limit int64, want conversation.Want, entry func(*conversation.Entry) bool) (cut bool, err error) {
	f, size, err := openTranscript(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	start := int64(0)
	if limit > 0 && size > limit {
		start, cut = size-limit, true
	}
	g := giver{want: want, subagent: r.isSubagent(path), entry: entry}
	var rest []byte // the end of a line whose start hasn't been read yet
	pos, chunk := size, int64(backChunk)
	for pos > start {
		n := min(chunk, pos-start)
		pos -= n
		buf := make([]byte, n, n+int64(len(rest)))
		if _, err := f.ReadAt(buf, pos); err == io.EOF {
			return cut, conversation.ErrRewritten // it got shorter while being read
		} else if err != nil {
			return cut, err
		}
		buf = append(buf, rest...)
		whole := pos == 0 // whether the first line in buf is all there
		for {
			i := bytes.LastIndexByte(buf, '\n')
			if i < 0 && !whole {
				break
			}
			offset := pos + int64(i) + 1
			if !g.give(buf[i+1:], offset, offset+int64(len(buf)-i-1) == size) {
				return cut, nil
			}
			if i < 0 {
				return cut, nil
			}
			buf = buf[:i]
		}
		if chunk *= 2; int64(len(buf)) < n {
			chunk = backChunk // only a line longer than a chunk needs more at once
		}
		rest = slices.Clip(buf)
	}
	return cut, nil
}
