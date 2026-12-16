package view

// This file is the program as InOut runs it, reaching InOut through its
// socket, and the browser and clipboard it uses.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/AaronMachin/inout/internal/builtin/notes/notesfile"
	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/clipboard"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/tabprog"
)

// callWait is the longest one call to InOut waits.
const callWait = 5 * time.Second

// Run is the record program, run by InOut as the ✳ Claude tab of the tab
// INOUT_SPACE_OWNER, with env its environment.
func Run(env func(string) string) int {
	tab := env("INOUT_TAB_ID")
	owner := env("INOUT_SPACE_OWNER")
	if owner == "" {
		owner = tab
	}
	o := Options{Owner: owner, DataDir: env("INOUT_PLUGIN_DATA"), Settings: currentSettings}
	o.Vim, o.AskHours = currentSettings()
	src := socketSource{tab: tab, owner: owner, data: o.DataDir}
	if _, err := tabprog.New(New(src, ColoursFrom(env), o)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// currentSettings is the vim and "Asks close after" settings now. A
// settings file that can't be read gives the defaults.
func currentSettings() (vim bool, askHours int) {
	s, _ := settings.Load(paths.Settings())
	return s.Vim, hoursOf(s)
}

// hoursOf is the "Asks close after" setting.
func hoursOf(s settings.Settings) int {
	var own struct{ AskHours int }
	json.Unmarshal(s.Plugins["notes"], &own)
	return own.AskHours
}

// socketSource reaches InOut through its socket (INOUT_SOCKET) as the
// space tab tab, and the Ask in owner through the main process's socket in
// data.
type socketSource struct{ tab, owner, data string }

func (s socketSource) NotesPath() (string, error) { return notesfile.Find(s.tab) }

func (s socketSource) Tabs() ([]Tab, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var tabs []Tab
	err := inout.Call(ctx, "list", s.tab, nil, &tabs)
	return tabs, err
}

func (s socketSource) Goto(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return inout.Call(ctx, "goto", s.tab, map[string]string{"id": id}, nil)
}

func (s socketSource) Ask(text string) error { return SendFollowUp(s.data, s.owner, text) }

// openURL opens a link in the browser. Swapped by tests.
var openURL = func(url string) error {
	cmd := exec.Command(opener(runtime.GOOS), url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// opener is the program that opens a link on goos.
func opener(goos string) string {
	if goos == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// copyText puts text on the clipboard. Swapped by tests.
var copyText = clipboard.Copy
