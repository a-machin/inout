package term

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/shellmarks"
	uv "github.com/charmbracelet/ultraviolet"
)

const (
	saysWorking = `printf '\033]7501;state=working\033\\'`
	saysDone    = `printf '\033]7501;state=done\033\\'`
	saysIdle    = `printf '\033]7501;state=idle\033\\'`
	asksSupport = `printf '\033]7501;?\033\\'`
)

func waitState(t *testing.T, tm *Term, want progstatus.State) Signal {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := tm.Signal()
		if s.Status.State == want {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("the state is %q, want %q", s.Status.State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSignalIsRead(t *testing.T) {
	socket := startHolder(t, 80, 24, "sh", "-c", saysWorking+`; `+saysDone+`; `+saysIdle+`; exec cat`)
	tm := attachAs(t, socket, true)
	s := waitState(t, tm, progstatus.Idle)
	if s.Status.From.Replayed || s.Seq == 0 {
		t.Errorf("a program just started: %+v", s)
	}
	// All three may come in one read, but the turn that finished isn't lost.
	if ends := tm.TurnEnds(); !slices.Equal(ends, []progstatus.End{progstatus.Finished}) {
		t.Errorf("turns ended: %q", ends)
	}
	if ends := tm.TurnEnds(); len(ends) != 0 {
		t.Errorf("told of again: %q", ends)
	}
}

func TestSavedSignalIsReplayed(t *testing.T) {
	socket := startHolder(t, 80, 24, "sh", "-c", saysWorking+`; `+saysDone+`; echo READY; exec cat`)
	waitPrinted(t, socket, "READY")
	tm := attachAs(t, socket, false)
	if s := waitState(t, tm, progstatus.Done); !s.Status.From.Replayed {
		t.Errorf("saved output isn't marked: %+v", s)
	}
	if ends := tm.TurnEnds(); len(ends) != 0 {
		t.Errorf("a turn ended in saved output: %q", ends)
	}
}

// A shell's prompt, a full reset and the server each say that what was
// running has gone.
func TestSignalIsCleared(t *testing.T) {
	for name, clear := range map[string]string{
		"a prompt": `printf '\033]133;A\033\\'`,
		"a reset":  `printf '\033c'`,
	} {
		t.Run(name, func(t *testing.T) {
			socket := startHolder(t, 80, 24, "sh", "-c", `read x; `+saysWorking+`; read x; `+clear+`; exec cat`)
			tm := attachAs(t, socket, true)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
			waitState(t, tm, progstatus.Working)
			tm.SendKey(uv.Key{Code: uv.KeyEnter})
			waitState(t, tm, progstatus.Unknown)
		})
	}
	socket := startHolder(t, 80, 24, "sh", "-c", saysWorking+`; exec cat`)
	tm := attachAs(t, socket, true)
	was := waitState(t, tm, progstatus.Working)
	tm.SignalExit(was.Seq - 1)
	waitState(t, tm, progstatus.Working)
	tm.SignalExit(was.Seq)
	if s := tm.Signal(); s.Status.State != progstatus.Unknown || s.Seq == was.Seq {
		t.Errorf("after its program went: %+v", s)
	}

	socket = startHolder(t, 80, 24, "sh", "-c", saysDone+`; exec cat`)
	tm = attachAs(t, socket, true)
	tm.SignalExit(waitState(t, tm, progstatus.Done).Seq)
	if s := tm.Signal(); s.Status.State != progstatus.Done {
		t.Errorf("what was done is gone: %+v", s)
	}
	tm.SignalForget()
	if s := tm.Signal(); s.Status.State != progstatus.Unknown {
		t.Errorf("once forgotten: %+v", s)
	}
}

// Whether the question is answered is the server's to say, which it may do
// after the question has come.
func TestSupportQuestionWaitsToBeAllowed(t *testing.T) {
	answered := func(got string) bool { return strings.Contains(got, "\x1b]7501;?:states=") }

	socket, received := asker(t, asksSupport+`; echo READY`)
	tm := attachAs(t, socket, true)
	waitFor(t, tm, busy, "the question", screenHas(tm, "READY"))
	time.Sleep(100 * time.Millisecond)
	if got := received(); answered(got) {
		t.Fatalf("answered before it was allowed: %q", got)
	}
	tm.AnswerSignal(true)
	deadline := time.Now().Add(10 * time.Second)
	for !answered(received()) {
		if time.Now().After(deadline) {
			t.Fatalf("never answered: %q", received())
		}
		time.Sleep(5 * time.Millisecond)
	}

	socket, received = asker(t, asksSupport+`; echo READY`)
	tm = attachAs(t, socket, true)
	tm.AnswerSignal(false)
	waitFor(t, tm, busy, "the question", screenHas(tm, "READY"))
	time.Sleep(100 * time.Millisecond)
	tm.AnswerSignal(true) // the question was turned down, not kept
	time.Sleep(100 * time.Millisecond)
	if got := received(); answered(got) {
		t.Errorf("a Claude was answered: %q", got)
	}
}

// A shell's own marks are read, in saved output too, and are no part of the
// text. Another shell's, as over SSH, are ignored.
func TestShellMarksAreRead(t *testing.T) {
	const marks = `printf 'a\033]133;C;inout=1700000000000;npm test\007b\033]133;D;1;inout=1700000000000;4200\007c\033]133;C;cmdline=ls\007\033]133;D;0\007d\n'`
	want := shellmarks.Run{Words: "npm test", Started: 1700000000000, Ended: true, Exit: 1, Took: 4200}
	socket := startHolder(t, 80, 24, "sh", "-c", marks+`; echo READY; exec cat`)
	waitPrinted(t, socket, "READY")
	for _, justStarted := range []bool{true, false} {
		tm := attachAs(t, socket, justStarted)
		deadline := time.Now().Add(10 * time.Second)
		for !strings.Contains(strings.Join(tm.SolidLines(), "\n"), "READY") {
			if time.Now().After(deadline) {
				t.Fatal("READY never showed")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if run, seq := tm.ShellRun(); run != want || seq != 2 {
			t.Errorf("%+v after %d marks, want %+v after 2", run, seq, want)
		}
		if first := strings.TrimRight(tm.SolidLines()[0], " "); first != "abcd" {
			t.Errorf("the text is %q", first)
		}
	}
}
