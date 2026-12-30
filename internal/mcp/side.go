package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/side"
)

// openSideAbout is open_side_view's description: what an agent reads to
// decide what to put beside its session.
const openSideAbout = "Opens a read-only view beside this session for the user to look at, such as a flowchart, a plan or an overview, or replaces the one there. " +
	"Give one of text or path (a file). " +
	"It's a snapshot: call again to refresh it. It doesn't take the user's keys. " +
	"To have them open or edit a file, such as a plan to approve, use offer_file instead. " +
	"It's about 45 columns wide beside the session, and up to the whole main area when the user makes it bigger. " +
	"Markdown headings, lists, tables and code blocks are drawn. " +
	"Draw diagrams with box characters inside a code block; Mermaid, HTML, images and colours are not drawn. " +
	"One view per session, so put two things in one text under headings. At most 256 KB."

const closeSideAbout = "Closes this session's side view."

// cutLine ends a file that went over the limit.
const cutLine = "Cut at 256 KB."

// textProbe is how much of a file's start is looked at for a NUL byte.
const textProbe = 8 << 10

type (
	openSideArgs struct {
		Title string `json:"title" jsonschema:"a short title, shown above the view"`
		Text  string `json:"text,omitempty" jsonschema:"the text to show"`
		Path  string `json:"path,omitempty" jsonschema:"a file to show, read now"`
		// Argv is only here so an old caller is told what to do instead.
		Argv   any    `json:"argv,omitempty" jsonschema:"removed: run the command with Bash and pass its output as text"`
		Format string `json:"format,omitempty" jsonschema:"markdown or text: markdown for text and .md files, text for anything else"`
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
			if s.tab == "" {
				return text(notInTab), nil, nil
			}
			if !s.via.Reachable(ctx) {
				return text(noServer), nil, nil
			}
			body, format, err := s.sideContent(ctx, a)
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

// errArgv answers a call that asks for a command to be run, which would be
// outside what Claude's Bash permissions allow.
var errArgv = errors.New("open_side_view no longer runs commands: run it with Bash and pass its output as text")

// sideContent is the text and format to send for a: the text given or the
// file read. The title and format are checked before anything is read, with
// the server's own rules and words.
func (s *server) sideContent(ctx context.Context, a openSideArgs) (body, format string, err error) {
	if a.Argv != nil {
		return "", "", errArgv
	}
	path := strings.TrimSpace(a.Path)
	if (a.Text != "") == (path != "") {
		return "", "", errors.New("give one of text or path")
	}
	if path != "" {
		path = s.absolute(path)
	}
	format = a.Format
	if format == "" {
		switch {
		case a.Text != "":
			format = string(side.Markdown)
		case strings.EqualFold(filepath.Ext(path), ".md"):
			format = string(side.Markdown)
		default:
			format = string(side.Text)
		}
	}
	if _, err := side.New(a.Title, "", side.Format(format), time.Now()); err != nil {
		return "", "", err
	}
	if a.Text != "" {
		return a.Text, format, nil
	}
	// A disk that has gone away can hold a read up for as long as it likes, and
	// InOut waits for its tools as it stops.
	read := make(chan struct{})
	var text string
	var failed error
	go func() {
		defer close(read)
		text, failed = readFile(path)
	}()
	select {
	case <-read:
		return text, format, failed
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
}

// readFile is readSideFile. Tests set it.
var readFile = readSideFile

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
		// The read limit stopped short of the file's end, which may have split
		// a character.
		return cutText(validText(withoutBrokenEnd(data))), nil
	}
	return fitText(data), nil
}

// withoutBrokenEnd is data less a character cut short at its end.
func withoutBrokenEnd(data []byte) []byte {
	for i := 1; i <= utf8.UTFMax && i <= len(data); i++ {
		if utf8.RuneStart(data[len(data)-i]) {
			if !utf8.FullRune(data[len(data)-i:]) {
				return data[:len(data)-i]
			}
			break
		}
	}
	return data
}

// validText is data as UTF-8, each run of bytes that aren't becoming U+FFFD.
// It is measured after this, as the server measures what it is sent as JSON,
// where every bad byte is already three.
func validText(data []byte) string {
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

// fitText is data as valid text, cut if it is over side.MaxText.
func fitText(data []byte) string {
	s := validText(data)
	if len(s) > side.MaxText {
		return cutText(s)
	}
	return s
}

// cutText is valid text s cut so that it and a last line saying so fit in
// side.MaxText, without splitting a character.
func cutText(s string) string {
	s = s[:min(len(s), side.MaxText-len(cutLine)-1)]
	s = string(withoutBrokenEnd([]byte(s)))
	return withLastLine(s, cutLine)
}

// withLastLine is body with line as its own last line.
func withLastLine(body, line string) string {
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + line
}
