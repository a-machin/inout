package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// recipes is the made-up app in the README's GIFs.
var recipes = demo{
	projects: []demoProject{
		{Name: "Recipe app", For: "Recipes you can cook with what you have.", Shape: "planned", Cwd: "repos/recipe-app", Main: "demo:done::18",
			Sessions: []demoSession{
				{Title: "Search by ingredient", Cwd: "repos/recipe-app-search", Scenario: "demo:story:search:38\nlet people find a recipe by what's in the fridge"},
				{Title: "Photo upload", Cwd: "repos/recipe-app-photos", Scenario: "demo:story:photos:41\nmake the photos load faster"},
				{Title: "Login page", Cwd: "repos/recipe-app-login", Scenario: "demo:story:login:27\nkeep people signed in for a week"},
				{Title: "Weekly planner", Cwd: "repos/recipe-app-planner", Scenario: "demo:story:planner:19\nplan a week of dinners"},
			}},
		{Name: "Garden notes", For: "What to do in the garden, and when.", Shape: "single", Cwd: "repos/garden-notes", Main: "demo:done::26",
			Sessions: []demoSession{{Title: "Frost warnings", Cwd: "repos/garden-notes", Scenario: "demo:story:frost:29\nwarn me the evening before a frost"}}},
	},
	repos:     []string{"recipe-app", "garden-notes"},
	worktrees: []demoTree{{"recipe-app", "search"}, {"recipe-app", "photos"}, {"recipe-app", "login"}, {"recipe-app", "planner"}},
}

// step is one thing that happens in a scene, at its time from the start. Keys
// go to the terminal as if typed, Tell tells that session's story to go on, and
// Caption is what's written under the picture from then on.
type step struct {
	At      time.Duration
	Keys    string
	Tell    string
	Caption string
}

// scene is one GIF: the session it starts in and what happens.
type scene struct {
	In     *demo // kitchen when it's left out
	Start  string
	Steps  []step
	Length time.Duration
}

// How a terminal that tells every key apart sends these.
const (
	ctrlShiftG = "\x1b[103;6u"
	ctrlShiftD = "\x1b[100;6u"
	ctrlShiftS = "\x1b[115;6u"
	ctrlAltP   = "\x1b[112;7u"
	ctrlB      = "\x02"
	enter      = "\r"
)

const sec = time.Second

func at(s float64) time.Duration { return time.Duration(s * float64(sec)) }

var scenes = map[string]scene{
	"needs-you": {Start: "Search by ingredient", Length: at(11.5), Steps: []step{
		{Caption: "Four agents working at once"},
		{At: at(2), Tell: "Login page"},
		{At: at(2.3), Caption: "One needs you, so it turns purple"},
		{At: at(5.2), Keys: ctrlShiftG, Caption: "ctrl+shift+g takes you to it"},
		{At: at(8), Keys: "1", Caption: "Answer, and it carries on"},
	}},
	"answer": {Start: "Search by ingredient", Length: at(14.5), Steps: []step{
		{Caption: "An agent has a question for you"},
		{At: at(0.5), Tell: "Search by ingredient"},
		{At: at(3), Keys: ctrlShiftD, Caption: "ctrl+shift+d opens it"},
		{At: at(6.3), Keys: enter, Caption: "enter sends the answer, after 5 seconds to undo"},
		{At: at(11.5), Caption: "The agent gets it and carries on"},
	}},
	"close": {Start: "Photo upload", Length: at(12), Steps: []step{
		{Tell: "Photo upload", Caption: "An agent is in the middle of a long job"},
		{At: at(3), Keys: ctrlB + "d", Caption: "ctrl+b then d closes the window"},
		{At: at(5), Caption: "The agent carries on without it"},
		{At: at(6.5), Keys: "i"}, {At: at(6.65), Keys: "n"}, {At: at(6.8), Keys: "o"}, {At: at(6.95), Keys: "u"}, {At: at(7.1), Keys: "t"},
		{At: at(7.6), Keys: enter, Caption: "Open it again: it's done, and wants a yes"},
	}},
	"find": {Start: "Search by ingredient", Length: at(9), Steps: []step{
		{Caption: "Find anything by typing a bit of it"},
		{At: at(1.5), Keys: ctrlAltP, Caption: "ctrl+alt+p, then type"},
		{At: at(3), Keys: "f"}, {At: at(3.25), Keys: "r"}, {At: at(3.5), Keys: "o"}, {At: at(3.75), Keys: "s"}, {At: at(4), Keys: "t"},
		{At: at(6), Keys: enter, Caption: "enter takes you there"},
	}},
}

// ready is on the screen once a scene is set up, for vhs to wait for.
const ready = "STAGE-READY"

// stage runs a shell with InOut in it, in this terminal, fills it, and plays
// the scene called name. A first space from the terminal clears the screen for
// the picture, and a second starts the scene.
func stage(name string) error {
	sc, ok := scenes[name]
	if !ok {
		return fmt.Errorf("no scene called %q", name)
	}
	if was, err := term.MakeRaw(os.Stdin.Fd()); err == nil {
		defer term.Restore(os.Stdin.Fd(), was)
	}
	w, h, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return err
	}
	size := &pty.Winsize{Cols: uint16(w), Rows: uint16(h)}
	cmd := exec.Command("/bin/sh")
	cmd.Env = append(os.Environ(), "PS1=$ ", "ENV=")
	cmd.Dir = os.Getenv("HOME")
	tty, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return err
	}
	go io.Copy(os.Stdout, tty)
	spaces := make(chan struct{}, 4)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			if string(buf[:n]) == " " {
				spaces <- struct{}{}
				continue
			}
			tty.Write(buf[:n]) // the terminal's answers to what InOut asks it
		}
	}()
	send := func(keys string) { io.WriteString(tty, keys) }
	send("clear; inout" + enter)
	tabs, err := fill(recipes)
	if err != nil {
		return err
	}
	// To the session the scene starts in, as a user would go.
	send(ctrlAltP)
	time.Sleep(sec)
	send(sc.Start)
	time.Sleep(2 * sec)
	send(enter)
	// What popped up while the sessions started goes, and so does the line that
	// says they were just opened, which stays for a minute.
	time.Sleep(65 * sec)
	fmt.Printf("\x1b[1;1H%s", ready)
	<-spaces
	// A change of size has InOut draw all of itself again.
	pty.Setsize(tty, &pty.Winsize{Cols: uint16(w), Rows: uint16(h - 1)})
	time.Sleep(300 * time.Millisecond)
	pty.Setsize(tty, size)
	<-spaces
	start := time.Now()
	for _, s := range sc.Steps {
		time.Sleep(time.Until(start.Add(s.At)))
		if s.Tell != "" {
			if err := writeCommand(tabs[s.Tell], "go", ""); err != nil {
				return err
			}
		}
		if s.Keys != "" {
			send(s.Keys)
		}
	}
	<-spaces // vhs is done
	return nil
}

// fill seeds the throwaway once its InOut answers, and gives its sessions' tabs
// by title. What it says goes in a file, as the screen is InOut's.
func fill(d demo) (map[string]string, error) {
	log, err := os.Create(filepath.Join(os.Getenv("INOUT_STATE_DIR"), "seed-demo.log"))
	if err != nil {
		return nil, err
	}
	defer log.Close()
	for end := time.Now().Add(30 * sec); ; time.Sleep(sec / 2) {
		if _, err := snapshot(); err == nil {
			break
		} else if time.Now().After(end) {
			return nil, err
		}
	}
	s, err := seed(log, d)
	if err != nil {
		fmt.Fprintln(log, err)
		return nil, err
	}
	return s.keys, nil
}

// captions writes the ffmpeg filter that puts scene's captions in a band under
// the picture, in letters of the given size. Their words go in files in dir, so
// none has to be quoted for ffmpeg.
func captions(w io.Writer, name, size, dir string) error {
	sc, ok := scenes[name]
	if !ok {
		return fmt.Errorf("no scene called %q", name)
	}
	px, err := strconv.Atoi(size)
	if err != nil || px < 1 {
		return errors.New("the font size is a whole number")
	}
	band := px * 9 / 4
	filters := []string{fmt.Sprintf("pad=iw:ih+%d:0:0:color=0x1a1c28", band)}
	var said []step
	for _, s := range sc.Steps {
		if s.Caption != "" {
			said = append(said, s)
		}
	}
	font := ""
	if f := os.Getenv("CAPTION_FONT"); f != "" {
		font = "fontfile=" + f + ":"
	}
	for i, s := range said {
		until := sc.Length + sec
		if i+1 < len(said) {
			until = said[i+1].At
		}
		file := filepath.Join(dir, fmt.Sprintf("caption-%d.txt", i))
		if err := os.WriteFile(file, []byte(s.Caption), 0o600); err != nil {
			return err
		}
		filters = append(filters, fmt.Sprintf("drawtext=%stextfile=%s:expansion=none:fontsize=%d:fontcolor=0xd7d9e6:x=(w-text_w)/2:y=h-%d+(%d-text_h)/2:enable='gte(t,%.2f)*lt(t,%.2f)'",
			font, file, px, band, band, s.At.Seconds(), until.Seconds()))
	}
	fmt.Fprintln(w, strings.Join(filters, ","))
	return nil
}

// sceneLength is how many seconds of scene to record.
func sceneLength(name string) (float64, error) {
	sc, ok := scenes[name]
	if !ok {
		return 0, fmt.Errorf("no scene called %q", name)
	}
	return sc.Length.Seconds(), nil
}
