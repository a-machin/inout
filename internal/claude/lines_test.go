package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLinesCarriesOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	read := func(from int64) int64 {
		t.Helper()
		got = nil
		end, _, err := ReadLines(path, from, func(line []byte) bool { got = append(got, string(line)); return true })
		if err != nil {
			t.Fatal(err)
		}
		return end
	}
	write("one\ntwo\nthr")
	at := read(0)
	if at != 8 || len(got) != 2 || got[1] != "two\n" {
		t.Fatalf("a line still being written is left: %d %q", at, got)
	}
	write("one\ntwo\nthree\n")
	if at = read(at); at != 14 || len(got) != 1 || got[0] != "three\n" {
		t.Fatalf("carries on from the last whole line: %d %q", at, got)
	}
	// Lines longer than the reader's buffer, with short ones between.
	long := strings.Repeat("x", 200<<10)
	write(long + "a\nshort\n" + long + "b\n")
	if read(0); len(got) != 3 || got[0] != long+"a\n" || got[1] != "short\n" || got[2] != long+"b\n" {
		t.Fatalf("long lines: %d", len(got))
	}
	write("one\ntwo\n")
	// Stopping part-way: the next read starts after the line it stopped at.
	end, _, err := ReadLines(path, 0, func([]byte) bool { return false })
	if err != nil || end != 4 {
		t.Fatalf("stopped at %d, %v", end, err)
	}
	if _, _, err := ReadLines(path+"x", 0, nil); err == nil {
		t.Fatal("no file is an error")
	}
}
