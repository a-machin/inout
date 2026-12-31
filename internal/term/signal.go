package term

// This file is what the program in the terminal says it's doing, with OSC 7501
// (see internal/progstatus).

import (
	"bytes"
	"io"

	"github.com/charmbracelet/x/vt"

	"github.com/AaronMachin/inout/internal/progstatus"
	"github.com/AaronMachin/inout/internal/shellmarks"
)

// Signal is what the program has said it's doing. Seq goes up each time that
// may have changed, so of two the later one has the higher.
type Signal struct {
	Status progstatus.Status
	Seq    uint64
}

// signal is a Term's, under its mu.
type signal struct {
	tracker progstatus.Tracker
	seq     uint64
	ends    []progstatus.End // turns that have ended, until TurnEnds takes them
	answer  answering
	pending string // the answer to a question asked before answer was settled

	run    shellmarks.Run // the shell's last command, from the marks it prints
	runSeq uint64         // goes up with each of them
	marks  bool           // it has said that it marks them
}

type answering int

const (
	answerUnsettled answering = iota
	answerYes
	answerNo
)

// endsKept is the most turn ends kept for TurnEnds.
const endsKept = 32

func (t *Term) registerSignalHandlers(emu *vt.Emulator) {
	emu.RegisterOscHandler(7501, func(data []byte) bool {
		s := &t.signal
		reply, end := s.tracker.Handle(data, t.replaying.Load())
		if reply != "" {
			switch s.answer {
			case answerYes:
				io.WriteString(emu.InputPipe(), reply)
			case answerUnsettled:
				s.pending = reply
			}
			return true
		}
		if end != progstatus.NotEnded && len(s.ends) < endsKept {
			s.ends = append(s.ends, end)
		}
		s.seq++
		return true
	})
	// A shell drawing its prompt has nothing running in it. The emulator
	// still has both of these to deal with.
	emu.RegisterOscHandler(133, func(data []byte) bool {
		if mark, _ := bytes.CutPrefix(data, []byte("133;")); len(mark) > 0 && mark[0] == 'A' {
			t.signal.tracker.Prompt()
			t.signal.seq++
		}
		if shellmarks.Marks(data) {
			t.signal.marks = true
		}
		if run, ok := shellmarks.Parse(data); ok {
			t.signal.run = t.signal.run.Then(run)
			t.signal.runSeq++
			if clears(t.signal.run) {
				t.past.Clear()
			}
		}
		return false
	})
	emu.RegisterEscHandler('c', func() bool {
		t.signal.tracker.Reset()
		t.signal.seq++
		return false
	})
}

// Signal is what the program has said it's doing, as of the last output applied.
func (t *Term) Signal() Signal {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Signal{Status: t.signal.tracker.Status(), Seq: t.signal.seq}
}

// ShellRun is the last command of the shell in the terminal, as of the last
// output applied, and how many marks it came from: 0 for a shell that prints
// none.
func (t *Term) ShellRun() (run shellmarks.Run, seq uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.signal.run, t.signal.runSeq
}

// MarksCommands reports whether the shell in the terminal has said that it marks
// its commands (internal/shellmarks).
func (t *Term) MarksCommands() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.signal.marks
}

// TurnEnds is how each turn that ended since the last call did, oldest first.
// Signal alone can miss one: a program can finish and start again, or go idle,
// in one write.
func (t *Term) TurnEnds() []progstatus.End {
	t.mu.Lock()
	defer t.mu.Unlock()
	ends := t.signal.ends
	t.signal.ends = nil
	return ends
}

// SignalExit says the program that was reporting has gone, though the terminal
// hasn't. What it had done or failed is kept. seq is the Signal's that was
// there when it was seen to have gone: with one since, a new program has started.
func (t *Term) SignalExit(seq uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.signal.seq != seq {
		return
	}
	t.signal.tracker.Exit()
	t.signal.seq++
}

// SignalForget drops everything the program has said.
func (t *Term) SignalForget() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.signal.tracker.Reset()
	t.signal.ends = nil
	t.signal.seq++
}

// AnswerSignal says whether a program that asks if its reports are read is told
// they are. Until it's first called a question waits.
func (t *Term) AnswerSignal(yes bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.signal.answer = answerNo
	if yes {
		t.signal.answer = answerYes
		if t.signal.pending != "" {
			io.WriteString(t.emu.InputPipe(), t.signal.pending)
		}
	}
	t.signal.pending = ""
}
