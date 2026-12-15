package forumview

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/AaronMachin/inout/internal/client"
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
	_, err := tea.NewProgram(New(socketServer{tab: tab}, ColoursFrom(getenv))).Run()
	return err
}

// socketServer reaches the forum through the server's socket
// (INOUT_SOCKET), as the forum tab tab.
type socketServer struct{ tab string }

func (s socketServer) Read(since string) ([]work.Post, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var posts []work.Post
	err := client.Call(ctx, "forum-read", s.tab, map[string]string{"since": since}, &posts)
	return posts, err
}

func (s socketServer) Post(kind, text string, affects []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	return client.Call(ctx, "forum-post", s.tab, map[string]any{"kind": kind, "text": text, "affects": affects}, nil)
}

// OpenSpace isn't available yet: the server has no call for it.
func (s socketServer) OpenSpace(plugin, space, arg string) error {
	return errors.New("space-open isn't available yet")
}

func (s socketServer) ProjectPath() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var path string
	err := client.Call(ctx, "project-path", s.tab, nil, &path)
	return path, err
}
