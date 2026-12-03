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

// SessionBus connects to the session bus, with a 2 s limit on each call. It
// errors when there's no session bus (macOS, a container). Call it once and
// reuse the Bus: the connection stays open for the life of the process, so no
// Close is needed for that use.
func SessionBus() (Bus, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	return &sessionBus{conn: conn}, nil
}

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
