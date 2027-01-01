package update

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeBin(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstall(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "inout")
	newBin := filepath.Join(t.TempDir(), "inout")
	writeBin(t, dest, "old")
	writeBin(t, newBin, "new")
	oldInfo, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}

	if err := Install(newBin, dest); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "new" {
		t.Fatalf("dest = %q", got)
	}
	if got := read(t, dest+".old"); got != "old" {
		t.Fatalf("dest.old = %q", got)
	}
	// The old file was renamed over, never written: inout.old is the same
	// file the old dest was.
	oldNow, err := os.Stat(dest + ".old")
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(oldInfo, oldNow) {
		t.Fatal("inout.old isn't the file that was installed before")
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v", info.Mode())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("left behind in %s: %v", dir, entries)
	}

	// A second install replaces the previous .old.
	writeBin(t, newBin, "newer")
	if err := Install(newBin, dest); err != nil {
		t.Fatal(err)
	}
	if read(t, dest) != "newer" || read(t, dest+".old") != "new" {
		t.Fatalf("dest = %q, dest.old = %q", read(t, dest), read(t, dest+".old"))
	}
}

func TestInstallFresh(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "bin", "inout")
	newBin := filepath.Join(t.TempDir(), "inout")
	writeBin(t, newBin, "new")
	if err := Install(newBin, dest); err != nil {
		t.Fatal(err)
	}
	if read(t, dest) != "new" {
		t.Fatal("not installed")
	}
	if _, err := os.Stat(dest + ".old"); !os.IsNotExist(err) {
		t.Fatal("there was nothing to keep as .old")
	}
}

func TestInstallRefusesLink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "checkout-inout")
	writeBin(t, target, "mine")
	dest := filepath.Join(dir, "inout")
	if err := os.Symlink(target, dest); err != nil {
		t.Fatal(err)
	}
	newBin := filepath.Join(t.TempDir(), "inout")
	writeBin(t, newBin, "new")

	err := Install(newBin, dest)
	if err == nil || !strings.Contains(err.Error(), target) {
		t.Fatalf("Install error = %v, want one naming %s", err, target)
	}
	if got, _ := os.Readlink(dest); got != target {
		t.Fatalf("link now points at %q", got)
	}
	if read(t, target) != "mine" {
		t.Fatal("the link's target was changed")
	}
	if _, err := os.Lstat(dest + ".old"); !os.IsNotExist(err) {
		t.Fatal("a .old was made for a refused install")
	}
}

func TestUndo(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "inout")
	newBin := filepath.Join(t.TempDir(), "inout")
	writeBin(t, dest, "old")
	writeBin(t, newBin, "new")
	if err := Install(newBin, dest); err != nil {
		t.Fatal(err)
	}
	if err := Undo(dest, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dest); got != "old" {
		t.Fatalf("dest = %q after Undo", got)
	}
	err := Undo(dest, "", "")
	if err == nil || err.Error() != "there's no previous build to go back to" {
		t.Fatalf("second Undo = %v", err)
	}
}

func TestInstallFailedCopyKeepsOld(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "inout")
	writeBin(t, dest, "current")
	writeBin(t, dest+".old", "previous")

	if err := Install(filepath.Join(t.TempDir(), "missing"), dest); err == nil {
		t.Fatal("Install of a missing file should fail")
	}
	if read(t, dest) != "current" || read(t, dest+".old") != "previous" {
		t.Fatalf("dest = %q, dest.old = %q", read(t, dest), read(t, dest+".old"))
	}
	if err := Undo(dest, "", ""); err != nil {
		t.Fatal(err)
	}
	if read(t, dest) != "previous" {
		t.Fatal("Undo didn't go back to the previous build")
	}
}

func TestUndoWhenOldIsTheSameFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "inout")
	writeBin(t, dest, "current")
	if err := os.Link(dest, dest+".old"); err != nil {
		t.Fatal(err)
	}
	err := Undo(dest, "", "")
	if err == nil || err.Error() != "there's no previous build to go back to" {
		t.Fatalf("Undo = %v", err)
	}
	if _, err := os.Lstat(dest + ".old"); !os.IsNotExist(err) {
		t.Fatal("the .old that is the current build should be removed")
	}
	if read(t, dest) != "current" {
		t.Fatal("dest changed")
	}
}

func TestRunSkipsUndoneTag(t *testing.T) {
	s := newSetup(t)
	s.r.release("v0.2.0", program("v0.2.0", 0))
	if res, err := s.run(false); err != nil || !res.Installed {
		t.Fatalf("Run = %+v, %v", res, err)
	}
	if err := Undo(s.dest, s.statePath, "v0.2.0"); err != nil {
		t.Fatal(err)
	}
	if got := LoadState(s.statePath).Announce; got != "" {
		t.Errorf("the undone release is still to be announced: %q", got)
	}
	if got := output(t, s.dest, "version"); got != "v0.1.0" {
		t.Fatalf("installed build says %q after Undo", got)
	}

	s.log.Reset()
	res, err := s.run(false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Installed || res.Note == "" || s.log.Len() != 0 {
		t.Fatalf("the undone tag was installed again: %+v\n%s", res, s.log)
	}
	if got := output(t, s.dest, "version"); got != "v0.1.0" {
		t.Fatalf("installed build says %q", got)
	}

	s.r.release("v0.3.0", program("v0.3.0", 0))
	if res, err := s.run(false); err != nil || res.To != "v0.3.0" || !res.Installed {
		t.Fatalf("a newer release should install: %+v, %v", res, err)
	}
}

func TestUndoIsBusyWhileAnUpdateRuns(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "inout")
	newBin := filepath.Join(t.TempDir(), "inout")
	writeBin(t, dest, "old")
	writeBin(t, newBin, "new")
	if err := Install(newBin, dest); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(t.TempDir(), "update.json")
	unlock, err := lock(filepath.Join(filepath.Dir(statePath), "update.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Undo(dest, statePath, "v0.2.0"); !errors.Is(err, ErrBusy) {
		t.Fatalf("Undo = %v, want ErrBusy", err)
	}
	if got := read(t, dest); got != "new" {
		t.Fatalf("dest = %q, Undo changed it while busy", got)
	}
	unlock()
	if err := Undo(dest, statePath, "v0.2.0"); err != nil {
		t.Fatal(err)
	}
}
