package testprocs

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// splitEnv has this binary run its tests over two workers: "passes", or
// "fails" for TestInAWorker to fail.
const splitEnv = "INOUT_TRY_SPLIT"

const splitTimeout = time.Minute

// Example is here for a split run to run.
func Example() {
	fmt.Println("run")
	// Output: run
}

// TestInAWorker is one of the tests TestSplitRun has split up.
func TestInAWorker(t *testing.T) {
	how := os.Getenv(splitEnv)
	if how == "" {
		t.Skip("TestSplitRun runs this")
	}
	if !run.Worker || filepath.Dir(os.Args[0]) != run.Dir || !strings.HasPrefix(t.TempDir(), run.Dir+"/") {
		t.Errorf("worker %v, in %s, run from %s", run.Worker, run.Dir, os.Args[0])
	}
	if left := flag.Lookup("test.timeout").Value.(flag.Getter).Get().(time.Duration); left <= 0 || left >= splitTimeout {
		t.Errorf("a batch has %v, not what is left of the run's %v", left, splitTimeout)
	}
	if how == "fails" {
		t.Error("as asked")
	}
}

// A split run runs each test once, prints one verdict, and fails if a test
// does.
func TestSplitRun(t *testing.T) {
	if os.Getenv(splitEnv) != "" {
		t.Skip("this is the split run")
	}
	list, err := exec.Command(os.Args[0], "-test.list=^(Test|Example)").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(list))
	slices.Sort(want)
	for _, how := range []string{"passes", "fails"} {
		cmd := exec.Command(os.Args[0], "-test.v", "-test.skip=^TestGuard$", "-test.timeout="+splitTimeout.String())
		cmd.Env = append(os.Environ(), splitEnv+"="+how, workersEnv+"=2")
		b, err := cmd.CombinedOutput()
		out := string(b)
		if (err == nil) != (how == "passes") {
			t.Errorf("%s: %v", how, err)
		}
		var ran []string
		for _, m := range regexp.MustCompile(`(?m)^--- \w+: (\w+) `).FindAllStringSubmatch(out, -1) {
			ran = append(ran, m[1])
		}
		slices.Sort(ran)
		if ran = append(ran, "TestGuard"); !slices.Equal(slices.Sorted(slices.Values(ran)), want) {
			t.Errorf("%s: ran %v, want %v", how, ran, want)
		}
		verdict := map[string]string{"passes": "PASS", "fails": "FAIL"}[how]
		if got := regexp.MustCompile(`(?m)^(PASS|FAIL)$`).FindAllString(out, -1); !slices.Equal(got, []string{verdict}) || !strings.HasSuffix(out, verdict+"\n") {
			t.Errorf("%s: verdicts %v in\n%s", how, got, out)
		}
	}
}
