// Package clipboard copies text to the system clipboard with whichever tool
// the machine has: pbcopy on macOS, wl-copy, xclip or xsel on Linux.
package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/starting"
)

// ErrNoTool is returned by Copy when the machine has no tool to copy with.
var ErrNoTool = errors.New("no clipboard tool: install wl-clipboard (Wayland) or xclip (X11)")

const (
	// copyWait is the longest Copy and Paste wait for the tool.
	copyWait = 2*time.Second + starting.Stall
	// outputWait is how long they then wait for its output to close.
	outputWait = 2 * time.Second
)

// Way is the command to copy with, or nil when there isn't one. goos is the
// operating system, getenv reads the environment and lookPath finds a program
// on PATH.
func Way(goos string, getenv func(string) string, lookPath func(string) (string, error)) []string {
	if goos == "darwin" {
		return []string{"pbcopy"}
	}
	has := func(name string) bool {
		_, err := lookPath(name)
		return err == nil
	}
	if getenv("WAYLAND_DISPLAY") != "" && has("wl-copy") {
		return []string{"wl-copy"}
	}
	if getenv("DISPLAY") != "" {
		if has("xclip") {
			return []string{"xclip", "-selection", "clipboard"}
		}
		if has("xsel") {
			return []string{"xsel", "--clipboard", "--input"}
		}
	}
	return nil
}

// Copy puts text on the clipboard. wl-copy and xclip leave a process behind
// that holds the clipboard, so the tool's output isn't captured: Run would
// otherwise wait for that process to exit. It gives up after copyWait.
func Copy(text string) error {
	way := Way(runtime.GOOS, os.Getenv, exec.LookPath)
	if way == nil {
		return ErrNoTool
	}
	ctx, cancel := context.WithTimeout(context.Background(), copyWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, way[0], way[1:]...)
	cmd.Stdin = strings.NewReader(text)
	defer perflog.Ran("clipboard")()
	cmd.WaitDelay = outputWait
	return cmd.Run()
}

// PasteWay is the command that gives what's on the clipboard, or nil when
// there isn't one.
func PasteWay(goos string, getenv func(string) string, lookPath func(string) (string, error)) []string {
	if goos == "darwin" {
		return []string{"pbpaste"}
	}
	has := func(name string) bool {
		_, err := lookPath(name)
		return err == nil
	}
	if getenv("WAYLAND_DISPLAY") != "" && has("wl-paste") {
		return []string{"wl-paste", "--no-newline"}
	}
	if getenv("DISPLAY") != "" {
		if has("xclip") {
			return []string{"xclip", "-selection", "clipboard", "-o"}
		}
		if has("xsel") {
			return []string{"xsel", "--clipboard", "--output"}
		}
	}
	return nil
}

// Paste is the text on the clipboard. It gives up after copyWait.
func Paste() (string, error) {
	way := PasteWay(runtime.GOOS, os.Getenv, exec.LookPath)
	if way == nil {
		return "", ErrNoTool
	}
	ctx, cancel := context.WithTimeout(context.Background(), copyWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, way[0], way[1:]...)
	defer perflog.Ran("clipboard")()
	// Without a language pbpaste turns anything past ASCII into ?.
	cmd.Env = append(os.Environ(), "LC_CTYPE=UTF-8")
	cmd.WaitDelay = outputWait
	out, err := cmd.Output()
	return string(out), err
}
