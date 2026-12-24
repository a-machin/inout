package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
)

// File is a settings file as it was when read, for a program that can't wait
// for the disk: nothing here touches it but Read.
type File struct {
	path string
	data []byte
	err  error // of reading it
}

// Read is the settings file at path as it is now, or why it can't be read.
func Read(path string) File {
	lookForNvim()
	data, err := os.ReadFile(path)
	return File{path, data, err}
}

// Settings is what f sets, as Reload gives it.
func (f File) Settings(was Settings) (Settings, error) { return read(f.path, f.data, f.err, &was) }

// Err is why f won't read, or nil.
func (f File) Err() error {
	_, err := f.Settings(Settings{})
	return err
}

// With is f as Set would leave the file, which it doesn't touch.
func (f File) With(key string, value any) (File, error) {
	edit, err := setting(key, value)
	if err != nil {
		return f, err
	}
	return f.edited(edit)
}

// Without is f as Clear would leave the file, which it doesn't touch.
func (f File) Without(key string) (File, error) {
	if errors.Is(f.err, os.ErrNotExist) {
		return f, nil
	}
	return f.edited(clearing(key))
}

// Taken is every value Without would take out of f for key: more than one when
// it's there twice, or by an old name too.
func (f File) Taken(key string) []json.RawMessage {
	entries, err := parseObject(f.data)
	if err != nil {
		return nil
	}
	return taken(entries, key)
}

func (f File) edited(edit func([]entry) ([]entry, error)) (File, error) {
	data, err := changed(f.path, f.data, f.err, edit)
	if err != nil {
		return f, err
	}
	return File{path: f.path, data: data}, nil
}

// Same reports whether f and g are the same file with the same in it.
func (f File) Same(g File) bool {
	return f.path == g.path && bytes.Equal(f.data, g.data) && (f.err == nil) == (g.err == nil) &&
		(f.err == nil || f.err.Error() == g.err.Error())
}
