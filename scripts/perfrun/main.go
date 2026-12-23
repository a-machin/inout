// Command perfrun is scripts/perf: it times an inout binary in a throwaway
// InOut and prints the figures.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/testprocs"
)

func main() {
	// Its folder, and a second process that stops all that was started from
	// it and removes it once this one ends, however it ends.
	guard := testprocs.Guard()
	guard.Exit(do(guard.Dir, os.Args[1:]))
}

func do(dir string, args []string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "perf:", err)
		return 1
	}
	if len(args) == 3 && args[0] == "compare" {
		a, err := readReport(args[1])
		if err != nil {
			return fail(err)
		}
		b, err := readReport(args[2])
		if err != nil {
			return fail(err)
		}
		compare(os.Stdout, a, b)
		return 0
	}
	fs := flag.NewFlagSet("perf", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: scripts/perf [flags] <inout binary>\n       scripts/perf compare <before.json> <after.json>")
		fs.PrintDefaults()
	}
	sizes := fs.String("tabs", "10,50,100", "how many tabs, one throwaway InOut for each")
	file := fs.String("json", "", "where the JSON goes (default bin/perf-<build>-<time>.json)")
	keys := fs.Int("keys", 60, "how many keys are timed, in each state")
	steps := fs.Int("steps", 30, "how many of everything else")
	secs := fs.Int("secs", 30, "how long the processor is measured, in each state")
	anyway := fs.Bool("anyway", false, "measure even while a full test run is going")
	standin := fs.String("standin", "", "the stand-in for Claude, which scripts/perf builds")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *standin == "" {
		fs.Usage()
		return 2
	}
	if what := fullRun("/tmp/inout-tests-queue"); what != "" {
		if !*anyway {
			return fail(fmt.Errorf("a full test run is going (%s), so the figures would be about that. Wait for it, or give -anyway", what))
		}
		fmt.Fprintf(os.Stderr, "A full test run is going (%s): don't compare these figures with others.\n", what)
	}
	bin, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	build, err := exec.Command(bin, "version").Output()
	if err != nil {
		return fail(fmt.Errorf("%s version: %w", bin, err))
	}
	var tabs []int
	most := 0
	for s := range strings.SplitSeq(*sizes, ",") {
		n, err := strconv.Atoi(s)
		if err != nil || n < 10 || n > 900 {
			return fail(fmt.Errorf("-tabs %s: each is a number from 10 to 900", *sizes))
		}
		tabs = append(tabs, n)
		most = max(most, n)
	}

	start := time.Now()
	rep := report{Build: strings.TrimSpace(string(build)), At: start.Format("2006-01-02 15:04"), Before: machineNow()}
	say := func(f string, a ...any) {
		fmt.Fprintf(os.Stderr, "%4.0fs  %s\n", time.Since(start).Seconds(), fmt.Sprintf(f, a...))
	}
	say("build %s, %v. With %d tabs it takes about %d MB while it runs.", rep.Build, rep.Before, most, 150+most*mbATab)
	r := &run{keys: *keys, steps: *steps, secs: time.Duration(*secs) * time.Second, say: say}
	for i, n := range tabs {
		w, err := newWorld(filepath.Join(dir, "w"+strconv.Itoa(i)), bin, *standin)
		if err == nil {
			err = r.all(w, n)
			for _, e := range w.errs {
				say("a stand-in: %s", e)
			}
			if err != nil {
				log, _ := os.ReadFile(filepath.Join(w.dir, "s/server.log"))
				say("the server's log ends:\n%s", log[max(0, len(log)-2000):])
			}
			w.end()
		}
		if err != nil {
			rep.Failed = fmt.Sprintf("%d tabs: %v", n, err)
			break
		}
	}
	rep.After, rep.Took, rep.PeakMB, rep.Results = machineNow(), time.Since(start).Seconds(), float64(r.peakKB)/1024, r.results
	rep.table(os.Stdout)
	if *file == "" {
		*file = filepath.Join("bin", fmt.Sprintf("perf-%s-%s.json", rep.Build, start.Format("0102-1504")))
	}
	if err := os.MkdirAll(filepath.Dir(*file), 0o755); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(*file, toJSON(rep), 0o644); err != nil {
		return fail(err)
	}
	fmt.Println("\nSaved to", *file)
	if rep.Failed != "" {
		return 1
	}
	return 0
}

// mbATab is about what a tab adds: its holder and its stand-in.
const mbATab = 16
