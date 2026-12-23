package forumview

import (
	"context"
	"errors"
	"time"

	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/tabprog"
	"github.com/AaronMachin/inout/internal/work"
)

// callWait is the longest one read or post waits for the server.
const callWait = 5 * time.Second

// Run is `inout forum <project id>`, run by the server in the project's
// forum tab. The server knows the project from the tab (INOUT_TAB_ID); the
// id in the command line says which forum the program holds.
func Run(args []string, getenv func(string) string) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: inout forum <project id>")
	}
	tab := getenv("INOUT_TAB_ID")
	if tab == "" {
		return errors.New("inout forum runs in a project's forum tab, which InOut opens")
	}
	m := New(socketServer{tab: tab}, ColoursFrom(getenv))
	m.Vim = vimFrom(paths.Settings())
	var at place
	if tabprog.Carried(&at) {
		m.resume(at)
	}
	swap := tabprog.NewSwap(tab, m.carry)
	for {
		p := tabprog.New(swap.Watch(tabprog.WithHints(m, tabprog.SendHints(tab))))
		stop := tabprog.FollowTheme(tab, p)
		_, err := p.Run()
		stop()
		if err != nil || !swap.Due() {
			return err
		}
		swap.Go() // it comes back only if it couldn't: the forum goes on
	}
}

// vimFrom reads the vim setting from the settings file at path each time it
// is asked, so a change applies to a forum that's already open.
func vimFrom(path string) func() bool {
	return func() bool {
		s, _ := settings.Load(path) // the defaults when it can't be read
		return s.Vim
	}
}

// socketServer reaches the forum through the server's socket
// (INOUT_SOCKET), as the forum tab tab.
type socketServer struct{ tab string }

func (s socketServer) Read(since string) (work.ForumView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var got work.ForumView
	err := client.Call(ctx, "forum-view", s.tab, map[string]string{"since": since}, &got)
	return got, err
}

func (s socketServer) Post(kind, text string, affects []string, replyTo string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var said string
	err := client.Call(ctx, "forum-post", s.tab, map[string]any{"kind": kind, "text": text, "affects": affects, "replyTo": replyTo}, &said)
	return said, err
}

// OpenSpace asks the server to open plugin's space over this tab, in the
// window showing it. arg is sent for a space that takes one, though none does
// yet (the decisions overlay opens as it is).
func (s socketServer) OpenSpace(plugin, space, arg string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return client.Call(ctx, "space-open", s.tab, map[string]string{"plugin": plugin, "space": space, "arg": arg}, nil)
}

func (s socketServer) ProjectPath() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var path string
	err := client.Call(ctx, "project-path", s.tab, nil, &path)
	return path, err
}

func (s socketServer) EscUnused() error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return client.Call(ctx, "esc-unused", s.tab, nil, nil)
}
