// Command seed-demo fills a throwaway InOut with the canvas's example
// (S01, S04, S05): projects in several repos, sessions working, needing
// A, flagged and done, forum posts and session records. Run as claude, the
// same program is the fake Claude those sessions run, which drives every
// state through real `inout hook` calls.
//
//	seed-demo fakebin <dir>     put claude and seed-demo in <dir>/fakebin and print that folder
//	seed-demo                   fill the throwaway
//	seed-demo state <key|tab id> <needs-you|flagged|working|done> [text]
//	seed-demo tool <key|tab id> <name> <json>   have that tab's fake Claude call an inout mcp tool
//	seed-demo stage <scene>     play one of the README's GIFs (see scripts/gifs)
//	seed-demo record <scene> <columns> <rows> <file>   play the web page's scene and write what the window showed (see scripts/site-screens)
//	seed-demo captions <scene> <font size> <dir>   the ffmpeg filter that writes that scene's captions
//	seed-demo dump              print the throwaway's session and project facts as JSON
//
// Everything but fakebin refuses unless INOUT_STATE_DIR, INOUT_CONFIG_DIR
// and INOUT_DECISIONS_DIR name a throwaway's folders and INOUT_SOCKET is
// empty (see guard).
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const usage = `usage: seed-demo fakebin <dir>
       seed-demo
       seed-demo state <key|tab id> <needs-you|flagged|working|done> [text]
       seed-demo tool <key|tab id> <name> <json>
       seed-demo stage <scene>
       seed-demo record <scene> <columns> <rows> <file>
       seed-demo captions <scene> <font size> <dir>
       seed-demo dump`

func main() {
	home, _ := os.UserHomeDir()
	if filepath.Base(os.Args[0]) == "claude" {
		os.Exit(runFake(os.Args[1:], os.Getenv, home))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, home))
}

func run(args []string, stdout, stderr io.Writer, home string) int {
	fail := func(err error) int {
		fmt.Fprintln(stderr, "seed-demo:", err)
		return 1
	}
	if len(args) > 0 && args[0] == "fakebin" {
		if len(args) != 2 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		dir, err := fakebin(args[1])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, dir)
		return 0
	}
	// These only say what's in a scene, and touch no InOut.
	if len(args) == 2 && args[0] == "length" {
		n, err := sceneLength(args[1])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, n)
		return 0
	}
	if len(args) == 4 && args[0] == "captions" {
		if err := captions(stdout, args[1], args[2], args[3]); err != nil {
			return fail(err)
		}
		return 0
	}
	if err := guard(os.Getenv, home); err != nil {
		return fail(err)
	}
	var err error
	switch {
	case len(args) == 0:
		_, err = seed(stdout, canvas)
	case args[0] == "stage" && len(args) == 2:
		err = stage(args[1])
	case args[0] == "record" && len(args) == 5:
		var cols, rows int
		if _, err = fmt.Sscan(args[2]+" "+args[3], &cols, &rows); err != nil {
			break
		}
		var f *os.File
		if f, err = os.Create(args[4]); err != nil {
			break
		}
		err = errors.Join(record(args[1], cols, rows, f), f.Close())
	case args[0] == "dump" && len(args) == 1:
		err = dump(stdout)
	case args[0] == "state" && len(args) >= 3:
		err = flipState(stdout, args[1], args[2], strings.Join(args[3:], " "))
	case args[0] == "tool" && len(args) == 4:
		err = callTool(stdout, args[1], args[2], args[3])
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err != nil {
		return fail(err)
	}
	return 0
}

// fakebin puts this program in <dir>/fakebin as seed-demo and as claude
// (copies, not links, so the fake runs under the name claude) and gives
// the folder. A copy already there is left as it is.
func fakebin(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	bin := filepath.Join(abs, "fakebin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	for _, name := range []string{"seed-demo", "claude"} {
		path := filepath.Join(bin, name)
		if same(self, path) {
			continue
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, data, 0o755); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, path); err != nil {
			return "", err
		}
	}
	return bin, nil
}

// same reports whether a and b are the same file.
func same(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}
