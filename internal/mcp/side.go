package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/side"
)

// openSideAbout is open_side_view's description: what an agent reads to
// decide what to put beside its session.
const openSideAbout = "Opens a read-only view beside this session for the user to look at, such as a flowchart, a plan or an overview, or replaces the one there. " +
	"Give one of text, path (a file) or argv (a command, run once in this folder for at most 30 seconds). " +
	"It's a snapshot: call again to refresh it. It doesn't take the user's keys. " +
	"It's about 45 columns wide beside the session, and up to the whole main area when the user makes it bigger. " +
	"Markdown headings, lists, tables and code blocks are drawn. " +
	"Draw diagrams with box characters inside a code block; Mermaid, HTML, images and colours are not drawn. " +
	"One view per session, so put two things in one text under headings. At most 256 KB."

const closeSideAbout = "Closes this session's side view."

// commandLimit is the longest open_side_view lets a command run. A variable
// so a test can shorten it.
var commandLimit = 30 * time.Second

// commandWindDown is how long a stopped command's output is waited for once
// its group has been killed: a process that left the group (setsid) may hold
// the pipe open, and shouldn't hold up the answer.
const commandWindDown = time.Second

// cutLine ends a file or output that went over the limit.
const cutLine = "Cut at 256 KB."

// textProbe is how much of a file's start is looked at for a NUL byte.
const textProbe = 8 << 10

type (
	openSideArgs struct {
		Title  string   `json:"title" jsonschema:"a short title, shown above the view and on the session's row"`
		Text   string   `json:"text,omitempty" jsonschema:"the text to show"`
		Path   string   `json:"path,omitempty" jsonschema:"a file to show, read now"`
		Argv   []string `json:"argv,omitempty" jsonschema:"a command and its arguments, run now (not in a shell)"`
		Format string   `json:"format,omitempty" jsonschema:"markdown or text: markdown for text and .md files, text for anything else"`
	}
	sideOpenArgs struct {
		Title  string `json:"title"`
		Text   string `json:"text"`
		Format string `json:"format"`
	}
	sideOpenAnswer struct {
		OnScreen bool   `json:"onScreen"`
		Replaced string `json:"replaced"`
	}
	sideCloseAnswer struct {
		Closed string `json:"closed"`
	}
)

// addSideTools adds open_side_view and close_side_view.
func (s *server) addSideTools(m *sdk.Server) {
	sdk.AddTool(m, &sdk.Tool{Name: "open_side_view", Description: openSideAbout},
		func(ctx context.Context, _ *sdk.CallToolRequest, a openSideArgs) (*sdk.CallToolResult, any, error) {
			// Before reading anything or running a command, so a command
			// never runs with nowhere to send what it printed.
			if s.tab == "" {
				return text(notInTab), nil, nil
			}
			if !client.Reachable(ctx) {
				return text(noServer), nil, nil
			}
			body, format, err := sideContent(ctx, a)
			if err != nil {
				return nil, nil, err
			}
			var got sideOpenAnswer
			if res, err := s.call(ctx, "side-open", sideOpenArgs{a.Title, body, format}, &got); res != nil || err != nil {
				return res, nil, err
			}
			return text(sideOpenedSays(got)), nil, nil
		})
	sdk.AddTool(m, &sdk.Tool{Name: "close_side_view", Description: closeSideAbout},
		func(ctx context.Context, _ *sdk.CallToolRequest, _ noArgs) (*sdk.CallToolResult, any, error) {
			var got sideCloseAnswer
			if res, err := s.call(ctx, "side-close", nil, &got); res != nil || err != nil {
				return res, nil, err
			}
			if got.Closed == "" {
				return text("This session has no side view open."), nil, nil
			}
			return text(fmt.Sprintf("Closed %q.", got.Closed)), nil, nil
		})
}

// sideOpenedSays is the answer to open_side_view.
func sideOpenedSays(a sideOpenAnswer) string {
	says := "The user has this session on screen."
	if !a.OnScreen {
		says = "The user isn't looking at this session; its row shows there's a view."
	}
	if a.Replaced != "" {
		says += fmt.Sprintf(" It replaced %q.", a.Replaced)
	}
	return says
}

// sideContent is the text and format to send for a: the text given, the
// file read or the command's output. The server checks the title and format.
func sideContent(ctx context.Context, a openSideArgs) (body, format string, err error) {
	given := 0
	for _, has := range []bool{a.Text != "", strings.TrimSpace(a.Path) != "", len(a.Argv) > 0} {
		if has {
			given++
		}
	}
	if given != 1 {
		return "", "", errors.New("give one of text, path or argv")
	}
	format = a.Format
	switch {
	case a.Text != "":
		body = a.Text
		if format == "" {
			format = string(side.Markdown)
		}
	case a.Path != "":
		path := absolute(strings.TrimSpace(a.Path))
		if body, err = readSideFile(path); err != nil {
			return "", "", err
		}
		if format == "" {
			format = string(side.Text)
			if strings.EqualFold(filepath.Ext(path), ".md") {
				format = string(side.Markdown)
			}
		}
	default:
		if body, err = runSideCommand(ctx, a.Argv); err != nil {
			return "", "", err
		}
		if format == "" {
			format = string(side.Text)
		}
	}
	return body, format, nil
}

// readSideFile is the text of the regular file at path, cut at the limit.
// It is opened without waiting, so a named pipe can't hold the call, and
// checked once open, so what is read is what was checked.
func readSideFile(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		var pe *fs.PathError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("there's no file at %s", path)
		case errors.As(err, &pe):
			return "", fmt.Errorf("can't read %s: %v", path, pe.Err)
		}
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return "", err
	case info.IsDir():
		return "", fmt.Errorf("%s is a folder, not a file", path)
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("%s isn't a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, side.MaxText+1))
	if err != nil {
		return "", fmt.Errorf("can't read %s: %v", path, err)
	}
	if bytes.IndexByte(data[:min(len(data), textProbe)], 0) >= 0 {
		return "", fmt.Errorf("%s isn't a text file", path)
	}
	if len(data) > side.MaxText {
		return cutText(data), nil
	}
	return string(data), nil
}

// cutText is data cut so that it and a last line saying so fit in
// side.MaxText, without splitting a character.
func cutText(data []byte) string {
	data = data[:min(len(data), side.MaxText-len(cutLine)-1)]
	// Drop a character the cut broke: its start is within utf8.UTFMax bytes
	// of the end.
	for i := 1; i <= utf8.UTFMax && i <= len(data); i++ {
		if utf8.RuneStart(data[len(data)-i]) {
			if !utf8.FullRune(data[len(data)-i:]) {
				data = data[:len(data)-i]
			}
			break
		}
	}
	return withLastLine(string(data), cutLine)
}

// withLastLine is body with line as its own last line.
func withLastLine(body, line string) string {
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + line
}

// stopLine is the last line of a command's output when it was stopped at
// limit d: whole seconds are said in seconds.
func stopLine(d time.Duration) string {
	if d%time.Second != 0 {
		return "Stopped after " + d.String() + "."
	}
	n := int(d / time.Second)
	if n == 1 {
		return "Stopped after 1 second."
	}
	return fmt.Sprintf("Stopped after %d seconds.", n)
}

// capped keeps what is written to it up to side.MaxText+1 bytes, calls over
// the first time it has more than that, and takes (and drops) the rest so
// the writer is never held up.
type capped struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	over func()
	full bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := side.MaxText + 1 - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	if c.buf.Len() > side.MaxText && !c.full {
		c.full = true
		c.over()
	}
	return len(p), nil
}

// runSideCommand runs argv in this folder with no input, standard output and
// error in one stream, and gives what it printed with a last line for an
// exit code, a stop at the time limit or a cut at the size limit. A command
// that can't start is an error. Cancelling ctx stops it too.
func runSideCommand(ctx context.Context, argv []string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, commandLimit)
	defer cancel()
	out := &capped{over: cancel}
	cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...)
	// Its own process group, so everything it started is stopped with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = commandWindDown
	cmd.Stdout, cmd.Stderr = out, out // the same writer: one stream, in order
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%s isn't a command here (it isn't on the PATH)", argv[0])
		}
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return "", fmt.Errorf("can't run %s: %v", argv[0], err)
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", errors.New("the call was cancelled, so the command was stopped")
	}
	out.mu.Lock()
	data := bytes.Clone(out.buf.Bytes())
	out.mu.Unlock()
	if len(data) > side.MaxText {
		return cutText(data), nil
	}
	var last string
	var exit *exec.ExitError
	switch {
	case runCtx.Err() != nil:
		last = stopLine(commandLimit)
	case errors.As(waitErr, &exit) && exit.ExitCode() > 0:
		last = fmt.Sprintf("Exit code %d.", exit.ExitCode())
	case errors.As(waitErr, &exit):
		last = "Ended by " + exit.String() + "."
	case waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay):
		return "", fmt.Errorf("can't run %s: %v", argv[0], waitErr)
	}
	body := string(data)
	if body == "" {
		body = "(no output)"
	}
	if last == "" {
		return body, nil
	}
	if len(withLastLine(body, last)) > side.MaxText {
		return cutText(data), nil
	}
	return withLastLine(body, last), nil
}
