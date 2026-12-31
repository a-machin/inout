// Package images keeps pasted screenshots in the plugin's data folder.
package images

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Keep is how long a saved image stays before the sweep deletes it.
const Keep = 30 * 24 * time.Hour

// Dir is the images folder under the plugin's data folder.
func Dir(data string) string { return filepath.Join(data, "images") }

// errNoData is returned when there is no data folder to keep images in, so a
// missing INOUT_PLUGIN_DATA never means writing into ./images.
var errNoData = errors.New("images: no plugin data folder")

func newName(now time.Time, ext string) (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(b) + ext, nil
}

// NewPath makes the images folder and returns an unused file name in it.
func NewPath(data string, now time.Time) (string, error) {
	return newPath(data, now, ".png")
}

func newPath(data string, now time.Time, ext string) (string, error) {
	if data == "" {
		return "", errNoData
	}
	dir := Dir(data)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name, err := newName(now, ext)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// CopyIn copies the image file src into the folder, keeping its extension,
// and returns the new path.
func CopyIn(data, src string, now time.Time) (string, error) {
	dst, err := newPath(data, now, strings.ToLower(filepath.Ext(src)))
	if err != nil {
		return "", err
	}
	if err := Copy(dst, src); err != nil {
		return "", err
	}

	return dst, nil
}

// Copy copies the file src to dst, whole or not at all.
func Copy(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(out.Name(), dst)
}

// Restore is the path of the image called name in the folder, copied back
// from src when it isn't there, as after a sweep. One still in a draft counts as
// new, so it isn't swept soon after it is sent.
func Restore(data, name, src string) string {
	path := filepath.Join(Dir(data), filepath.Base(name))
	info, err := os.Stat(path)
	switch now := time.Now(); {
	case err == nil && now.Sub(info.ModTime()) > 24*time.Hour:
		os.Chtimes(path, now, now)
	case err != nil && data != "" && os.MkdirAll(Dir(data), 0o700) == nil:
		Copy(path, src) // without it the image keeps its place in the text
	}
	return path
}

// IsImagePath reports whether s, as a terminal drops a file (maybe quoted,
// a file:// URL, or with escaped spaces), names an existing image file.
func IsImagePath(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	s = strings.TrimPrefix(s, "file://")
	s = strings.ReplaceAll(s, `\ `, " ")
	switch strings.ToLower(filepath.Ext(s)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return false
	}
	fi, err := os.Stat(s)
	return err == nil && fi.Mode().IsRegular()
}

// Sweep deletes files in the folder last changed before now-keep. A missing
// folder, or no data folder at all, is not an error and touches nothing.
func Sweep(data string, now time.Time, keep time.Duration) (removed int, err error) {
	if data == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(Dir(data))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-keep)
	var first error
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if fi.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(Dir(data), e.Name())); err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			removed++
		}
	}
	return removed, first
}
