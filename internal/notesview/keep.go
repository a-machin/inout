package notesview

// This file is how the notes are saved without losing anything: A's text
// when a save fails, and the other version when something else (a Claude, or
// a second editor) changed the file since it was read.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The kinds of version kept beside the notes, as their file names say it.
const (
	otherVersion = "other-version" // the notes as something else had them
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
	File string // its name in the notes' folder
	Text string
	Read time.Time // when the notes it was typed in last changed, zero for no file
}

// plainBreaks is text with its line breaks as the editor has them.
func plainBreaks(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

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
		have, text := n.text(), plainBreaks(u.Text)
		changed := n.dirty || !n.mtime.Equal(u.Read) // dirty: one was taken up already
		var err error
		switch {
		case text == have || changed && strings.HasPrefix(have, text):
			err = m.files.Drop(n.name, u.File) // the notes have it all
		case changed && !strings.HasPrefix(text, have):
			if err = m.keep(n, neverSaved, u.Text, "not saved last time, kept in "); err == nil {
				err = m.files.Drop(n.name, u.File)
			}
		default:
			n.set(text)
			n.dirty = true
			n.left = append(n.left, u.File)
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
		if err := m.files.Drop(n.name, file); err != nil {
			n.err = "can't remove " + file + ", which is saved now: " + err.Error()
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
		switch text := n.text(); {
		case text == plainBreaks(disk) || strings.TrimSpace(disk) == "":
			// The same, or nothing to lose.
		case text == plainBreaks(n.base):
			n.set(disk) // what A typed was taken back
		case only:
			if text != "" && !strings.HasSuffix(text, "\n") && !strings.HasPrefix(added, "\n") {
				text += "\n"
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
	if text == plainBreaks(disk) {
		return nil
	}
	if mtime, err = m.files.Write(n.name, text); err != nil {
		return err
	}
	n.base, n.mtime = text, mtime
	return nil
}

// addedLines is what disk has after base, when whole lines added at the end
// are all that changed.
func addedLines(base, disk string) (added string, only bool) {
	base, disk = plainBreaks(base), plainBreaks(disk)
	added, only = strings.CutPrefix(disk, base)
	return added, only && (base == "" || strings.HasSuffix(base, "\n") || strings.HasPrefix(added, "\n"))
}

// retry saves the tabs whose last save failed.
func (m *Model) retry() {
	for _, n := range m.tabs {
		if n.failed && n.dirty {
			m.saveNote(n)
		}
	}
}

// leaveUnsaved puts text that can't be saved beside the notes as the editor
// ends, in place of what it took up from there itself.
func (m *Model) leaveUnsaved(n *note) error {
	file, err := m.files.Leave(n.name, n.text(), n.mtime)
	if err != nil {
		return err
	}
	for _, old := range n.left {
		m.files.Drop(n.name, old) // all in the new one
	}
	n.left, n.dirty = []string{file}, false
	return nil
}

// Keep writes text to a new file beside name's, called after it, kind and
// the time, and gives its name.
func (d diskFiles) Keep(name, kind, text string) (string, error) {
	path := d[name]
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext) + "." + kind + "-" + time.Now().Format("2006-01-02-150405")
	return newFile(text, func(i string) string { return stem + i + ext })
}

// Leave writes text that couldn't be saved to a new file beside name's,
// where Left finds it. The new file is given read, the time name's file was
// changed when A's text was last put together with it, as its own, so the
// next open can tell whether the notes have changed since.
func (d diskFiles) Leave(name, text string, read time.Time) (string, error) {
	file, err := newFile(text, func(i string) string { return d[name] + unsavedEnd + i })
	if err != nil {
		return "", err
	}
	if read.IsZero() {
		read = noFile
	}
	// Failing only has the next open keep the text in a file of its own.
	os.Chtimes(filepath.Join(filepath.Dir(d[name]), file), read, read)
	return file, nil
}

// noFile is the time on a file Leave wrote for notes with no file yet.
var noFile = time.Unix(0, 0)

// newFile writes text to the first of the paths path gives (with "", "-2"
// and so on in it) that isn't there, and gives its name. It never writes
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
	return filepath.Base(f.Name()), nil
}

// Left is the text Leave put beside name's file. One that can't be read
// stays where it is and doesn't stop the notes opening.
func (d diskFiles) Left(name string) []Unsaved {
	dir, file := filepath.Split(d[name])
	entries, _ := os.ReadDir(dir)
	var out []Unsaved
	for _, e := range entries {
		if end, is := strings.CutPrefix(e.Name(), file+unsavedEnd); !is || end != "" && end[0] != '-' {
			continue
		}
		text, at, err := diskFiles{"": filepath.Join(dir, e.Name())}.Read("")
		if err != nil {
			continue
		}
		if at.Equal(noFile) {
			at = time.Time{}
		}
		out = append(out, Unsaved{File: e.Name(), Text: text, Read: at})
	}
	return out
}

// Drop removes file, which Left gave, from beside name's file.
func (d diskFiles) Drop(name, file string) error {
	err := os.Remove(filepath.Join(filepath.Dir(d[name]), file))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
