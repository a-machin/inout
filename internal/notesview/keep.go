package notesview

// This file is how the notes are saved without losing anything: A's text
// when a save fails, and the other version when something else (a Claude, or
// a second editor) changed the file since it was read.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
)

// The kinds of version kept beside the notes, as their file names say it.
const (
	otherVersion = "other-version" // the notes as something else had them
	yourVersion  = "your-version"  // A's saved text, when something else has written over it
	neverSaved   = "never-saved"   // A's text from a save that failed, when the notes have changed since
)

// unsavedEnd is the end of the name of a file with text that couldn't be
// saved as the editor ended. The next open takes it up.
const unsavedEnd = ".unsaved"

// saidFor is the least the footer says where a version was kept. It goes at
// the first key after that, so A sees it on coming back to the notes.
const saidFor = 30 * time.Second

// Unsaved is text that couldn't be saved when an editor ended.
type Unsaved struct {
	Path string
	Text string
	Read time.Time // when the notes it was typed in last changed, zero for no file
}

// plainBreaks is text with its line breaks as the editor has them.
func plainBreaks(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// takeIn takes in disk, what something else made of n's file since it was
// last read. Unless that has all of A's lines, A's text saved since the last
// change taken in is kept beside the file first: whatever wrote disk may
// have read the file before A's text was in it.
func (m *Model) takeIn(n *note, disk string, mtime time.Time) error {
	if n.typed && !hasLines(disk, n.text()) {
		if err := m.keep(n, yourVersion, n.text(), "changed elsewhere, yours is kept in "); err != nil {
			return err
		}
		n.typed = false
	}
	n.onDisk(disk, mtime)
	return nil
}

// onDisk takes in text, n's file as it is now.
func (n *note) onDisk(text string, mtime time.Time) {
	n.set(text)
	n.base, n.mtime, n.loaded, n.dirty, n.failed, n.err = text, mtime, true, false, false, ""
}

// takeLeft takes up text left unsaved, just after n was read. It's A's
// latest unless the notes have changed since it was left, when it's kept
// beside them. Its file goes once the text is saved or kept.
func (m *Model) takeLeft(n *note, left []Unsaved) {
	for _, u := range left {
		have, text := plainBreaks(n.text()), plainBreaks(u.Text)
		changed := n.dirty || !n.mtime.Equal(u.Read) // dirty: one was taken up already
		var err error
		switch {
		case text == have || changed && strings.HasPrefix(have, text):
			err = m.files.Drop(u.Path) // the notes have it all
		case changed && !strings.HasPrefix(text, have):
			if err = m.keep(n, neverSaved, u.Text, "not saved last time, kept in "); err == nil {
				err = m.files.Drop(u.Path)
			}
		default:
			n.set(u.Text)
			n.dirty = true
			n.left = append(n.left, u.Path)
		}
		if err != nil {
			n.err = "can't take up unsaved notes: " + err.Error()
		}
	}
	if n.dirty {
		m.saveNote(n)
	}
}

// keep puts text in a file of its own beside n's, and has the footer say so.
func (m *Model) keep(n *note, kind, text, say string) error {
	file, err := m.files.Keep(n.name, kind, text)
	if err != nil {
		return err
	}
	n.said, n.saidAt = say+file, m.now()
	return nil
}

// saveNote writes n's text. Of a change made elsewhere since the file was
// read, lines added at its end go at the end of A's text, and any other
// version is kept beside the file first. A failure is tried again at the
// next check of the files.
func (m *Model) saveNote(n *note) error {
	err := m.writeNote(n)
	n.failed = err != nil
	if err != nil {
		n.err = "can't save the notes: " + err.Error()
		return err
	}
	n.dirty, n.err = false, ""
	for _, file := range n.left {
		if err := m.files.Drop(file); err != nil {
			n.err = "can't remove " + filepath.Base(file) + ", which is saved now: " + err.Error()
		}
	}
	n.left = nil
	return nil
}

func (m *Model) writeNote(n *note) error {
	disk, mtime, err := m.files.Read(n.name)
	if err != nil {
		return err
	}
	if disk != n.base {
		added, only := addedLines(n.base, disk)
		switch text := plainBreaks(n.text()); {
		case text == plainBreaks(disk) || strings.TrimSpace(disk) == "":
			// The same, or nothing to lose.
		case text == plainBreaks(n.base):
			return m.takeIn(n, disk, mtime) // what A typed was taken back
		case only:
			if text = n.text(); text != "" && !strings.HasSuffix(text, "\n") && !strings.HasPrefix(plainBreaks(added), "\n") {
				text += newBreak(added + n.base)
			}
			n.set(text + added)
		default:
			if err := m.keep(n, otherVersion, disk, "also changed elsewhere, kept in "); err != nil {
				return err
			}
		}
		n.base, n.mtime = disk, mtime // dealt with, should the write fail
	}
	text := n.text()
	if plainBreaks(text) == plainBreaks(disk) {
		n.breaksOf(disk)
		return nil
	}
	if mtime, err = m.files.Write(n.name, text); err != nil {
		return err
	}
	n.base, n.mtime, n.typed = text, mtime, true
	return nil
}

// newBreak is a line break like the first in text.
func newBreak(text string) string {
	if before, _, _ := strings.Cut(text, "\n"); strings.HasSuffix(before, "\r") {
		return "\r\n"
	}
	return "\n"
}

// addedLines is what disk has after base, with its own line breaks, when whole
// lines added at the end are all that changed but for the breaks.
func addedLines(base, disk string) (added string, only bool) {
	base = plainBreaks(base)
	plain, only := strings.CutPrefix(plainBreaks(disk), base)
	if !only || base != "" && !strings.HasSuffix(base, "\n") && !strings.HasPrefix(plain, "\n") {
		return "", false
	}
	i := 0
	for range len(base) {
		if strings.HasPrefix(disk[i:], "\r\n") {
			i++
		}
		i++
	}
	return disk[i:], true
}

// hasLines is whether every line of text with anything in it is in disk, in
// the same order: lines added at the end or between them lose nothing.
func hasLines(disk, text string) bool {
	in := strings.Split(plainBreaks(disk), "\n")
	for _, l := range strings.Split(plainBreaks(text), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		i := slices.Index(in, l)
		if i < 0 {
			return false
		}
		in = in[i+1:]
	}
	return true
}

// retry saves the tabs whose last save failed.
func (m *Model) retry() {
	for _, n := range m.tabs {
		if n.failed && n.dirty {
			m.saveNote(n)
		}
	}
}

// leaveUnsaved puts text that can't be saved by for the next open as the
// editor ends, in place of what it took up itself. For a file that was never
// read that's what A typed, on its own.
func (m *Model) leaveUnsaved(n *note) error {
	if !n.loaded {
		n.loaded, n.mtime = true, time.Time{}
		m.typeHeld()
		if n.text() == "" {
			n.dirty = false
			return nil
		}
	}
	read := n.mtime
	if n.waits {
		read = time.Time{} // the notes have changed since, whatever their time
	}
	file, err := m.files.Leave(n.name, n.text(), read)
	if err != nil {
		return err
	}
	for _, old := range n.left {
		m.files.Drop(old) // all in the new one
	}
	n.left, n.dirty, n.waits = []string{file}, false, false
	return nil
}

// Keep writes text to a new file beside name's, called after it, kind and
// the time, and gives its name.
func (d diskFiles) Keep(name, kind, text string) (string, error) {
	path := d[name]
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext) + "." + kind + "-" + time.Now().Format("2006-01-02-150405")
	file, err := newFile(text, func(i string) string { return stem + i + ext })
	return filepath.Base(file), err
}

// Leave writes text that couldn't be saved to a new file beside name's, or
// in unsavedDir when that can't be written, where Left finds it. The new
// file is given read, the time name's file was changed when A's text was
// last put together with it, as its own, so the next open can tell whether
// the notes have changed since.
func (d diskFiles) Leave(name, text string, read time.Time) (string, error) {
	var path string
	var err error
	for _, at := range d.leftAt(name) {
		if path, err = newFile(text, func(i string) string { return at + i }); err == nil {
			break
		}
	}
	if err != nil {
		return "", err
	}
	if read.IsZero() {
		read = noFile
	}
	// Failing only has the next open keep the text in a file of its own.
	os.Chtimes(path, read, read)
	return path, nil
}

// noFile is the time on a file Leave wrote for notes with no file, or none
// that could be read.
var noFile = time.Unix(0, 0)

// unsavedDir is where text goes that couldn't be put beside its notes.
func unsavedDir() string { return filepath.Join(paths.StateDir(), "notes", "unsaved") }

// leftAt is where Leave puts name's text, the first choice first. The one in
// unsavedDir has a sum of the notes' path in it, as many are notes.md.
func (d diskFiles) leftAt(name string) []string {
	return []string{d[name] + unsavedEnd, d.inState(name, "unsaved", unsavedEnd)}
}

// inState is the path of a file about name's in folder dir of InOut's own for
// the notes.
func (d diskFiles) inState(name, dir, end string) string {
	path := d[name]
	file := fmt.Sprintf("%s-%s-%x", filepath.Base(filepath.Dir(path)), filepath.Base(path), sha256.Sum256([]byte(path)))
	return filepath.Join(paths.StateDir(), "notes", dir, file[:len(file)-48]+end)
}

// newFile writes text to the first of the paths path gives (with "", "-2"
// and so on in it) that isn't there, and gives that path. It never writes
// over a file.
func newFile(text string, path func(i string) string) (string, error) {
	var f *os.File
	var err error
	for i := 1; i == 1 || errors.Is(err, os.ErrExist) && i < 100; i++ {
		end := ""
		if i > 1 {
			end = fmt.Sprintf("-%d", i)
		}
		p := path(end)
		if err = os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
			f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		}
	}
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Left is the text Leave put by for name's file. One that can't be read
// stays where it is and doesn't stop the notes opening.
func (d diskFiles) Left(name string) []Unsaved {
	var out []Unsaved
	for _, left := range d.leftAt(name) {
		dir, file := filepath.Split(left)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if end, is := strings.CutPrefix(e.Name(), file); !is || end != "" && end[0] != '-' {
				continue
			}
			path := filepath.Join(dir, e.Name())
			text, at, err := diskFiles{"": path}.Read("")
			if err != nil {
				continue
			}
			if at.Equal(noFile) {
				at = time.Time{}
			}
			out = append(out, Unsaved{Path: path, Text: text, Read: at})
		}
	}
	return out
}

// Drop removes the file at path, which Leave wrote.
func (d diskFiles) Drop(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
