package machine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestReadSaysSomethingSensible(t *testing.T) {
	r, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if r.Cores < 1 || r.Load < 0 || r.Load > 10000 || r.Total < 1<<28 || r.Free < 0 || r.Free > 100 || r.SwapUsed > r.SwapTotal {
		t.Errorf("%+v", r)
	}
	if !slices.Contains([]string{OK, Warning, Critical}, r.Pressure) {
		t.Errorf("pressure %q", r.Pressure)
	}
}

func TestSwappingIsARate(t *testing.T) {
	at := time.Now()
	a := Reading{At: at, SwappedIn: 1000, SwappedOut: 500}
	b := Reading{At: at.Add(2 * time.Second), SwappedIn: 5000, SwappedOut: 500}
	if in, out := b.Swapping(a); in != 2000 || out != 0 {
		t.Errorf("in %v, out %v", in, out)
	}
	// Nothing to go by: no reading before, or none since.
	if in, out := b.Swapping(Reading{}); in != 0 || out != 0 {
		t.Errorf("from nothing: in %v, out %v", in, out)
	}
	if in, out := a.Swapping(b); in != 0 || out != 0 {
		t.Errorf("backwards: in %v, out %v", in, out)
	}
}

func TestProcessesHasThisOneAndItsMemory(t *testing.T) {
	list, err := Processes()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(p Process) bool { return p.PID == os.Getpid() })
	if i < 0 || list[i].Parent != os.Getppid() || list[i].Name == "" {
		t.Fatalf("this process is %d of %d", i, len(list))
	}
	if n, ok := Memory(os.Getpid()); !ok || n < 1<<20 {
		t.Errorf("its memory is %d, %v", n, ok)
	}
}

func TestTreesCountsEachProcessOnceForTheNearestRoot(t *testing.T) {
	list := []Process{{PID: 1}, {2, 1, "hold"}, {3, 2, "claude"}, {4, 3, "node"}, {5, 1, "hold"}, {6, 5, "zsh"}, {7, 1, "other"}, {8, 9, "a"}, {9, 8, "b"}}
	got := Trees(list, []int{2, 5, 4, 99}, func(pid int) (uint64, bool) { return uint64(pid), pid != 6 })
	if len(got) != 3 || got[2] != 5 || got[4] != 4 || got[5] != 5 {
		t.Errorf("%v", got)
	}
}

func BenchmarkRead(b *testing.B) {
	for b.Loop() {
		Read()
	}
}

func TestAProgramHasTheNameAPersonKnows(t *testing.T) {
	for path, want := range map[string]string{
		"/Applications/Some Browser.app/Contents/MacOS/browser":                        "Some Browser",
		"/Applications/Suite.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper": "Suite",
		"/System/Library/X.xpc/Contents/MacOS/com.apple.Virtualization.VirtualMachine": "a virtual machine",
		"/usr/local/bin/a-program-with-a-long-name":                                    "a-program-with-a-long-name",
		"": "cut short",
	} {
		if got := nameOf(path, "cut short"); got != want {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	me, err := os.Executable()
	if got := (Process{PID: os.Getpid(), Name: "x"}).FullName(); err != nil || got != filepath.Base(me) {
		t.Errorf("this is %q, want %q", got, filepath.Base(me))
	}
}

func TestStartedIsWhenThisProcessWasMade(t *testing.T) {
	at, err := Started()
	if ago := time.Since(at); err != nil || ago <= 0 || ago > time.Hour {
		t.Errorf("made %s ago, %v", ago, err)
	}
	again, _ := Started()
	if d := again.Sub(at).Abs(); d > 50*time.Millisecond {
		t.Errorf("asked twice, it's %s apart", d)
	}
}
