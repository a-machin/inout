package configfile

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// This file reads the person's folder: from the disk, or from a copy of it in
// memory, for a program that can't wait for the disk.

// held is a folder's files as they were.
type held struct {
	names, files []string // the ids there, and those that aren't folders
	err          error    // of listing them
	text         map[string]heldText
}

type heldText struct {
	data []byte
	err  error
}

// Hold is f with the person's files as they are now kept in memory: reading
// it never touches the disk. Write and Remove still do, and don't change it.
func (f Folder) Hold() Folder {
	f.held = nil
	if f.Own == "" {
		return f
	}
	h := &held{text: map[string]heldText{}}
	found, err := os.ReadDir(f.Own)
	h.names, h.files, h.err = fileIDs(found, true), fileIDs(found, false), err
	for _, id := range h.names {
		data, err := f.ownText(id)
		h.text[id] = heldText{data, err}
	}
	f.held = h
	return f
}

// Now is f read from the disk again.
func (f Folder) Now() Folder {
	f.held = nil
	return f
}

// Same reports whether two folders that are held have the same files in them.
func (f Folder) Same(g Folder) bool {
	a, b := f.held, g.held
	if a == nil || b == nil {
		return a == b
	}
	if said(a.err) != said(b.err) || !slices.Equal(a.names, b.names) || !slices.Equal(a.files, b.files) {
		return false
	}
	return !slices.ContainsFunc(a.names, func(id string) bool {
		x, y := a.text[id], b.text[id]
		return !bytes.Equal(x.data, y.data) || said(x.err) != said(y.err)
	})
}

func said(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ownNames is the id of everything in the person's folder with a file's name,
// and ownFiles those that aren't folders.
func (f Folder) ownNames() ([]string, error) {
	if f.held != nil {
		return f.held.names, f.held.err
	}
	found, err := os.ReadDir(f.Own)
	return fileIDs(found, true), err
}

func (f Folder) ownFiles() ([]string, error) {
	if f.held != nil {
		return f.held.files, f.held.err
	}
	found, err := os.ReadDir(f.Own)
	return fileIDs(found, false), err
}

func fileIDs(entries []fs.DirEntry, folders bool) []string {
	var out []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && goodID.MatchString(id) && (folders || !e.IsDir()) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// ownText is the text of the person's file with an id, whatever is in it.
func (f Folder) ownText(id string) ([]byte, error) {
	if f.held != nil {
		t, ok := f.held.text[id]
		if !ok {
			return nil, errors.Join(f.held.err, fs.ErrNotExist)
		}
		return t.data, t.err
	}
	path := filepath.Join(f.Own, id+".json")
	st, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, err
	case !st.Mode().IsRegular():
		return nil, &Problem{Path: path, Text: "this isn't a file"}
	case st.Size() > maxSize:
		return nil, tooBig(path)
	}
	return os.ReadFile(path)
}

// OwnText is the text of the person's file with an id, for one that has a
// mistake in it. Read is for the rest.
func (f Folder) OwnText(id string) ([]byte, error) {
	if f.Own == "" || !goodID.MatchString(id) {
		return nil, ErrMissing
	}
	return f.ownText(id)
}
