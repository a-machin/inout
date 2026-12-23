package main

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCPUTime(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"0:00.04": 40 * time.Millisecond, "12:03.50": 12*time.Minute + 3500*time.Millisecond,
		"1:02:03.00": time.Hour + 2*time.Minute + 3*time.Second, "2-01:00:00": 49 * time.Hour,
	} {
		if got := cpuTime(in); (got - want).Abs() > time.Millisecond {
			t.Errorf("cpuTime(%q) = %v, want %v", in, got, want)
		}
	}
}

// Only the throwaway's own processes count, not another InOut's.
func TestParsePS(t *testing.T) {
	got := parsePS(`  10 0:01.00 2048 /tmp/io1/w0/b/inout
  11 0:02.00 1024 /private/tmp/io1/w0/b/inout server
  12 0:03.00 100 /tmp/io1/w0/b/inout hold --id ab --cwd /x -- claude
  13 0:00.10 100 /tmp/io1/w0/b/inout builtin notes
  14 0:09.00 100 /Users/x/.local/bin/inout server
  15 0:00.50 300 /tmp/io1/w0/b/claude --session-id q -- perf:1
  16 0:00.50 300 /tmp/io1/w00/b/inout server
  17 0:00.00 1 vim /tmp/io1/w0/b/inout
`, "/tmp/io1/w0")
	want := map[int]string{10: "window", 11: "server", 12: "holders", 13: "plugin notes", 15: "stand-ins"}
	for pid, part := range want {
		if got[pid].part != part {
			t.Errorf("pid %d is %q, want %q", pid, got[pid].part, part)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v", got)
	}
	if got[10].cpu != time.Second || got[10].kb != 2048 {
		t.Errorf("the window used %+v", got[10])
	}
}

func TestResultIsMiddleAndNineteenInTwenty(t *testing.T) {
	var took []float64
	for i := 100; i > 0; i-- {
		took = append(took, float64(i))
	}
	if r := newResult(10, "quiet", "x", "ms", took); r.P50 != 51 || r.P95 != 96 || r.N != 100 {
		t.Errorf("got %+v", r)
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
