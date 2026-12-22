package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func keyPress(s string) tea.KeyPressMsg {
	if s == "enter" {
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

// fakeSocket is a stand-in for INOUT_SOCKET: it answers one call with ok and
// passes on what it was sent.
func fakeSocket(t *testing.T) (path string, got chan map[string]any) {
	t.Helper()
	path = filepath.Join(shortDir(t), "s")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan map[string]any, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(c).ReadBytes('\n')
			var m map[string]any
			json.Unmarshal(line, &m)
			got <- m
			c.Write([]byte(`{"type":"reply","data":"ok"}` + "\n"))
			c.Close()
		}
	}()
	return path, got
}

func TestPaneGoTo(t *testing.T) {
	sock, got := fakeSocket(t)
	m := newPane(paneConfig{Socket: sock, Tab: "cccc"})
	var model tea.Model = m
	model, _ = model.Update(snapshotMsg{Tabs: []paneTab{
		{ID: "aaaa", Number: 1, Name: "api", Count: 3},
		{ID: "bbbb", Number: 2, Name: "web", Count: 7},
	}, Focused: "aaaa"})
	model, _ = model.Update(keyPress("j"))
	_, cmd := model.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("enter did nothing")
	}
	done := cmd()
	if d, ok := done.(gotoDone); !ok || d.Err != nil {
		t.Fatalf("goto finished with %#v", done)
	}
	select {
	case call := <-got:
		args, _ := call["args"].(map[string]any)
		if call["type"] != "call" || call["op"] != "goto" || call["caller"] != "cccc" || args["id"] != "bbbb" {
			t.Errorf("the socket was sent %v", call)
		}
	case <-time.After(time.Second):
		t.Fatal("nothing reached the socket")
	}
}

func TestPaneMovesAndMarksFocused(t *testing.T) {
	m := newPane(paneConfig{})
	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	if v := model.View().Content; !strings.Contains(v, "Waiting for tally") {
		t.Errorf("before any snapshot: %q", v)
	}
	model, _ = model.Update(snapshotMsg{Tabs: []paneTab{
		{ID: "aaaa", Number: 1, Name: "api", Count: 3},
		{ID: "bbbb", Number: 2, Name: "web", Count: 7},
	}, Focused: "bbbb"})
	view := model.View().Content
	if !strings.Contains(view, "api") || !strings.Contains(view, "7") {
		t.Errorf("view = %q", view)
	}
	var web string
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "web") {
			web = line
		}
	}
	if !strings.Contains(web, "●") {
		t.Errorf("the focused tab isn't marked: %q", web)
	}
	// k at the top and j at the bottom stay put.
	model, _ = model.Update(keyPress("k"))
	model, _ = model.Update(keyPress("j"))
	model, _ = model.Update(keyPress("j"))
	if c := model.(paneModel).cursor; c != 1 {
		t.Errorf("cursor = %d", c)
	}
}

func TestPanelSocketSendsSnapshots(t *testing.T) {
	dir := shortDir(t)
	h := startHost(t, dir, []map[string]any{tabA, tabB})
	h.stop("aaaa")
	h.waitFor("a turn", func() bool { b, _, _ := h.decorated("aaaa", "tab.badge"); return b == "#1" })

	var c net.Conn
	var err error
	for range 200 {
		if c, err = net.Dial("unix", filepath.Join(dir, "panel.sock")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := bufio.NewReader(c)
	read := func() snapshotMsg {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(10 * time.Second))
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var s snapshotMsg
		if err := json.Unmarshal(line, &s); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		return s
	}
	first := read()
	if len(first.Tabs) != 2 || first.Tabs[0].ID != "aaaa" || first.Tabs[0].Count != 1 || first.Tabs[0].Name != "api" {
		t.Errorf("first snapshot = %+v", first)
	}
	h.notify("window/focus", map[string]any{"window": "w", "tab": "bbbb"})
	if s := read(); s.Focused != "bbbb" {
		t.Errorf("after window/focus = %+v", s)
	}
	h.stop("bbbb")
	if s := read(); len(s.Tabs) != 2 || s.Tabs[1].Count != 1 {
		t.Errorf("after a stop = %+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "panel.sock")); err != nil {
		t.Error(err)
	}
}

func TestPaneWithNoTabsDoesNothingOnEnter(t *testing.T) {
	sock, got := fakeSocket(t)
	var model tea.Model = newPane(paneConfig{Socket: sock, Tab: "cccc"})
	model, _ = model.Update(snapshotMsg{Tabs: []paneTab{}})
	model, _ = model.Update(keyPress("j"))
	model, _ = model.Update(keyPress("k"))
	if c := model.(paneModel).cursor; c != 0 {
		t.Errorf("cursor = %d", c)
	}
	if _, cmd := model.Update(keyPress("enter")); cmd != nil {
		t.Error("enter with no tabs did something")
	}
	select {
	case c := <-got:
		t.Errorf("a call reached the socket: %v", c)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPaneQuits(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{keyPress("q"), {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := newPane(paneConfig{}).Update(k)
		if cmd == nil {
			t.Fatalf("%v didn't quit", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%v gave %T", k, cmd())
		}
	}
}

func TestPaneSelectedRowSpansTheWholeRow(t *testing.T) {
	var model tea.Model = newPane(paneConfig{Colour: map[string]string{"selected": "#112233", "accent": "#aabbcc", "text": "#ffffff"}})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 30, Height: 5})
	model, _ = model.Update(snapshotMsg{Tabs: []paneTab{{ID: "a", Number: 1, Name: "api", Count: 3}}, Focused: "a"})
	row := strings.Split(model.View().Content, "\n")[0]
	// Each piece of the row (padding, mark, name and count) carries the
	// selected background itself, so nothing cuts it short.
	if n := strings.Count(row, "48;2;17;34;51"); n != 3 {
		t.Errorf("%d pieces carry the selected background, want 3: %q", n, row)
	}
}

// A harness has no number in InOut's window, so it has none here.
func TestNumbered(t *testing.T) {
	if got := numbered(0, "Harness"); got != "Harness" {
		t.Errorf("a harness is %q", got)
	}
	if got := numbered(2, "web"); got != "2 web" {
		t.Errorf("tab 2 is %q", got)
	}
}
