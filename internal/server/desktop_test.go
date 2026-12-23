package server

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/AaronMachin/inout/internal/desktop"
)

type busCall struct {
	method string
	args   []any
}

type fakeDesktopBus struct {
	mu    sync.Mutex
	calls []busCall
	errs  map[string]error
}

var _ desktop.Bus = (*fakeDesktopBus)(nil)

func (f *fakeDesktopBus) Call(dest, path, method string, args ...any) ([]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, busCall{method, args})
	return nil, f.errs[method]
}

func (f *fakeDesktopBus) called(method string) []busCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []busCall
	for _, c := range f.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
}

const (
	startUnitMethod = "org.freedesktop.systemd1.Manager.StartTransientUnit"
	notifyMethod    = "org.freedesktop.Notifications.Notify"
)

func TestLinuxNotifyStartsScopeAndShowsNeedsYou(t *testing.T) {
	bus := &fakeDesktopBus{}
	notify, _ := linuxNotify(bus, 4242)
	starts := bus.called(startUnitMethod)
	if len(starts) != 1 || starts[0].args[0] != "inout-server-4242.scope" {
		t.Fatalf("scope calls = %v", starts)
	}

	srv, ts, _, id, _ := notifyServer(t, true)
	srv.notify = notify
	tab := ts.Get(id).Record
	srv.claudeNews(id, newsNeedsYou, tab)
	deadline := time.Now().Add(5 * time.Second)
	for len(bus.called(notifyMethod)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := bus.called(notifyMethod)
	if len(got) != 1 {
		t.Fatalf("notify calls = %v", got)
	}
	if got[0].args[3] != notifyTitle {
		t.Errorf("title = %v", got[0].args[3])
	}
	if body, _ := got[0].args[4].(string); body != newsText(tab, newsNeedsYou, true) {
		t.Errorf("body = %q", body)
	}
}

func TestLinuxNotifyWithASound(t *testing.T) {
	bus := &fakeDesktopBus{}
	notify, wait := linuxNotify(bus, 7)
	notify("InOut", "hello", "Glass")
	wait(5 * time.Second)
	got := bus.called(notifyMethod)
	if len(got) != 1 {
		t.Fatalf("notify calls = %v", got)
	}
	if hints, _ := got[0].args[6].(map[string]dbus.Variant); len(hints) != 1 {
		t.Fatalf("hints = %v", got[0].args[6])
	}
}

func TestLinuxNotifyScopeErrorKeepsNotifying(t *testing.T) {
	bus := &fakeDesktopBus{errs: map[string]error{startUnitMethod: errors.New("denied")}}
	notify, _ := linuxNotify(bus, 7)
	notify("InOut", "hello", "")
	deadline := time.Now().Add(5 * time.Second)
	for len(bus.called(notifyMethod)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(bus.called(notifyMethod)) != 1 {
		t.Fatal("no notification after a scope error")
	}
}

func TestLinuxNotifyBusErrorOnNotifyDoesNotPanic(t *testing.T) {
	bus := &fakeDesktopBus{errs: map[string]error{notifyMethod: errors.New("gone")}}
	notify, wait := linuxNotify(bus, 7)
	notify("InOut", "hello", "")
	wait(time.Second)
	quietNotify("InOut", "hello", "")
}

// slowBus holds each call until release is closed.
type slowBus struct {
	fakeDesktopBus
	release chan struct{}
}

func (s *slowBus) Call(dest, path, method string, args ...any) ([]any, error) {
	if method == notifyMethod {
		<-s.release
	}
	return s.fakeDesktopBus.Call(dest, path, method, args...)
}

func TestLinuxNotifyWaitsForSendsInFlight(t *testing.T) {
	bus := &slowBus{release: make(chan struct{})}
	notify, wait := linuxNotify(bus, 7)
	notify("InOut", "hello", "")

	start := time.Now()
	wait(50 * time.Millisecond) // still in flight: gives up at the limit
	if time.Since(start) < 40*time.Millisecond {
		t.Fatal("wait returned while a notification was still sending")
	}
	go func() { time.Sleep(50 * time.Millisecond); close(bus.release) }()
	wait(5 * time.Second)
	if len(bus.called(notifyMethod)) != 1 {
		t.Fatal("wait returned before the notification was sent")
	}
}
