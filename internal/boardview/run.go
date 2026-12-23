package boardview

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AaronMachin/inout/internal/board"
	"github.com/AaronMachin/inout/internal/client"
	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/tabprog"
)

// callWait is the longest one call waits for the server.
const callWait = 5 * time.Second

// errNoAnswer is what a call the server didn't answer in time is (see
// noAnswerError). The server may have done what it was asked, late.
var errNoAnswer = errors.New("no answer in time")

// Run is `inout board <project id>`, run by the server in the repo's board
// tab. The server knows the project it was last opened from by the tab
// (INOUT_TAB_ID); the id in the command line is the one it started in.
func Run(args []string, getenv func(string) string) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: inout board <project id>")
	}
	tab := getenv("INOUT_TAB_ID")
	if tab == "" {
		return errors.New("inout board runs in a project's board tab, which InOut opens")
	}
	m := New(socketServer{tab: tab}, ColoursFrom(getenv), time.Now)
	m.Vim = vimFrom(paths.Settings())
	m.Drafts = draftDir(filepath.Join(paths.StateDir(), "board-drafts"))
	var at place
	if tabprog.Carried(&at) {
		m.resume(at)
	}
	// The tab closing hangs the program up, which Bubble Tea doesn't listen
	// for, and what was typed last is still to be kept.
	hung := make(chan os.Signal, 1)
	signal.Notify(hung, syscall.SIGHUP)
	defer signal.Stop(hung)
	swap := tabprog.NewSwap(tab, m.carry)
	for {
		p := tabprog.New(swap.Watch(tabprog.WithHints(m, tabprog.SendHints(tab))))
		stop := tabprog.FollowTheme(tab, p)
		ended := make(chan struct{})
		go func() {
			select {
			case <-hung:
				p.Quit()
			case <-ended:
			}
		}()
		_, err := p.Run()
		close(ended)
		stop()
		m.Close()
		if err != nil || !swap.Due() {
			return err
		}
		swap.Go() // it comes back only if it couldn't: the board goes on
	}
}

// vimFrom reads the vim setting from the settings file at path each time it
// is asked, so a change applies to a board that's already open. It's asked at each move
// of the pointer, so the file is only read again once it has changed.
func vimFrom(path string) func() bool {
	var read os.FileInfo
	vim, known := false, false
	return func() bool {
		now, _ := os.Stat(path)
		if same := now != nil && read != nil && os.SameFile(now, read) && now.ModTime().Equal(read.ModTime()) && now.Size() == read.Size(); !known || !same && (now != nil || read != nil) {
			s, _ := settings.Load(path) // the defaults when it can't be read
			vim, known, read = s.Vim, true, now
		}
		return vim
	}
}

// socketServer reaches the board through the server's socket
// (INOUT_SOCKET), as the board tab tab.
type socketServer struct{ tab string }

func (s socketServer) call(op string, args, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	err := client.Call(ctx, op, s.tab, args, out)
	if err != nil && ctx.Err() != nil {
		return noAnswerError{err}
	}
	return err
}

// noAnswerError is a call the server didn't answer in time. It says what
// the call said, so only a caller that asks (errors.Is errNoAnswer) treats
// it differently.
type noAnswerError struct{ err error }

func (e noAnswerError) Error() string      { return e.err.Error() }
func (e noAnswerError) Unwrap() error      { return e.err }
func (noAnswerError) Is(target error) bool { return target == errNoAnswer }

func (s socketServer) List(archived bool) (board.Lanes, error) {
	var lanes board.Lanes
	err := s.call("board-lanes", map[string]any{"archived": archived}, &lanes)
	return lanes, err
}

func (s socketServer) Move(ref, project, column string) (board.Card, error) {
	var card board.Card
	err := s.call("board-move", map[string]any{"id": ref, "project": project, "column": column}, &card)
	return card, err
}

func (s socketServer) Fold(project string, folded bool) error {
	return s.call("board-fold", map[string]any{"project": project, "folded": folded}, nil)
}

func (s socketServer) Add(project, title, notes, column string) (board.Card, error) {
	var card board.Card
	err := s.call("board-add", map[string]any{"project": project, "title": title, "notes": notes, "column": column}, &card)
	return card, err
}

func (s socketServer) Update(id string, column *string, take *bool) (board.Card, error) {
	var card board.Card
	err := s.call("board-update", updateArgs(id, column, take), &card)
	return card, err
}

func (s socketServer) Edit(id string, was board.Text, title, notes *string) (board.Card, error) {
	var card board.Card
	err := s.call("board-update", editArgs(id, was, title, notes), &card)
	return card, err
}

func (s socketServer) Delete(id string) error {
	return s.call("board-delete", map[string]any{"id": id}, nil)
}

func (s socketServer) Send(id string) (board.Sent, error) {
	var card board.Sent
	err := s.call("board-send", map[string]any{"id": id}, &card)
	return card, err
}

func (s socketServer) EscUnused() error { return s.call("esc-unused", nil, nil) }

// updateArgs are the arguments of board-update: the id and only the fields
// that are set, so the server leaves the others as they are.
func updateArgs(id string, column *string, take *bool) map[string]any {
	args := map[string]any{"id": id}
	if column != nil {
		args["column"] = *column
	}
	if take != nil {
		args["take"] = *take
	}
	return args
}

// editArgs are those for a change to what the card says, made to one that
// said was.
func editArgs(id string, was board.Text, title, notes *string) map[string]any {
	args := map[string]any{"id": id, "was": was}
	if title != nil {
		args["title"] = *title
	}
	if notes != nil {
		args["notes"] = *notes
	}
	return args
}
