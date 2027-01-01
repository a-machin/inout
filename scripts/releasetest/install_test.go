package releasetest

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// installed is install.sh run in a home of its own against a made-up release,
// whose inout is a script that writes down what it's asked.
type installed struct {
	t      *testing.T
	home   string
	files  map[string][]byte // by path under the releases' address
	cutOff bool
	url    string
}

func newInstall(t *testing.T) *installed {
	t.Helper()
	in := &installed{t: t, home: t.TempDir(), files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := in.files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		if in.cutOff && strings.HasSuffix(r.URL.Path, ".gz") {
			w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	in.url = srv.URL
	in.release("v0.1.0")
	return in
}

// release makes tag the newest.
func (in *installed) release(tag string) {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	fmt.Fprintf(w, "#!/bin/sh\n[ \"$1\" = version ] && { echo %s; exit; }\necho \"%s $*\" >>\"$HOME/asked\"\n", tag, tag)
	w.Close()
	var sums strings.Builder
	for _, kind := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		name := "inout-" + tag + "-" + kind + ".gz"
		in.files["download/"+tag+"/"+name] = z.Bytes()
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(z.Bytes()), name)
	}
	in.files["latest/download/checksums.txt"] = []byte(sums.String())
}

// run pipes script to sh, as the install line does, with no terminal.
func (in *installed) run(script []byte) (string, error) {
	in.t.Helper()
	cmd := exec.Command("sh")
	cmd.Stdin = bytes.NewReader(script)
	cmd.Dir = in.home
	cmd.Env = []string{"HOME=" + in.home, "PATH=" + os.Getenv("PATH"), "INOUT_RELEASES=" + in.url}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (in *installed) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(in.home, name))
	return string(b)
}

func installScript(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestInstall(t *testing.T) {
	in, script := newInstall(t), installScript(t)
	out, err := in.run(script)
	if err != nil || in.read("asked") != "v0.1.0 restart\nv0.1.0 setup\n" {
		t.Fatalf("%v, asked %q\n%s", err, in.read("asked"), out)
	}
	// Run again once there's a newer one, it moves to that and keeps the old.
	in.release("v0.1.1")
	if out, err = in.run(script); err != nil || !strings.Contains(in.read(".local/bin/inout"), "v0.1.1") || !strings.Contains(in.read(".local/bin/inout.old"), "v0.1.0") {
		t.Errorf("again: %v\n%s", err, out)
	}
	if left, _ := os.ReadDir(filepath.Join(in.home, ".local/bin")); len(left) != 2 {
		t.Errorf("left behind: %v", left)
	}
}

// Whatever goes wrong, what was there stays and nothing is left behind.
func TestInstallThatGoesWrong(t *testing.T) {
	file := "download/v0.1.1/inout-v0.1.1-" + runtime.GOOS + "-" + runtime.GOARCH + ".gz"
	for name, c := range map[string]struct {
		do   func(in *installed)
		says string
	}{
		"a wrong checksum": {func(in *installed) {
			in.files[file] = in.files["download/v0.1.0/"+strings.ReplaceAll(filepath.Base(file), "v0.1.1", "v0.1.0")]
		}, "its checksum is wrong"},
		"cut off":    {func(in *installed) { in.cutOff = true }, "didn't finish"},
		"no network": {func(in *installed) { in.url = "http://127.0.0.1:1" }, "Couldn't find InOut's newest release"},
		"no release": {func(in *installed) { clear(in.files) }, "Couldn't find InOut's newest release"},
		"none for this": {func(in *installed) {
			in.files["latest/download/checksums.txt"] = []byte("<html>sign in to the wifi</html>")
		}, "has no build for"},
		"own build": {func(in *installed) {
			os.WriteFile(filepath.Join(in.home, ".local/bin/inout"), []byte("#!/bin/sh\necho abc1234-dirty\n"), 0o755)
		}, "There's no terminal to ask on"},
	} {
		t.Run(name, func(t *testing.T) {
			in, script := newInstall(t), installScript(t)
			if out, err := in.run(script); err != nil {
				t.Fatalf("the first: %v\n%s", err, out)
			}
			in.release("v0.1.1")
			c.do(in)
			before := in.read(".local/bin/inout")
			out, err := in.run(script)
			if err == nil || !strings.Contains(out, c.says) {
				t.Errorf("%v\n%s", err, out)
			}
			if in.read(".local/bin/inout") != before {
				t.Error("what was there has changed")
			}
			if left, _ := os.ReadDir(filepath.Join(in.home, ".local/bin")); len(left) != 1 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// The script cut off anywhere runs nothing: everything is in a function that
// its last line calls.
func TestInstallScriptCutOff(t *testing.T) {
	script := installScript(t)
	last := bytes.LastIndex(script, []byte("main \"$@\""))
	for at := 0; at <= last; at += 97 {
		in := newInstall(t)
		in.run(script[:at])
		if left, _ := os.ReadDir(in.home); len(left) != 0 {
			t.Fatalf("cut off at %d it left %v", at, left)
		}
	}
	in := newInstall(t)
	in.run(script[:last])
	if left, _ := os.ReadDir(in.home); len(left) != 0 {
		t.Errorf("without its last line it left %v", left)
	}
}
