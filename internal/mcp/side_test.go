package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AaronMachin/inout/internal/side"
)

// sideOpened is what a side-open call carries to the server.
type sideOpened struct {
	Title  string `json:"title"`
	Text   string `json:"text"`
	Format string `json:"format"`
}

func lastOpen(t *testing.T, f *fakeServer) sideOpened {
	t.Helper()
	calls := f.got()
	if len(calls) == 0 {
		t.Fatal("the server got no calls")
	}
	last := calls[len(calls)-1]
	if last.Op != "side-open" || last.Caller != "tab1" {
		t.Fatalf("the server got %+v", last)
	}
	var a sideOpened
	if err := json.Unmarshal(last.Args, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// openWithin calls open_side_view and fails the test if it doesn't answer
// within wait: a folder or a pipe must never hang it.
func openWithin(t *testing.T, cs *sdk.ClientSession, wait time.Duration, args map[string]any) (string, bool) {
	t.Helper()
	type answer struct {
		text  string
		isErr bool
	}
	done := make(chan answer, 1)
	go func() {
		text, isErr := callTool(t, cs, "open_side_view", args)
		done <- answer{text, isErr}
	}()
	select {
	case a := <-done:
		return a.text, a.isErr
	case <-time.After(wait):
		t.Fatalf("open_side_view with %v didn't answer in %v", args, wait)
		return "", false
	}
}

func sideFake(t *testing.T) (*fakeServer, *sdk.ClientSession) {
	f := startFake(t)
	f.answers["side-open"] = map[string]any{"onScreen": true, "replaced": ""}
	f.answers["side-close"] = map[string]any{"closed": ""}
	return f, connect(t, "tab1")
}

func lastLine(s string) string {
	return s[strings.LastIndex(s, "\n")+1:]
}

func TestSideToolDescriptions(t *testing.T) {
	cs := connect(t, "tab1")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool.Description
	}
	const open = `Opens a read-only view beside this session for the user to look at, such as a flowchart, a plan or an overview, or replaces the one there. Give one of text or path (a file). It's a snapshot: call again to refresh it. It doesn't take the user's keys. To have them open or edit a file, such as a plan to approve, use offer_file instead. It's about 45 columns wide beside the session, and up to the whole main area when the user makes it bigger. Markdown headings, lists, tables and code blocks are drawn. Draw diagrams with box characters inside a code block; Mermaid, HTML, images and colours are not drawn. One view per session, so put two things in one text under headings. At most 256 KB.`
	if got["open_side_view"] != open {
		t.Errorf("open_side_view's description is %q", got["open_side_view"])
	}
	for _, tool := range res.Tools {
		if schema, _ := json.Marshal(tool.InputSchema); tool.Name == "open_side_view" && !strings.Contains(string(schema), `"a short title, shown above the view"`) {
			t.Errorf("open_side_view's arguments are %s", schema)
		}
	}
	if d := got["close_side_view"]; d == "" || strings.Contains(d, ". ") || !strings.HasSuffix(d, ".") {
		t.Errorf("close_side_view's description %q isn't one sentence", d)
	}
}

func TestOneSource(t *testing.T) {
	f, cs := sideFake(t)
	for _, args := range []map[string]any{
		{"title": "x"},
		{"title": "x", "text": "a", "path": "b"},
		{"title": "x", "path": " "},
	} {
		if got, isErr := callTool(t, cs, "open_side_view", args); !isErr || got != "give one of text or path" {
			t.Errorf("%v gave %q (error %v)", args, got, isErr)
		}
	}
	if calls := f.got(); len(calls) != 0 {
		t.Fatalf("the server got %+v", calls)
	}
}

// open_side_view ran commands once, outside Claude's Bash permissions. A call
// that still asks is told what to do instead, and nothing runs.
func TestArgvIsRefused(t *testing.T) {
	f, cs := sideFake(t)
	mark := filepath.Join(t.TempDir(), "ran")
	argv := []string{"touch", mark}
	const want = "open_side_view no longer runs commands: run it with Bash and pass its output as text"
	for _, args := range []map[string]any{
		{"title": "x", "argv": argv},
		{"title": "x", "text": "a", "argv": argv},
		{"title": "x", "argv": []string{}},
	} {
		if got, isErr := callTool(t, cs, "open_side_view", args); !isErr || got != want {
			t.Errorf("%v gave %q (error %v)", args, got, isErr)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the command ran")
	}
	if calls := f.got(); len(calls) != 0 {
		t.Fatalf("the server got %+v", calls)
	}
}

func TestFormatDefaults(t *testing.T) {
	f, cs := sideFake(t)
	dir := t.TempDir()
	for name, body := range map[string]string{"a.md": "# hi", "b.MD": "# hi", "c.go": "package x", "d": "plain"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		args   map[string]any
		format string
		text   string
	}{
		{map[string]any{"text": "# hi"}, "markdown", "# hi"},
		{map[string]any{"path": filepath.Join(dir, "a.md")}, "markdown", "# hi"},
		{map[string]any{"path": filepath.Join(dir, "b.MD")}, "markdown", "# hi"},
		{map[string]any{"path": filepath.Join(dir, "c.go")}, "text", "package x"},
		{map[string]any{"path": filepath.Join(dir, "d")}, "text", "plain"},
		{map[string]any{"text": "x", "format": "text"}, "text", "x"},
		{map[string]any{"path": filepath.Join(dir, "c.go"), "format": "markdown"}, "markdown", "package x"},
	} {
		c.args["title"] = "t"
		if got, isErr := callTool(t, cs, "open_side_view", c.args); isErr {
			t.Fatalf("%v gave %q", c.args, got)
		}
		if a := lastOpen(t, f); a.Format != c.format || a.Text != c.text || a.Title != "t" {
			t.Errorf("%v sent %+v, want format %s and text %q", c.args, a, c.format, c.text)
		}
	}
}

func TestLongFileIsCut(t *testing.T) {
	f, cs := sideFake(t)
	dir := t.TempDir()
	// Two-byte characters, so the cut lands inside one for an odd budget.
	long := strings.Repeat("é", side.MaxText)
	lines := strings.Repeat("a line of text\n", side.MaxText/10)
	for _, body := range []string{long, lines, strings.Repeat("x", side.MaxText+1), strings.Repeat("😀", side.MaxText/2)} {
		path := filepath.Join(dir, "big.txt")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": path}); isErr {
			t.Fatalf("gave %q", got)
		}
		a := lastOpen(t, f)
		if lastLine(a.Text) != "Cut at 256 KB." || len(a.Text) > side.MaxText || !utf8.ValidString(a.Text) {
			t.Errorf("text of %d bytes, last line %q, valid %v", len(a.Text), lastLine(a.Text), utf8.ValidString(a.Text))
		}
	}
	// A file of exactly the limit is not cut.
	path := filepath.Join(dir, "exact.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", side.MaxText)), 0o600); err != nil {
		t.Fatal(err)
	}
	callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": path})
	if a := lastOpen(t, f); len(a.Text) != side.MaxText || strings.Contains(a.Text, "Cut at") {
		t.Errorf("a file of exactly 256 KB came out as %d bytes", len(a.Text))
	}
}

func TestBinaryFile(t *testing.T) {
	f, cs := sideFake(t)
	path := filepath.Join(t.TempDir(), "x.bin")
	if err := os.WriteFile(path, []byte("abc\x00def"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": path})
	if !isErr || !strings.Contains(got, path+" isn't a text file") {
		t.Fatalf("gave %q (error %v)", got, isErr)
	}
	if len(f.got()) != 0 {
		t.Fatal("the server was called")
	}
}

func TestPathsThatAreNotFiles(t *testing.T) {
	f, cs := sideFake(t)
	dir := t.TempDir()
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"folder":  dir,
		"missing": filepath.Join(dir, "nope"),
		"pipe":    pipe,
		"device":  "/dev/null",
		"empty":   "",
	} {
		args := map[string]any{"title": "t", "path": path}
		if path == "" {
			args = map[string]any{"title": "t", "path": " "}
		}
		got, isErr := openWithin(t, cs, 3*time.Second, args)
		if !isErr || got == "" {
			t.Errorf("%s gave %q (error %v)", name, got, isErr)
		}
	}
	if len(f.got()) != 0 {
		t.Fatalf("the server was called: %+v", f.got())
	}
	// A link to a regular file is fine, one to a folder is not.
	file := filepath.Join(dir, "f.txt")
	os.WriteFile(file, []byte("hello"), 0o600)
	os.Symlink(file, filepath.Join(dir, "link"))
	os.Symlink(dir, filepath.Join(dir, "dirlink"))
	if got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": filepath.Join(dir, "link")}); isErr {
		t.Fatalf("a link gave %q", got)
	}
	if a := lastOpen(t, f); a.Text != "hello" {
		t.Fatalf("sent %+v", a)
	}
	if got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": filepath.Join(dir, "dirlink")}); !isErr {
		t.Fatalf("a link to a folder gave %q", got)
	}
}

func TestRelativePath(t *testing.T) {
	f, cs := sideFake(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plan.md"), []byte("# plan"), 0o600)
	t.Chdir(dir)
	if got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": "plan.md"}); isErr {
		t.Fatalf("gave %q", got)
	}
	if a := lastOpen(t, f); a.Text != "# plan" {
		t.Fatalf("sent %+v", a)
	}
}

func TestSideOutsideATabOrWithNoServer(t *testing.T) {
	dir := t.TempDir()
	startFake(t)
	cs := connect(t, "")
	for _, tool := range []string{"open_side_view", "close_side_view"} {
		if got, isErr := callTool(t, cs, tool, sideArgs(tool)); got != notInTab || isErr {
			t.Errorf("%s outside a tab gave %q (error %v)", tool, got, isErr)
		}
	}
	t.Setenv("INOUT_SOCKET", filepath.Join(dir, "none"))
	cs = connect(t, "tab1")
	for _, tool := range []string{"open_side_view", "close_side_view"} {
		if got, isErr := callTool(t, cs, tool, sideArgs(tool)); got != noServer || isErr {
			t.Errorf("%s with no server gave %q (error %v)", tool, got, isErr)
		}
	}
}

func TestAnswer(t *testing.T) {
	f, cs := sideFake(t)
	args := map[string]any{"title": "t", "text": "x"}
	for answer, want := range map[string]string{
		`{"onScreen":true,"replaced":""}`:     "The user has this session on screen.",
		`{"onScreen":false,"replaced":""}`:    "The user isn't looking at this session; its row shows there's a view.",
		`{"onScreen":true,"replaced":"Old"}`:  `The user has this session on screen. It replaced "Old".`,
		`{"onScreen":false,"replaced":"Old"}`: `The user isn't looking at this session; its row shows there's a view. It replaced "Old".`,
	} {
		var v map[string]any
		json.Unmarshal([]byte(answer), &v)
		f.mu.Lock()
		f.answers["side-open"] = v
		f.mu.Unlock()
		if got, isErr := callTool(t, cs, "open_side_view", args); got != want || isErr {
			t.Errorf("%s gave %q (error %v), want %q", answer, got, isErr, want)
		}
	}
	// The server's own refusals reach the agent as they are.
	f.fails["side-open"] = "the text is over 256 KB"
	if got, isErr := callTool(t, cs, "open_side_view", args); !isErr || got != "the text is over 256 KB" {
		t.Errorf("gave %q (error %v)", got, isErr)
	}
}

func TestCloseAnswer(t *testing.T) {
	f, cs := sideFake(t)
	if got, isErr := callTool(t, cs, "close_side_view", nil); got != "This session has no side view open." || isErr {
		t.Errorf("gave %q (error %v)", got, isErr)
	}
	f.mu.Lock()
	f.answers["side-close"] = map[string]any{"closed": "How sign-in works"}
	f.mu.Unlock()
	if got, isErr := callTool(t, cs, "close_side_view", nil); got != `Closed "How sign-in works".` || isErr {
		t.Errorf("gave %q (error %v)", got, isErr)
	}
	if calls := f.got(); len(calls) != 2 || calls[0].Op != "side-close" || calls[0].Caller != "tab1" {
		t.Errorf("the server got %+v", calls)
	}
}

// sideArgs is what a call to tool would carry: close_side_view takes none.
func sideArgs(tool string) map[string]any {
	if tool == "close_side_view" {
		return nil
	}
	return map[string]any{"title": "t", "text": "x"}
}

// opensAtTheServer is whether text, sent as JSON and decoded, is what the
// server would take.
func opensAtTheServer(t *testing.T, f *fakeServer) (side.View, error) {
	t.Helper()
	last := f.got()[len(f.got())-1]
	var a sideOpened
	if err := json.Unmarshal(last.Args, &a); err != nil {
		t.Fatal(err)
	}
	return side.New(a.Title, a.Text, side.Format(a.Format), time.Now())
}

func TestBadUTF8IsCutNotRefused(t *testing.T) {
	f, cs := sideFake(t)
	dir := t.TempDir()
	scattered := bytes.Repeat([]byte("abcdefg\xff"), (side.MaxText-100)/8)
	for name, body := range map[string][]byte{
		"one Latin-1 byte in 300 KB": append([]byte{0xe9}, bytes.Repeat([]byte("a"), 300<<10)...),
		"scattered, under the limit": scattered,
		"all bad bytes":              bytes.Repeat([]byte{0xff}, side.MaxText),
	} {
		path := filepath.Join(dir, "x.txt")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, isErr := callTool(t, cs, "open_side_view", map[string]any{"title": "t", "path": path}); isErr {
			t.Fatalf("%s gave %q", name, got)
		}
		if _, err := opensAtTheServer(t, f); err != nil {
			t.Errorf("file with %s: the server refuses it: %v", name, err)
		}
	}
}

// A bad title or format is said before a file is read, in the server's words.
func TestBadTitleOrFormatStopsBeforeTheRead(t *testing.T) {
	f, cs := sideFake(t)
	missing := filepath.Join(t.TempDir(), "missing")
	for name, args := range map[string]map[string]any{
		"no title":   {"title": " ", "path": missing},
		"bad format": {"title": "t", "format": "html", "path": missing},
	} {
		got, isErr := callTool(t, cs, "open_side_view", args)
		if !isErr || got == "" || strings.Contains(got, "no file") {
			t.Errorf("%s gave %q (error %v)", name, got, isErr)
		}
	}
	if got, _ := callTool(t, cs, "open_side_view", map[string]any{"title": " ", "path": missing}); got != "give it a title" {
		t.Errorf("an empty title gave %q, the server's words are %q", got, "give it a title")
	}
	if len(f.got()) != 0 {
		t.Errorf("the server was called: %+v", f.got())
	}
}
