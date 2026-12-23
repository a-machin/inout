package progstatus

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/vt"
)

// terminal is a real emulator with a Tracker joined to it, as the owner of a
// tab's emulator would. replay is set while saved output is written.
type terminal struct {
	*vt.Emulator
	Tracker
	replay  bool
	ends    []End       // how each turn ended
	replies chan string // everything sent to the program, once closed
}

func newTerminal(t *testing.T) *terminal {
	term := &terminal{Emulator: vt.NewEmulator(80, 24), replies: make(chan string, 1)}
	term.RegisterOscHandler(7501, func(data []byte) bool {
		reply, end := term.Handle(data, term.replay)
		if reply != "" {
			io.WriteString(term.InputPipe(), reply)
		}
		if end != NotEnded {
			term.ends = append(term.ends, end)
		}
		return true
	})
	term.RegisterOscHandler(133, func(data []byte) bool {
		if mark, _ := bytes.CutPrefix(data, []byte("133;")); len(mark) > 0 && mark[0] == 'A' {
			term.Prompt()
		}
		return false
	})
	term.RegisterEscHandler('c', func() bool {
		term.Tracker.Reset()
		return false // the emulator's own reset runs after
	})
	go func() {
		b, _ := io.ReadAll(term.Emulator)
		term.replies <- string(b)
	}()
	t.Cleanup(func() { term.Close() })
	return term
}

// sent closes the terminal and gives what the program was sent.
func (t *terminal) sent() string {
	t.Close()
	return <-t.replies
}

// Feature detection: "send primary device attributes (CSI c) right after the
// query [...] if its reply arrives first, the protocol is unsupported".
func TestQueryReplyComesBeforeDeviceAttributes(t *testing.T) {
	for _, st := range []string{"\x1b\\", "\x07"} {
		term := newTerminal(t)
		term.WriteString("\x1b]7501;?" + st + "\x1b[c")
		got := term.sent()
		if rest, ok := strings.CutPrefix(got, wantReply); !ok || !strings.HasPrefix(rest, "\x1b[?62;") {
			t.Errorf("sent %q, want the status reply and then the device attributes", got)
		}
	}
}

// Replayed output: the query gets no reply, and the state is kept as replayed.
func TestReplayThroughTheEmulator(t *testing.T) {
	term := newTerminal(t)
	term.replay = true
	term.WriteString("\x1b]7501;?\x1b\\\x1b]7501;state=idle\x1b\\\x1b]7501;state=work")
	term.replay = false
	// The saved output ended part way through a report. The rest is live.
	wantRecords(t, &term.Tracker, Record{State: Idle, Replayed: true})
	term.WriteString("ing\x1b\\")
	wantRecords(t, &term.Tracker, Record{State: Working})
	if got := term.sent(); got != "" {
		t.Errorf("sent %q, want nothing", got)
	}
}

// Limits: "Whole sequence, OSC through ST: 4096 bytes".
func TestLongestSequenceArrivesWhole(t *testing.T) {
	msg := strings.Repeat("m", 2048)
	build := func(n int, st string) string {
		s := "\x1b]7501;state=done:msg=" + b64(msg) + ":pad="
		return s + strings.Repeat("x", n-len(s)-len(st)-len(":app=end")) + ":app=end" + st
	}
	want := Record{State: Done, App: "end", Msg: msg}
	for _, tc := range []struct {
		n    int
		st   string
		fits bool
	}{
		{4096, "\x1b\\", true},
		{4097, "\x1b\\", false},
		{4095, "\x07", true},
		{4096, "\x07", false}, // our limit is a byte lower with BEL
	} {
		seq := build(tc.n, tc.st)
		if len(seq) != tc.n {
			t.Fatalf("built %d bytes, want %d", len(seq), tc.n)
		}
		term := newTerminal(t)
		term.WriteString(seq[:1000]) // as reads from a program split it
		term.WriteString(seq[1000:] + "after")
		if tc.fits {
			wantRecords(t, &term.Tracker, want)
		} else {
			wantRecords(t, &term.Tracker)
		}
		if got := strings.TrimSpace(term.String()); got != "after" {
			t.Errorf("%d bytes: the screen has %q, want only what came after", tc.n, got)
		}
	}
}

// Records and ids: RIS removes every record. DECSTR and changing screens
// don't. States, Lifetime: a new prompt drops what was working.
func TestTerminalEvents(t *testing.T) {
	const start = "\x1b]7501;state=working\x07\x1b]7501;state=done:id=a\x07"
	working, done := Record{State: Working}, Record{ID: "a", State: Done}
	for _, tc := range []struct {
		name, seq string
		want      []Record
	}{
		{"soft reset", "\x1b[!p", []Record{working, done}},
		{"alternate screen", "\x1b[?1049h\x1b[?1049l", []Record{working, done}},
		{"full reset", "\x1bc", nil},
		{"new prompt", "\x1b]133;A\x1b\\", []Record{done}},
		{"new prompt with options", "\x1b]133;A;cl=m\x07", []Record{done}},
		{"command started", "\x1b]133;C\x07", []Record{working, done}},
	} {
		term := newTerminal(t)
		term.WriteString(start + tc.seq)
		t.Run(tc.name, func(t *testing.T) { wantRecords(t, &term.Tracker, tc.want...) })
	}
}

// What Codex 0.178.0 prints, by its source: a question before it has a main
// record, a turn that finishes, one that is cancelled, one that fails, and
// its exit.
func TestCodexSequence(t *testing.T) {
	term := newTerminal(t)
	for _, step := range []struct {
		body string
		want State
		kind Kind
	}{
		{"state=blocked:app=codex:kind=permission:id=startup/trust", Blocked, Permission},
		{"state=clear:id=startup/trust", Unknown, ""},
		{"state=idle:app=codex", Idle, ""},
		{"state=working:app=codex", Working, ""},
		{"state=blocked:app=codex:kind=permission", Blocked, Permission},
		{"state=working:app=codex", Working, ""},
		{"state=done:app=codex", Done, ""},
		{"state=idle:app=codex", Idle, ""},
		{"state=working:app=codex", Working, ""},
		{"state=idle:app=codex", Idle, ""},
		{"state=working:app=codex", Working, ""},
		{"state=error:app=codex", Error, ""},
		{"state=clear", Unknown, ""},
	} {
		term.WriteString("\x1b]7501;" + step.body + "\x1b\\")
		got := term.Status()
		if got.State != step.want || got.From.Kind != step.kind {
			t.Errorf("%s: %+v, want %q %q", step.body, got, step.want, step.kind)
		}
	}
	if want := []End{Finished, Stopped, Failed}; !slices.Equal(term.ends, want) {
		t.Errorf("turns ended %q, want %q", term.ends, want)
	}
}

// One write can hold several reports, and no turn's end is lost in it.
func TestSeveralReportsInOneWrite(t *testing.T) {
	term := newTerminal(t)
	term.WriteString("\x1b]7501;state=working\x07\x1b]7501;state=done\x07\x1b]7501;state=idle\x07\x1b]7501;state=working\x07\x1b]7501;state=error\x07\x1b]7501;state=clear\x07")
	if want := []End{Finished, Failed}; !slices.Equal(term.ends, want) {
		t.Errorf("turns ended %q, want %q", term.ends, want)
	}
}
