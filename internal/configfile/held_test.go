package configfile

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"
)

// A folder that's held reads the same as it did from the disk, whatever has
// happened there since, and Now is the folder as it is.
func TestHeldReadsAsItWas(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("mine.json", `{"name": "Mine", "extends": "base", "a": 1}`)
	put("deep.json", `{"extends": "mine"}`)
	put("wrong.json", "{\n  nope")
	put("Upper.json", `{}`)
	put("notes.txt", "not one")
	put("big.json", string(make([]byte, maxSize+1)))
	if err := os.Mkdir(filepath.Join(dir, "folder.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "gone.json")); err != nil {
		t.Fatal(err)
	}
	f := Folder{Own: dir, Shipped: fstest.MapFS{"base.json": {Data: []byte(`{"name": "Base", "b": 2}`)}}}

	type got struct {
		File File
		Err  string
	}
	all := func(f Folder) (list []Entry, files map[string]got) {
		list, files = f.List(), map[string]got{}
		for i := range list {
			if list[i].Err != nil {
				list[i].Err = errors.New(list[i].Err.Error())
			}
		}
		for _, id := range []string{"mine", "deep", "wrong", "upper", "Upper", "big", "folder", "gone", "base", "none", "../mine"} {
			file, err := f.Read(id)
			file.merged = nil
			g := got{File: file}
			if err != nil {
				g.Err = err.Error()
			}
			files[id] = g
		}
		return list, files
	}
	list, files := all(f)
	held := f.Hold()
	if !held.Same(f.Hold()) {
		t.Error("held twice, and they differ")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	heldList, heldFiles := all(held)
	if !reflect.DeepEqual(heldList, list) {
		t.Errorf("the list is\n%+v, want\n%+v", heldList, list)
	}
	for id, want := range files {
		if !reflect.DeepEqual(heldFiles[id], want) {
			t.Errorf("%s is\n%+v, want\n%+v", id, heldFiles[id], want)
		}
	}
	if held.Same(f.Hold()) {
		t.Error("the files have gone, and it's said to be the same")
	}
	if _, err := held.Now().Read("mine"); !errors.Is(err, ErrMissing) {
		t.Errorf("read now, mine gives %v", err)
	}
	if _, err := (Folder{Own: dir}).Hold().Read("mine"); !errors.Is(err, ErrMissing) {
		t.Errorf("with no folder, mine gives %v", err)
	}
}
