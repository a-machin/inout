package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/draftedit"
)

// draftWait is how long InOut has to say whether it wants the draft, before
// the user's editor opens anyway.
const draftWait = 3 * time.Second

// draftMax is the longest draft given to the server, in bytes: far more than
// it takes, and far less than a message to it can hold.
const draftMax = 1 << 20

// openEditor runs the user's editor in this program's place. Tests swap it.
var openEditor = func(program string, args []string) error {
	path, err := exec.LookPath(program)
	if err != nil {
		return err
	}
	return syscall.Exec(path, append([]string{program}, args...), os.Environ())
}

// draftFile is what Claude Code calls the file it writes its prompt box to,
// with the line some editors are told to open it at.
var draftFile = regexp.MustCompile(`^(.*claude-prompt-[^/]*?\.md)(?::\d+)*$`)

// draftAnswer is what the server makes of an editor opening: Mine says it's
// the server's doing, and Text, when there is one, is what to put in the box.
type draftAnswer struct {
	Mine bool    `json:"mine"`
	Text *string `json:"text"`
}

// EditDraft is `inout edit-draft <editor's arguments>`, which Claude Code
// runs, through draftedit's script, when ctrl+g is pressed. When the server
// pressed it, it's given the draft and may give back another. Otherwise the
// user's editor opens, as it does whenever InOut can't be asked. The file is
// only ever replaced whole.
func EditDraft(args []string, stderr io.Writer, env func(string) string) int {
	if tab, ok := callerTab(env); ok {
		if mine := swapDraft(tab, args); mine {
			return 0
		}
	}
	program := env(draftedit.EditorEnv)
	if program == "" {
		program = "vi"
	}
	if err := openEditor(program, args); err != nil {
		fmt.Fprintf(stderr, "inout: couldn't open %s: %v\n", program, err)
		return 1
	}
	return 0
}

// swapDraft gives the server the draft in the file args name, and puts what
// it answers in its place. It reports whether the server had asked for it.
func swapDraft(tab string, args []string) bool {
	var ask struct {
		Box  bool   `json:"box"`  // false for anything that isn't the prompt box, such as a plan
		Long bool   `json:"long"` // too long to send, so Text is empty
		Text string `json:"text"`
	}
	path := ""
	for _, a := range args {
		if m := draftFile.FindStringSubmatch(a); m != nil {
			path = m[1]
		}
	}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			ask.Box, ask.Long = true, len(b) > draftMax
			if !ask.Long {
				ask.Text = string(b)
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), draftWait)
	defer cancel()
	var got draftAnswer
	if err := call(ctx, "draft-open", tab, ask, &got); err != nil || !got.Mine {
		return false
	}
	// The server waits for this process to end before it lets keys through.
	done := struct {
		PID   int    `json:"pid"`
		Error string `json:"error"`
	}{PID: os.Getpid()}
	if got.Text != nil && ask.Box {
		if err := replaceFile(path, *got.Text); err != nil {
			done.Error = err.Error()
		}
	}
	told, stop := context.WithTimeout(context.Background(), draftWait)
	defer stop()
	call(told, "draft-closed", tab, done, nil)
	return true
}

// replaceFile puts text in place of the file at path by a rename, so a write
// that fails part-way leaves the old one.
func replaceFile(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+strings.TrimSuffix(filepath.Base(path), ".md")+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
