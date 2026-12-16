package links

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/builtin/run"
	"github.com/AaronMachin/inout/internal/linkscan"
)

// startCommand starts a program and doesn't wait for it, reaping it when
// it ends.
func startCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// opener is the program that opens a URL in the browser.
func opener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// openURL opens a web link in the browser. Only http and https links are
// opened, so a link can't run a program or open a local file.
func (p *plugin) openURL(link string) {
	short := linkscan.Short(linkscan.Link{Text: link, Kind: linkscan.Classify(link)})
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		p.openFailed(short, "only web links open")
		return
	}
	if err := p.start(opener(), link); err != nil {
		p.openFailed(short, err.Error())
	}
}

// openFailed logs that a link didn't open, and says so in a toast, so
// Enter that seems to do nothing says why. The toast has no tab: one
// about a tab doesn't show in the window on that tab, which is where the
// person pressed Enter.
func (p *plugin) openFailed(short, reason string) {
	text := "Couldn't open " + short + ": " + reason
	p.log.Print(text)
	if err := p.c.call("toast/show", map[string]string{"text": text}, nil); err != nil {
		p.log.Printf("showing a toast: %v", err)
	}
}

// fileSpace is the floating space a file opens in.
const fileSpace = "links.file"

// openDir is the folder in the data folder holding, for each tab, the file
// its file space is to open next: open/<tab>.json.
const openDir = "open"

// openRequest is what open/<tab>.json holds.
type openRequest struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// absPath is where a file link points: ~/ against home, a relative path
// against the tab's folder, an absolute one as it is. It's "" when that
// can't be worked out (a relative path in a tab with no folder).
func absPath(text, dir, home string) string {
	switch {
	case strings.HasPrefix(text, "~/"):
		if home == "" {
			return ""
		}
		return filepath.Join(home, text[2:])
	case filepath.IsAbs(text):
		return filepath.Clean(text)
	case dir == "":
		return ""
	}
	return filepath.Join(dir, text)
}

// within is path relative to dir when path is inside it, else "".
func within(dir, path string) string {
	if dir == "" {
		return ""
	}
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return rel
}

// shownPath is how a file at abs is shown: relative to the tab's folder
// when it's inside it, else with ~ for the home folder, else absolute.
func shownPath(abs, dir, home string) string {
	if rel := within(dir, abs); rel != "" {
		return rel
	}
	if rel := within(home, abs); rel != "" {
		return "~/" + rel
	}
	return abs
}

// placeFile gives a file link its absolute path and shows it as shownPath
// does. Other links, and a file whose path can't be worked out, are left
// as they are.
func placeFile(e entry, dir, home string) entry {
	if e.Kind != linkscan.File {
		return e
	}
	if abs := absPath(e.Text, dir, home); abs != "" {
		e.Abs, e.Text = abs, shownPath(abs, dir, home)
	}
	return e
}

// mountDirs are the folders network shares and removable drives mount in.
// Checking whether a file there exists can hang on a slow or gone mount (an
// automount reaching for a server), so file links under them are left out.
var mountDirs = []string{"/net/", "/Network/", "/Volumes/"}

// onMount says whether abs is under one of mountDirs.
func onMount(abs string) bool {
	return slices.ContainsFunc(mountDirs, func(d string) bool { return strings.HasPrefix(abs, d) })
}

// statFile is os.Stat. Swapped by tests.
var statFile = os.Stat

// existingFiles is es with each file placed (see placeFile), and only the
// files that exist kept. Two links to one file at one line (a/b.go and
// ./a/b.go) become one, seen when the later was.
func existingFiles(es []entry, dir, home string) []entry {
	out := make([]entry, 0, len(es))
	at := map[string]int{}
	for _, e := range es {
		if e.Kind == linkscan.File {
			e = placeFile(e, dir, home)
			if e.Abs == "" || onMount(e.Abs) {
				continue
			}
			if fi, err := statFile(e.Abs); err != nil || fi.IsDir() {
				continue
			}
		}
		if i, ok := at[e.id()]; ok {
			if e.Seen.After(out[i].Seen) {
				out[i] = e
			}
			continue
		}
		at[e.id()] = len(out)
		out = append(out, e)
	}
	return out
}

// openFile opens a file link in the tab's floating space: it writes the
// file to open/<tab>.json, then closes the tab's file space and opens it
// again, so its program starts on the new file. When the file space is
// already open on that file (at any line), it's only shown, so the editor
// isn't hung up and its unsaved edits aren't lost.
func (p *plugin) openFile(tab string, e entry) {
	short := linkscan.Short(linkscan.Link{Text: e.Text, Kind: e.Kind, Line: e.Line})
	if e.Abs == "" {
		p.openFailed(short, "it isn't known where it is")
		return
	}
	if p.dataDir == "" {
		p.openFailed(short, "there's no data folder")
		return
	}
	space := map[string]string{"tab": tab, "space": fileSpace}
	reqFile := filepath.Join(p.dataDir, openDir, tab+".json")
	if slices.Contains(p.tabRecord(tab).Spaces, fileSpace) {
		if last, err := readRequest(reqFile); err == nil && last.Path == e.Abs {
			if err := p.c.call("space/open", space, nil); err != nil {
				p.openFailed(short, err.Error())
			}
			return
		}
	}
	b, err := json.Marshal(openRequest{Path: e.Abs, Line: e.Line})
	if err == nil {
		err = os.MkdirAll(filepath.Join(p.dataDir, openDir), 0o700)
	}
	if err == nil {
		err = writeAtomic(reqFile, b)
	}
	if err != nil {
		p.openFailed(short, err.Error())
		return
	}
	_ = p.c.call("space/close", space, nil) // none open is fine
	if err := p.c.call("space/open", space, nil); err != nil {
		p.openFailed(short, err.Error())
	}
}

// lineEditors are the editors known to take +<line> before a file to open
// it at that line. Others (helix, VS Code) would take it as a file name, so
// they open the file without a line.
var lineEditors = []string{"vi", "vim", "nvim", "view", "nano", "emacs", "emacsclient", "micro", "kak"}

// takesLine says whether program, by its base name, takes +<line>.
func takesLine(program string) bool {
	return slices.Contains(lineEditors, filepath.Base(program))
}

// execProgram replaces this process with argv. Swapped by tests.
var execProgram = run.Exec

// fileProgram is `inout builtin links file`, the file space's program: it
// reads the file its tab is to open from open/<tab>.json and becomes the
// edit program on it, at its line when the program takes one (see
// takesLine), in the tab's folder. The edit setting gives the program;
// left empty, $EDITOR, then vi.
func fileProgram(_ []string, stdin io.Reader, stdout, _ io.Writer) int {
	req, err := readOpenRequest()
	if err == nil {
		// In the tab's folder, as its floating terminal is. A folder
		// that's gone leaves it where it is.
		if dir := os.Getenv("INOUT_SPACE_DIR"); dir != "" {
			_ = os.Chdir(dir)
		}
		argv := run.Editor()
		if req.Line > 0 && takesLine(argv[0]) {
			argv = append(argv, "+"+strconv.Itoa(req.Line))
		}
		err = execProgram(append(argv, req.Path))
	}
	if err != nil {
		// One line, then a key, so the float doesn't flash up and vanish.
		fmt.Fprintf(stdout, "Couldn't open the file: %v. Press any key to close.\n", err)
		run.WaitForKey(stdin)
		return 1
	}
	return 0
}

// readOpenRequest reads the file this space tab's tab is to open.
func readOpenRequest() (openRequest, error) {
	data, owner := os.Getenv("INOUT_PLUGIN_DATA"), os.Getenv("INOUT_SPACE_OWNER")
	if data == "" || owner == "" {
		return openRequest{}, fmt.Errorf("not in a links space tab")
	}
	return readRequest(filepath.Join(data, openDir, filepath.Base(owner)+".json"))
}

// readRequest reads an open/<tab>.json.
func readRequest(path string) (openRequest, error) {
	var req openRequest
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &req)
	}
	if err == nil && req.Path == "" {
		err = fmt.Errorf("no file to open")
	}
	if err != nil {
		return openRequest{}, err
	}
	return req, nil
}
