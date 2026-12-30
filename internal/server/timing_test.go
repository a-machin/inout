package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/claude"
	inout "github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/perflog"
	"github.com/AaronMachin/inout/internal/protocol"
)

// Everything the server times is written, with a marked word given to it in
// every way there is, and the word isn't in the log.
func TestTheLogOfSlowMomentsNeverHasWhatWasSaid(t *testing.T) {
	const word = "xyzzyplugh"
	dir := setup(t)
	logs := t.TempDir()
	l := perflog.New(perflog.Options{Dir: logs, Who: perflog.Server, All: true})
	t.Cleanup(perflog.Use(l))
	runServer(t, dir)
	cwd := filepath.Join(t.TempDir(), word)
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	c := dial(t)
	c.hello()
	c.send(protocol.Message{Type: protocol.TypeNew, Kind: "shell", Cwd: cwd})
	var id string
	eventually(t, 10*time.Second, "the tab", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.tabs) > 0 {
			id = c.tabs[0].ID
		}
		return id != ""
	})
	c.send(protocol.Message{Type: protocol.TypeShow, Shown: []protocol.ShownTab{{Tab: id, Cols: 80, Rows: 24}}, Focused: id})
	c.send(protocol.Message{Type: protocol.TypeRename, Tab: id, Name: word})
	c.send(protocol.Message{Type: protocol.TypePaste, Tab: id, Text: "echo " + word})
	for _, r := range word {
		c.send(protocol.Message{Type: protocol.TypeKey, Tab: id, Key: &protocol.Key{Code: r, Text: string(r)}})
	}
	c.send(protocol.Message{Type: protocol.TypeFind, ID: word, Text: word})
	c.send(protocol.Message{Type: protocol.TypeNewProject, Name: word})
	c.send(protocol.Message{Type: word, ID: word, Text: word})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	callsFrom(t, programOf(t, id))
	inout.Call(ctx, word, word, nil, nil)
	inout.Call(ctx, "look", id, map[string]string{"text": word}, nil)
	inout.Call(ctx, "hook", id, hookArgs{PID: os.Getpid(), Event: claude.Event{Name: "UserPromptSubmit", Prompt: word, Cwd: cwd}}, nil)
	inout.Call(ctx, "new-tab", id, newTabArgs{Kind: "shell", Cwd: cwd, Argv: []string{"/bin/echo", word}, Name: word, Group: word}, nil)
	eventually(t, 10*time.Second, "the word on screen", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return strings.Contains(strings.Join(c.screens[id], ""), word)
	})
	// Some of it is done to one side, git's lookup for one.
	wants := []string{"message key", "message paste", "message other", "call hook", "call look", "event output", "typed key", "typed paste", "screen", "send tabs", "send screen", "command git", "lock"}
	var list []perflog.Entry
	eventually(t, 10*time.Second, "all of it to be timed", func() bool {
		l.Flush()
		var err error
		if list, err = perflog.Load(logs, time.Time{}, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return !slices.ContainsFunc(wants, func(want string) bool {
			return !slices.ContainsFunc(list, func(e perflog.Entry) bool { return e.What == want || e.What+" "+e.Name == want })
		})
	})
	for _, e := range list {
		if line, _ := json.Marshal(e); strings.Contains(string(line), word) {
			t.Errorf("it has the word: %s", line)
		}
	}
}

// What a slow part of the server costs a window is in the log under what was
// slow, not only as something slow.
func TestASlowCallIsNamed(t *testing.T) {
	logs := t.TempDir()
	l := perflog.New(perflog.Options{Dir: logs, Who: perflog.Server})
	t.Cleanup(perflog.Use(l))
	s := &Server{slowCall: time.Second, calls: map[string]callHandler{"dawdle": func(string, json.RawMessage) (any, error) {
		time.Sleep(perflog.Call.Slow())
		return nil, nil
	}}}
	s.call(protocol.Message{Op: "dawdle"})
	l.Flush()
	list, _ := perflog.Load(logs, time.Time{}, time.Now().Add(time.Hour))
	if len(list) != 1 || list[0].What != "call" || list[0].Name != "dawdle" || list[0].Ms < 250 {
		t.Errorf("%+v", list)
	}
}
