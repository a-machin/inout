// Package desktop talks to the Linux desktop over D-Bus (notifications, the
// Reduce motion setting, a systemd scope for the server) and spots when InOut
// runs inside a Flatpak or container. It builds on macOS too; callers decide
// when to use it.
package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

// Bus makes one D-Bus method call. The reply's values come back with any
// dbus.Variant unwrapped.
type Bus interface {
	Call(dest, path, method string, args ...any) ([]any, error)
}

const callLimit = 2 * time.Second

type sessionBus struct {
	conn *dbus.Conn
}

// BusCloser is a Bus that can be closed when its owner is done with it.
type BusCloser interface {
	Bus
	Close() error
}

// connectLimit is the longest SessionBus waits to connect.
const connectLimit = 2 * time.Second

// SessionBus connects to the session bus, waiting up to 2 s, with a 2 s limit
// on each call. It errors when there's no session bus (macOS, a container) or
// it doesn't answer in time. The caller closes it when done.
func SessionBus() (BusCloser, error) {
	type result struct {
		conn *dbus.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := dbus.ConnectSessionBus()
		ch <- result{conn, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		return &sessionBus{conn: r.conn}, nil
	case <-time.After(connectLimit):
		// A connection that arrives late is closed, so it doesn't leak.
		go func() {
			if r := <-ch; r.conn != nil {
				r.conn.Close()
			}
		}()
		return nil, errors.New("session bus didn't answer in time")
	}
}

func (s *sessionBus) Close() error { return s.conn.Close() }

func (s *sessionBus) Call(dest, path, method string, args ...any) ([]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callLimit)
	defer cancel()
	call := s.conn.Object(dest, dbus.ObjectPath(path)).CallWithContext(ctx, method, 0, args...)
	if call.Err != nil {
		return nil, call.Err
	}
	return unwrap(call.Body), nil
}

// unwrap strips dbus.Variant wrappers from reply values, including a variant
// inside a variant (the settings portal returns one).
func unwrap(vals []any) []any {
	out := make([]any, len(vals))
	for i, v := range vals {
		for {
			variant, ok := v.(dbus.Variant)
			if !ok {
				break
			}
			v = variant.Value()
		}
		out[i] = v
	}
	return out
}

var errNoBus = errors.New("no session bus")
