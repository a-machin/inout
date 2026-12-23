package testprocs

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// workerEnv is a worker's own folder.
	workerEnv = "INOUT_TEST_WORKER"
	// workersEnv is how many workers a run has, in place of what it asks for.
	workersEnv = "INOUT_TEST_WORKERS"
	// maxBatch is the most tests a worker takes at a time.
	maxBatch = 20
)

// Tests is m.Run over several workers at once, for a package whose tests
// mostly wait for the programs they start: together they need less than one
// processor. A worker is this binary again, given a few tests at a time, with
// a folder of its own in Dir holding what was built there. So call it once
// everything the tests share is built. What each batch prints comes out in
// one piece.
//
// Only a whole run is split: one narrowed with -run, or that measures
// something, is m.Run.
func (r *Run) Tests(m *testing.M, workers int) int {
	flag.Parse()
	if n, err := strconv.Atoi(os.Getenv(workersEnv)); err == nil {
		workers = n
	}
	workers = min(workers, max(runtime.NumCPU()/2, 1))
	args, whole := workerArgs()
	if r.Worker || workers < 2 || !whole {
		return m.Run()
	}
	timeout := flag.Lookup("test.timeout").Value.(flag.Getter).Get().(time.Duration)
	deadline := time.Now().Add(timeout)
	failFast := flag.Lookup("test.failfast").Value.String() == "true"
	lister := exec.Command(os.Args[0], "-test.list=.")
	lister.Env = append(os.Environ(), workerEnv+"="+r.Dir) // so nothing is built again
	list, err := lister.Output()
	if err != nil {
		fmt.Printf("listing the tests: %v\n%s", err, list)
		return 1
	}
	var names []string
	for _, l := range strings.Fields(string(list)) {
		if strings.HasPrefix(l, "Test") || strings.HasPrefix(l, "Example") || strings.HasPrefix(l, "Fuzz") {
			names = append(names, l)
		}
	}
	var dirs []string // before any worker runs: the tests make things in Dir
	for i := range workers {
		dir, err := r.workerDir(i + 1)
		if err != nil {
			fmt.Println(err)
			return 1
		}
		dirs = append(dirs, dir)
	}
	code := 0
	var mu sync.Mutex
	batches := make(chan []string)
	go func() {
		defer close(batches)
		for b := range slices.Chunk(names, min(maxBatch, len(names)/(4*workers)+1)) {
			mu.Lock()
			stop := failFast && code != 0
			mu.Unlock()
			if stop {
				return
			}
			batches <- b
		}
	}()
	var wg sync.WaitGroup
	for _, dir := range dirs {
		wg.Go(func() {
			for b := range batches {
				args := slices.Clone(args)
				if timeout > 0 {
					// What is left of the run's time: a test that hangs is
					// named by its worker before go test stops this process.
					args = append(args, "-test.timeout="+max(time.Until(deadline), time.Millisecond).String())
				}
				out, err := r.batch(dir, args, b)
				mu.Lock()
				os.Stdout.Write(out)
				if err != nil {
					fmt.Printf("a worker's tests ended with: %v\n", err)
					code = 1
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	verdict := "PASS"
	if code != 0 {
		verdict = "FAIL"
	}
	fmt.Println(mark() + verdict)
	return code
}

// workerArgs is this run's flags for a worker, and whether the run is a whole
// one.
func workerArgs() (args []string, whole bool) {
	whole = true
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "test.v", "test.timeout", "test.short", "test.count", "test.skip", "test.failfast", "test.cpu", "test.parallel", "test.shuffle", "test.paniconexit0":
			args = append(args, "-"+f.Name+"="+f.Value.String())
		case "test.testlogfile": // for go's cache, which skips a run without one
		default:
			whole = whole && f.Value.String() == f.DefValue
		}
	})
	return args, whole
}

// workerDir makes worker n's folder, with what is in Dir linked into it: a
// test finds its own holders by the path of the inout they were started from.
func (r *Run) workerDir(n int) (string, error) {
	dir := filepath.Join(r.Dir, "w"+strconv.Itoa(n))
	built, err := os.ReadDir(r.Dir)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	for _, e := range built {
		if e.Type().IsRegular() && e.Name() != filepath.Base(reachedFile("")) {
			if err := os.Link(filepath.Join(r.Dir, e.Name()), filepath.Join(dir, e.Name())); err != nil {
				return "", err
			}
		}
	}
	return dir, os.Symlink(absolute(os.Args[0]), filepath.Join(dir, filepath.Base(os.Args[0])))
}

func absolute(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// batch runs the tests called names in the worker whose folder is dir, and is
// what they printed without the verdict at the end.
func (r *Run) batch(dir string, args, names []string) ([]byte, error) {
	os.Remove(reachedFile(dir)) // the batch before this one has said it
	// Started from Dir, so it goes with the rest if this process does.
	cmd := exec.Command(filepath.Join(dir, filepath.Base(os.Args[0])),
		append(slices.Clone(args), "-test.run=^("+strings.Join(names, "|")+")$")...)
	for _, kv := range os.Environ() {
		cmd.Env = append(cmd.Env, strings.ReplaceAll(kv, r.Dir+"/", dir+"/"))
	}
	cmd.Env = append(cmd.Env, workerEnv+"="+dir)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 10 * time.Second // a program a test left may still hold the output
	err := cmd.Run()
	return withoutVerdict(out.Bytes()), err
}

// mark is what go test -json has a test binary put before its own lines.
func mark() string {
	if flag.Lookup("test.v").Value.String() == "test2json" {
		return "\x16"
	}
	return ""
}

// withoutVerdict is a worker's output without its last PASS or FAIL.
func withoutVerdict(out []byte) []byte {
	trimmed := bytes.TrimRight(out, "\n")
	i := bytes.LastIndexByte(trimmed, '\n') + 1
	if last := string(bytes.TrimPrefix(trimmed[i:], []byte("\x16"))); last == "PASS" || last == "FAIL" {
		return out[:i]
	}
	return out
}
