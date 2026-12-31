package testqueue

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// goCache is a folder like Go's build cache, in the script's own folder.
func (s *script) goCache(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(s.dir, "cache")
	for i := range 256 {
		if err := os.MkdirAll(filepath.Join(dir, fmt.Sprintf("%02x", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s.file(t, "cache/README", 0, "This directory holds cached build artifacts from the Go build system.\n")
	s.file(t, "cache/trim.txt", 0, "1")
	return dir
}

// file writes a file that was last used that long ago.
func (s *script) file(t *testing.T, name string, ago time.Duration, text string) string {
	t.Helper()
	path, at := filepath.Join(s.dir, name), time.Now().Add(-ago)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

// goSays makes the script's go give cache as its build cache.
func (s *script) goSays(t *testing.T, cache string) {
	t.Helper()
	goes := "#!/bin/sh\nif [ \"$1 $2\" = 'env GOCACHE' ]; then echo '" + cache + "'; exit; fi\necho \"go $*\"\nexit 7\n"
	if err := os.WriteFile(filepath.Join(s.dir, "go"), []byte(goes), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (s *script) trim(t *testing.T, args ...string) (string, int) {
	t.Helper()
	if _, err := os.ReadFile("../trim-cache"); err != nil { // as in newScript
		t.Fatal(err)
	}
	cmd := exec.Command("../trim-cache", args...)
	cmd.Env = append(s.env[:len(s.env):len(s.env)], "INOUT_TRIM_HOLDS=", "INOUT_TEST_BUILDS="+s.dir+"/builds", "HOME="+s.dir+"/home")
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

const old = 26 * time.Hour

func entry(folder, kind string) string {
	return folder + "/" + folder + strings.Repeat("0a", 31) + "-" + kind
}

func newTrim(t *testing.T) *script {
	t.Helper()
	needsLock(t)
	s := newScript(t)
	if err := os.Mkdir(filepath.Join(s.dir, "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.goSays(t, s.goCache(t))
	return s
}

func TestTrimDeletesOnlyGosOldFiles(t *testing.T) {
	s := newTrim(t)
	gone := []string{
		s.file(t, "cache/"+entry("00", "a"), old, "x"),
		s.file(t, "cache/"+entry("ff", "d"), old, "x"),
	}
	kept := []string{
		s.file(t, "cache/"+entry("00", "d"), 24*time.Hour, "x"), // Go's marks can be an hour out
		s.file(t, "cache/00/notes-a", old, "x"),
		s.file(t, "cache/01/"+filepath.Base(entry("02", "a")), old, "x"), // not where Go puts it
		s.file(t, "cache/03/more/"+filepath.Base(entry("03", "a")), old, "x"),
		s.file(t, "cache/fuzz/"+filepath.Base(entry("04", "a")), old, "x"),
		s.file(t, "outside/"+filepath.Base(entry("05", "a")), old, "x"),
		s.file(t, "cache/README", old, "This directory holds cached build artifacts from the Go build system.\n"),
	}
	// A folder of the cache that leads out of it, and a file that does.
	if err := os.Remove(s.dir + "/cache/05"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.dir+"/outside", s.dir+"/cache/05"); err != nil {
		t.Fatal(err)
	}
	link := s.dir + "/cache/" + entry("06", "a")
	if err := os.Symlink(kept[5], link); err != nil {
		t.Fatal(err)
	}

	out, code := s.trim(t, "24")
	if code != 0 || !strings.Contains(out, "2 files") {
		t.Errorf("exit %d: %s", code, out)
	}
	for _, f := range gone {
		if there(f) {
			t.Errorf("%s is still there", f)
		}
	}
	for _, f := range append(kept, link) {
		if !there(f) {
			t.Errorf("%s was deleted", f)
		}
	}
}

func TestTrimRefusesWhatIsntAGoCache(t *testing.T) {
	for name, set := range map[string]func(s *script) string{
		"nothing":                 func(*script) string { return "" },
		"off":                     func(*script) string { return "off" },
		"a relative folder":       func(*script) string { return "cache" },
		"no such folder":          func(s *script) string { return s.dir + "/none" },
		"no README":               func(s *script) string { s.remove("cache/README"); return s.dir + "/cache" },
		"no trim.txt":             func(s *script) string { s.remove("cache/trim.txt"); return s.dir + "/cache" },
		"not all of its folders":  func(s *script) string { s.remove("cache/ff"); return s.dir + "/cache" },
		"home":                    func(s *script) string { return s.dir + "/home" },
		"the folder home is in":   func(s *script) string { return s.dir },
		"a link to home":          func(s *script) string { os.Symlink(s.dir+"/home", s.dir+"/link"); return s.dir + "/link" },
		"the root of the machine": func(*script) string { return "/" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newTrim(t)
			f := s.file(t, "cache/"+entry("00", "a"), old, "x")
			// Home and what it's in look like a cache too, so only where they are stops it.
			for _, dir := range []string{"home", "."} {
				for _, d := range []string{"00", "7f", "ff"} {
					os.MkdirAll(filepath.Join(s.dir, dir, d), 0o700)
				}
				s.file(t, dir+"/README", 0, "This directory holds cached build artifacts from the Go build system.\n")
				s.file(t, dir+"/trim.txt", 0, "1")
			}
			more := []string{s.file(t, "home/"+entry("00", "a"), old, "x"), s.file(t, entry("00", "a"), old, "x")}
			s.goSays(t, set(s))
			if out, code := s.trim(t, "24"); code != 1 || !strings.Contains(out, "isn't trimmed") {
				t.Errorf("exit %d: %s", code, out)
			}
			for _, f := range append(more, f) {
				if !there(f) {
					t.Errorf("%s was deleted", f)
				}
			}
		})
	}
}

func TestTrimNeedsHours(t *testing.T) {
	s := newTrim(t)
	for _, args := range [][]string{nil, {"0"}, {"-1"}, {"day"}, {"-wait"}, {""}} {
		if out, code := s.trim(t, args...); code != 2 {
			t.Errorf("%q: exit %d: %s", args, code, out)
		}
	}
}

func TestTrimLeavesAMacThatIsBuilding(t *testing.T) {
	s := newTrim(t)
	f := s.file(t, "cache/"+entry("00", "a"), old, "x")
	still := func(what string) {
		t.Helper()
		if out, code := s.trim(t, "24"); code != 75 || !there(f) {
			t.Errorf("%s: exit %d, still there %v: %s", what, code, there(f), out)
		}
	}

	for _, name := range []string{"full", "server", "small.1", "small.2", "timing"} {
		lock, err := os.Create(filepath.Join(s.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		still(name + " held")
		lock.Close()
	}
	s.file(t, fmt.Sprintf("queue/%d", os.Getpid()), 0, "1|lock|waiting|a run|12:00")
	still("a run in the queue")
	s.remove(fmt.Sprintf("queue/%d", os.Getpid()))
	s.file(t, "builds", 0, "go build")
	still("a build by hand")

	// Told to wait, it goes once the build has ended.
	time.AfterFunc(time.Second, func() { s.remove("builds") })
	if out, code := s.trim(t, "-wait", "24"); code != 0 || there(f) {
		t.Errorf("after the build: exit %d, still there %v: %s", code, there(f), out)
	}
}

// A build started once it's under way has it stop until that has ended.
func TestTrimStopsWhileABuildGoes(t *testing.T) {
	s := newTrim(t)
	first, second := s.file(t, "cache/"+entry("00", "a"), old, "x"), s.file(t, "cache/"+entry("01", "a"), old, "x")
	real, err := exec.LookPath("find")
	if err != nil {
		t.Fatal(err)
	}
	finds := "#!/bin/sh\n[ -e " + s.dir + "/began ] || { touch " + s.dir + "/began; echo go build >" + s.dir + "/builds; }\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(s.dir, "find"), []byte(finds), 0o700); err != nil {
		t.Fatal(err)
	}
	left := make(chan bool, 1)
	time.AfterFunc(3*time.Second, func() { left <- there(second); s.remove("builds") })
	out, code := s.trim(t, "24")
	if code != 0 || there(first) || there(second) {
		t.Errorf("exit %d, still there %v %v: %s", code, there(first), there(second), out)
	}
	if !<-left {
		t.Error("it went on deleting while a build went")
	}
}

func (s *script) trims() []string {
	return []string{"INOUT_TEST_BUILDS=" + s.dir + "/builds", "INOUT_TEST_TRIMMED=" + s.dir + "/trimmed", "INOUT_TRIM_HOLDS=", "HOME=" + s.dir + "/home", "INOUT_TEST_TRIM="}
}

func TestScriptTrimsTwiceADay(t *testing.T) {
	s := newTrim(t)
	f := s.file(t, "cache/"+entry("00", "a"), old, "x")
	env := s.trims()
	if r := s.start(t, append(env, "INOUT_TEST_TRIM=off")...); r.code() != 7 || !there(f) {
		t.Fatal("it trimmed while it's off")
	}
	r := s.start(t, env...)
	if code := r.code(); code != 7 || there(f) || !r.said("1 files") || !r.said("go test") {
		b, _ := os.ReadFile(r.out)
		t.Fatalf("exit %d, still there %v:\n%s", code, there(f), b)
	}
	f = s.file(t, "cache/"+entry("00", "a"), old, "x")
	if r := s.start(t, env...); r.code() != 7 || !there(f) {
		t.Error("it trimmed again at once")
	}
	ago := func(d time.Duration) {
		t.Helper()
		at := time.Now().Add(-d)
		if err := os.Chtimes(filepath.Join(s.dir, "trimmed"), at, at); err != nil {
			t.Fatal(err)
		}
	}
	ago(11 * time.Hour)
	if r := s.start(t, env...); r.code() != 7 || !there(f) {
		t.Error("it trimmed again after 11 hours")
	}
	ago(13 * time.Hour)
	f = s.file(t, "cache/"+entry("00", "a"), 14*time.Hour, "x")
	used := s.file(t, "cache/"+entry("00", "d"), 11*time.Hour, "x")
	if r := s.start(t, env...); r.code() != 7 || there(f) || !there(used) {
		t.Errorf("after 13 hours, one unused for 14 is still there: %v, and one used 11 hours ago: %v", there(f), there(used))
	}
}

// Something is nearly always going on a busy computer, so a full run waits for
// that to end, with what asks after it waiting for the trim.
func TestAFullRunTrimsBesideOthers(t *testing.T) {
	s := newTrim(t)
	f := s.file(t, "cache/"+entry("00", "a"), old, "x")
	holds := "#!/bin/sh\nif [ \"$1 $2\" = 'env GOCACHE' ]; then echo '" + s.dir + "/cache'; exit; fi\necho \"go $*\"\nwhile [ -e " + s.dir + "/hold ]; do sleep 0.05; done\nexit 7\n"
	if err := os.WriteFile(filepath.Join(s.dir, "go"), []byte(holds), 0o700); err != nil {
		t.Fatal(err)
	}
	s.touch(t, "hold")
	env := s.trims()
	small := s.start(t)
	small.wait(t, "go test")
	full := s.startOf(t, nil, env...)
	full.wait(t, "cleared of old files twice a day")
	time.Sleep(3 * time.Second)
	if !there(f) || full.said("go test") {
		t.Fatal("it didn't wait for the run beside it")
	}
	s.remove("hold")
	small.code()
	full.wait(t, "Deleted")
	full.wait(t, "go test")
	if there(f) {
		t.Error("the old file is still there")
	}
	full.code()
	if !there(filepath.Join(s.dir, "trimmed")) {
		t.Error("it isn't noted as done")
	}
}
