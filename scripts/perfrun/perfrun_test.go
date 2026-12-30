package main

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Only the throwaway's own programs count, not another InOut's, nor one that
// has the folder among its arguments.
func TestPartOf(t *testing.T) {
	for command, want := range map[string]string{
		"/tmp/io1/w0/b/inout":                                      "window",
		"/private/tmp/io1/w0/b/inout server":                       "server",
		"/tmp/io1/w0/b/inout hold --id ab --cwd /x -- claude":      "holders",
		"/tmp/io1/w0/s/bin/inout-hold-0a1b hold --id ab -- claude": "holders",
		"/tmp/io1/w0/b/inout builtin notes":                        "plugin notes",
		"/tmp/io1/w0/b/claude --session-id q -- perf:1":            "stand-ins",
		"/Users/x/.local/bin/inout server":                         "",
		"/tmp/io1/w00/b/inout server":                              "",
		"tail -f /tmp/io1/w0/s/server.log":                         "",
		"/Users/x/bin/claude -- look in /tmp/io1/w0/b/inout first": "",
	} {
		if got := partOf(strings.Fields(command), "/tmp/io1/w0"); got != want {
			t.Errorf("%s is %q, want %q", command, got, want)
		}
	}
}

// usage agrees with what this process knows of itself.
func TestUsageIsThisProcesss(t *testing.T) {
	for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); {
	}
	got, ok := usage(os.Getpid())
	var own syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &own)
	want := time.Duration(own.Utime.Nano() + own.Stime.Nano())
	if !ok || (got.cpu-want).Abs() > 50*time.Millisecond {
		t.Errorf("usage gave %+v, %v; it has used %v", got, ok, want)
	}
	if got.kb < 1000 || got.kb > 1000000 {
		t.Errorf("its memory is %d KB", got.kb)
	}
}

func TestResultIsMiddleAndNineteenInTwenty(t *testing.T) {
	var took []float64
	for i := 100; i > 0; i-- {
		took = append(took, float64(i))
	}
	if r := newResult(10, "quiet", "x", "ms", took); r.P50 != 50.5 || r.P95 != 96 || r.N != 100 {
		t.Errorf("got %+v", r)
	}
	if r := newResult(10, "start", "x", "ms", []float64{9, 1}); r.P50 != 5 || r.P95 != 9 {
		t.Errorf("two goes gave %+v", r)
	}
	if r := newResult(10, "quiet", "x", "MB", []float64{3}); r.P50 != 3 || r.P95 != 0 {
		t.Errorf("one figure gave %+v", r)
	}
}

// A drawing's start can be cut in two by the read; it still counts once.
func TestEndingInCountsASequenceCutInTwo(t *testing.T) {
	all := "ab" + drawStart + "cd" + drawStart
	for cut := range len(all) {
		n := endingIn(nil, []byte(all[:cut]), drawStart) + endingIn([]byte(all[:cut]), []byte(all[cut:]), drawStart)
		if n != 2 {
			t.Errorf("cut at %d: counted %d", cut, n)
		}
	}
}

func TestRelayPassesAndCounts(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rl")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	server, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	const sent = `{"type":"tabs","tabs":[{"id":"a"}]}` + "\n" + `{"type":"screen","tab":"a"}` + "\n" + `{"type":"tabs"}` + "\n"
	heard := make(chan string, 1)
	go func() {
		c, err := server.Accept()
		if err != nil {
			return
		}
		line, _ := bufio.NewReader(c).ReadString('\n')
		heard <- line
		c.Write([]byte(sent))
		c.Close()
	}()
	r, err := newRelay(filepath.Join(dir, "r"), filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.ln.Close()
	c, err := net.Dial("unix", filepath.Join(dir, "r"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	c.Write([]byte("hello\n"))
	if got := <-heard; got != "hello\n" {
		t.Errorf("the server heard %q", got)
	}
	var got strings.Builder
	in := bufio.NewScanner(c)
	for in.Scan() {
		got.WriteString(in.Text() + "\n")
	}
	if got.String() != sent {
		t.Errorf("the window got %q", got.String())
	}
	counts := r.take()
	if counts["tabs"] != (passed{2, 36 + 16}) || counts["screen"].count != 1 {
		t.Errorf("counted %v", counts)
	}
	if len(r.take()) != 0 {
		t.Error("take didn't start again from nothing")
	}
}

func TestFullRunIsOneRunningNow(t *testing.T) {
	dir := t.TempDir()
	put := func(pid int, text string) {
		os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)), []byte(text+"\n"), 0o600)
	}
	if got := fullRun(dir); got != "" {
		t.Errorf("an empty queue gave %q", got)
	}
	put(os.Getpid(), "1|/tmp/inout-server-tests.lock|running|x in y|19:00")
	put(999999, "1|/tmp/inout-full-tests.lock|running|gone in y|19:00")
	if got := fullRun(dir); got != "" {
		t.Errorf("a server run and one that has gone gave %q", got)
	}
	put(os.Getpid(), "1|/tmp/inout-full-tests.lock|running|x in y|19:00")
	if got := fullRun(dir); got != "x in y, since 19:00" {
		t.Errorf("got %q", got)
	}
}

func TestCompareMatchesFiguresWhateverTheCountInTheName(t *testing.T) {
	a := report{Results: []result{{Tabs: 10, State: "quiet", What: "11 holders: memory", Unit: "MB", P50: 100}}}
	b := report{Results: []result{{Tabs: 10, State: "quiet", What: "12 holders: memory", Unit: "MB", P50: 50}}}
	var out strings.Builder
	compare(&out, a, b)
	if !strings.Contains(out.String(), "quiet: holders: memory, MB") || !strings.Contains(out.String(), "-50%") {
		t.Errorf("got\n%s", out.String())
	}
}

// A figure only one size has, or one taken late, is still under its state's
// one heading.
func TestTableHasEachStateOnce(t *testing.T) {
	r := report{Results: []result{
		{Tabs: 10, State: "start", What: "window", Unit: "ms", P50: 1},
		{Tabs: 10, State: "quiet", What: "server", Unit: "MB", P50: 2},
		{Tabs: 10, State: "start", What: "reboot", Unit: "ms", P50: 3},
		{Tabs: 50, State: "quiet", What: "commands", Unit: "MB", P50: 4},
	}}
	var out strings.Builder
	r.table(&out)
	if strings.Count(out.String(), "START") != 1 || strings.Count(out.String(), "QUIET") != 1 {
		t.Errorf("got\n%s", out.String())
	}
}

// A drawing's end that comes over three reads is still seen, and what is
// looked for is looked for as each drawing ends, not in half of the next.
func TestWindowLooksAsEachDrawingEnds(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "draws")
	os.WriteFile(script, []byte(`#!/bin/sh
stty raw -echo
printf '\033[?2026h\033[Hone\033[?2026l'
read x
printf '\033[?2026h\033[Htwo\033[?20'; sleep 0.2
printf '26'; sleep 0.2
printf 'l\033[?2026h\033[Hbad'; sleep 5
`), 0o700)
	w, err := openWindow(script, os.Environ(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if err := w.until("one", 10*time.Second, func() bool { return strings.HasPrefix(w.row(0, 0), "one") }); err != nil {
		t.Fatal(err)
	}
	took, err := w.do("\n", func() bool { return strings.HasPrefix(w.row(0, 0), "two") })
	if err != nil {
		t.Fatal(err)
	}
	if took < 400*time.Millisecond {
		t.Errorf("took %v, but the drawing ends 400 ms after it begins", took)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.drawings != 3 {
		t.Errorf("counted %d drawings, want 3", w.drawings)
	}
}
