package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
)

// ErrNoServer is what Call returns when nothing answers on the socket.
var ErrNoServer = errors.New("no InOut server is running")

// callDialWait is the longest Call spends connecting, whatever ctx allows.
const callDialWait = time.Second

// socket is the server's socket for a command: INOUT_SOCKET, which every
// tab is given, so a command reaches the server that started its tab, or
// else the usual one.
func socket() string {
	if s := os.Getenv("INOUT_SOCKET"); s != "" {
		return s
	}
	return paths.Socket()
}

// dial connects to the server for a call. With none answering it's ErrNoServer,
// and when it's a different InOut's from the one the rest of the environment is
// for, ErrTwoInOuts.
func dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: callDialWait}
	nc, err := d.DialContext(ctx, "unix", socket())
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w (%v)", ErrNoServer, err)
	}
	if err := oneInOut(); err != nil {
		nc.Close()
		return nil, err
	}
	return nc, nil
}

// Call asks the server to do op for the tab caller, with args (anything
// that encodes as JSON, or nil), and decodes the answer into out (unless
// out is nil). It never starts a server: with none answering it returns
// ErrNoServer, and ErrTwoInOuts when it isn't clear which InOut is meant. An op
// that fails returns its error text as the error.
func Call(ctx context.Context, op, caller string, args, out any) error {
	return CallOver(ctx, dialServer, op, caller, args, out)
}

func dialServer(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: callDialWait}
	return d.DialContext(ctx, "unix", socket())
}

// CallOver is Call over a connection that dial makes, for a caller that reaches
// the server some other way than its socket.
func CallOver(ctx context.Context, dial func(context.Context) (net.Conn, error), op, caller string, args, out any) error {
	m := protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller}
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		m.Args = b
	}
	nc, err := dial(ctx)
	if err != nil {
		return err
	}
	defer nc.Close()
	stop := context.AfterFunc(ctx, func() { nc.SetDeadline(time.Now()) })
	defer stop()
	if err := protocol.NewEncoder(nc).Send(m); err != nil {
		return fmt.Errorf("sending %s to the server: %w", op, err)
	}
	reply, err := protocol.NewDecoder(nc).Next()
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the server didn't answer %s in time", op)
		}
		return fmt.Errorf("the server didn't answer %s: %w", op, err)
	}
	switch {
	case reply.Type == protocol.TypeError:
		// A server from before calls existed.
		return fmt.Errorf("the server refused %s: %s", op, reply.Text)
	case reply.Type != protocol.TypeReply:
		return fmt.Errorf("the server answered %s with %q, not a reply", op, reply.Type)
	case reply.Error != "":
		return errors.New(reply.Error)
	}
	if out != nil && len(reply.Data) > 0 {
		if err := json.Unmarshal(reply.Data, out); err != nil {
			return fmt.Errorf("reading the server's answer to %s: %w", op, err)
		}
	}
	return nil
}

// WatchError is the server ending a Watch with an error message: Text is
// what it said, such as why it is closing the connection.
type WatchError struct{ Text string }

func (e *WatchError) Error() string { return e.Text }

// Watch makes the call op for the tab caller, with args, and keeps the
// connection open, passing each message the server sends to each (what the
// call answers with, then whatever it sends later) until the server closes
// it. It returns nil when the server closes the connection without a word
// (InOut going away), a *WatchError when it sends an error message, each's
// error if each fails, or ctx's error if ctx ends first. Like Call it never
// starts a server: with none answering it returns ErrNoServer, and like Call
// it can return ErrTwoInOuts.
func Watch(ctx context.Context, caller, op string, args any, each func(protocol.Message) error) error {
	m := protocol.Message{Type: protocol.TypeCall, Op: op, Caller: caller}
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		m.Args = b
	}
	nc, err := dial(ctx)
	if err != nil {
		return err
	}
	defer nc.Close()
	stop := context.AfterFunc(ctx, func() { nc.SetDeadline(time.Now()) })
	defer stop()
	if err := protocol.NewEncoder(nc).Send(m); err != nil {
		return fmt.Errorf("sending %s to the server: %w", op, err)
	}
	dec := protocol.NewDecoder(nc)
	for {
		reply, err := dec.Next()
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("reading from the server for %s: %w", op, err)
		case reply.Type == protocol.TypeError:
			return &WatchError{Text: reply.Text}
		case reply.Type == protocol.TypeReply && reply.Error != "":
			return errors.New(reply.Error)
		}
		if err := each(reply); err != nil {
			return err
		}
	}
}

// Reachable is whether something answers on the socket Call would use. It
// sends nothing, so it is for a tool that has work to do before its call
// and shouldn't start it with no server to take the result.
func Reachable(ctx context.Context) bool {
	d := net.Dialer{Timeout: callDialWait}
	nc, err := d.DialContext(ctx, "unix", socket())
	if err != nil {
		return false
	}
	nc.Close()
	return true
}
