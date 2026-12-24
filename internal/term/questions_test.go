package term

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/holder"
	"github.com/AaronMachin/inout/internal/store"
	uv "github.com/charmbracelet/ultraviolet"
)

// questions is one of each kind the emulator answers.
var questions = []struct{ name, ask, answer string }{
	{"what terminal it is", `\033[c`, "\x1b[?62;"},
	{"its version", `\033[>c`, "\x1b[>1;10;0c"},
	{"whether it's well", `\033[5n`, "\x1b[?0n"},
	{"where the cursor is", `\033[6n`, "\x1b[1;1R"},
	{"where the cursor is, with the page", `\033[?6n`, "\x1b[?1;1"},
	{"whether a mode is set", `\033[?2004$p`, "\x1b[?2004;"},
	{"the kitty keyboard flags", `\033[?u`, "\x1b[?0u"},
	{"the text colour", `\033]10;?\007`, "\x1b]10;"},
	{"the background colour", `\033]11;?\007`, "\x1b]11;"},
	{"the cursor's colour", `\033]12;?\007`, "\x1b]12;"},
	{"the window's size, sent when asked for", `\033[?2048h`, "\x1b[48;24;80;"},
}

// asker starts a program that runs ask and then keeps everything sent to it.
// received reads what it has been sent so far.
func asker(t *testing.T, ask string) (socket string, received func() string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "received")
	socket = startHolder(t, 80, 24, "sh", "-c", `stty raw -echo; `+ask+`; exec cat >'`+file+`'`)
	return socket, func() string {
		b, _ := os.ReadFile(file)
		return string(b)
	}
}

// attachAs is Attach to the holder at socket.
func attachAs(t *testing.T, socket string, justStarted bool) *Term {
	t.Helper()
	c, err := holder.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return Attach(c, 80, 24, 1000, store.Modes{}, justStarted)
}

// waitPrinted waits until the holder has saved text, answering nothing.
func waitPrinted(t *testing.T, socket, text string) {
	t.Helper()
	c, err := holder.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var got []byte
	deadline := time.After(busy)
	for !bytes.Contains(got, []byte(text)) {
		select {
		case f, ok := <-c.Frames():
			if !ok {
				t.Fatalf("the holder went before %q was printed", text)
			}
			if f.Type == holder.Output {
				got = append(got, f.Payload...)
			}
		case <-deadline:
			t.Fatalf("%q was never printed", text)
		}
	}
}

func askAll() string {
	var ask strings.Builder
	for _, q := range questions {
		ask.WriteString(q.ask)
	}
	return `printf '` + ask.String() + `asked'`
}

// A program that has just started has its questions answered, though it asked
// before anything was attached. When InOut attaches again, those questions are
// in the saved output, and the running program is sent nothing but what is
// typed, even when it's typed at once.
func TestOldQuestionsAreNotAnsweredAgain(t *testing.T) {
	socket, received := asker(t, askAll())
	waitPrinted(t, socket, "asked")

	tm := attachAs(t, socket, true)
	waitFor(t, tm, busy, "the screen", screenHas(tm, "asked"))
	typeText(tm, "!") // it goes after any answers
	waitFor(t, tm, busy, "the first key", func() bool { return strings.HasSuffix(received(), "!") })
	for _, q := range questions {
		if !strings.Contains(received(), q.answer) {
			t.Errorf("just started, asked %s: no %q in %q", q.name, q.answer, received())
		}
	}
	tm.Detach()

	for range 3 {
		before := received()
		tm = attachAs(t, socket, false)
		typeText(tm, "keys")
		waitFor(t, tm, busy, "the replay", screenHas(tm, "asked"))
		typeText(tm, "!")
		waitFor(t, tm, busy, "what was typed", func() bool { return len(received()) > len(before) && strings.HasSuffix(received(), "!") })
		if got := strings.TrimPrefix(received(), before); got != "keys!" {
			t.Fatalf("attached again, the program was sent %q, want only the keys typed", got)
		}
		tm.Detach()
	}
}

// A question the saved output holds only half of can't have been answered, so
// it is, once the rest comes. One asked later is answered as always.
func TestQuestionCutInHalfIsAnswered(t *testing.T) {
	next := `dd bs=1 count=1 >/dev/null 2>&1; `
	socket, received := asker(t, `printf 'half\033['; `+next+`printf c; `+next+`printf '\033[5n'`)
	waitPrinted(t, socket, "half\x1b[")

	tm := attachAs(t, socket, false)
	tm.Paste("..k") // in one go, so no answer comes between the two that dd takes
	waitFor(t, tm, busy, "both answers", func() bool { return strings.Contains(received(), "\x1b[?0n") })
	if got := strings.Replace(received(), "k", "", 1); got != "\x1b[?62;1;6;22c\x1b[?0n" {
		t.Errorf("the program was sent %q, want each question answered once", received())
	}
}

// Keys, pastes, focus and the mouse get through whenever they come: just
// before saved output is applied, while it is, and just after.
func TestInputRoundSavedOutputIsKept(t *testing.T) {
	tm, r := detached(t, 80, 24, store.Modes{})
	tm.output([]byte("\x1b[?1004h\x1b[?1000h\x1b[?1006h"))
	saved := []byte(strings.Repeat("\x1b[c\x1b[?u", 50))
	var want strings.Builder
	for range 200 {
		tm.SendKey(uv.Key{Code: 'a', Text: "a"})
		tm.Paste("before")
		applied := make(chan struct{})
		go func() { tm.applySaved(saved, nil, nil); close(applied) }()
		tm.SendKey(uv.Key{Code: 'b', Text: "b"})
		tm.Focus(true)
		tm.Wheel(true, 0, 0, 0, 3)
		<-applied
		tm.SendKey(uv.Key{Code: 'c', Text: "c"})
		want.WriteString("abeforeb\x1b[I\x1b[<64;1;1Mc")
	}
	tm.output([]byte("\x1b[5n")) // and live questions are still answered
	want.WriteString("\x1b[?0n")
	r.waitFor(t, want.String())
}
