package holder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnterReal(t *testing.T) {
	was, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(was)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, other := filepath.Join(base, "site"), filepath.Join(base, "other")
	for _, d := range []string{filepath.Join(dir, "web"), filepath.Join(other, "web")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	web := filepath.Join(dir, "web")
	if err := enterReal(web); err != nil {
		t.Errorf("the folder itself: %v", err)
	}
	if err := os.Rename(dir, dir+"-was"); err != nil {
		t.Fatal(err)
	}
	if enterReal(web) == nil {
		t.Error("one that's gone is let through")
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if enterReal(web) == nil {
		t.Error("one reached through a link is let through")
	}
}

// The path is looked up once, so swapping it back and forth gets nothing in.
func TestEnterRealUnderSwapping(t *testing.T) {
	was, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(was)
	base, err := RealPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, aside, other := filepath.Join(base, "site"), filepath.Join(base, "aside"), filepath.Join(base, "other")
	for _, d := range []string{filepath.Join(dir, "web"), filepath.Join(other, "web")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bad, err := os.Stat(filepath.Join(other, "web"))
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan bool), make(chan bool)
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			os.Rename(dir, aside)
			os.Symlink(other, dir)
			os.Remove(dir)
			os.Rename(aside, dir)
		}
	}()
	in := 0
	for late := time.Now().Add(2 * time.Second); time.Now().Before(late); {
		if enterReal(filepath.Join(dir, "web")) != nil {
			continue
		}
		in++
		if at, err := os.Stat("."); err == nil && os.SameFile(at, bad) {
			t.Error("it went into the other folder")
			break
		}
	}
	close(stop)
	<-done
	t.Logf("in %d times", in)
}
