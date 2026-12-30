package paths

import (
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

// folder is what the variable called name gives, or in in the home folder.
//
// In a test program it panics rather than give the real one, however it was come
// by: a test that forgot to set the variable once added its made-up projects to
// those of the person running it.
func folder(name string, in ...string) string {
	d := os.Getenv(name)
	if d == "" {
		d = filepath.Join(append([]string{home()}, in...)...)
	}
	if inTest() {
		// The account's home, as a test may have a HOME of its own.
		if u, err := user.Current(); err == nil && within(d, filepath.Join(append([]string{u.HomeDir}, in...)...)) {
			panic(fmt.Sprintf("this test would use the real InOut's folder, %s: set %s first, with t.Setenv(%q, t.TempDir())", d, name, name))
		}
	}
	return d
}

// inTest reports whether this is a test program. The flag is there once its
// tests start, the name from before that. The testing package can say too, but
// it would then be in every InOut.
func inTest() bool {
	return flag.Lookup("test.v") != nil || strings.HasSuffix(filepath.Base(os.Args[0]), ".test")
}

// within reports whether folder d is real or in it, links followed.
func within(d, real string) bool {
	rel, err := filepath.Rel(followed(real), followed(d))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// followed is p with its links followed, as far as it's there.
func followed(p string) string {
	p = filepath.Clean(p)
	if to, err := filepath.EvalSymlinks(p); err == nil {
		return to
	}
	if up := filepath.Dir(p); up != p {
		return filepath.Join(followed(up), filepath.Base(p))
	}
	return p
}
