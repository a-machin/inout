package client

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/protocol"
)

// aTabAndAnother has a server answering at one InOut's socket, which INOUT_SOCKET
// names, as in one of its tabs. It gives the home folder it has, and one for
// another InOut. noted is whether the server noted its state folder.
func aTabAndAnother(t *testing.T, noted bool) (its, other string, got <-chan protocol.Message) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "io")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	its, other = filepath.Join(dir, "its"), filepath.Join(dir, "other")
	for _, home := range []string{its, other} {
		for _, d := range []string{".config/inout", ".local/share/inout"} {
			if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	socket := filepath.Join(its, ".config/inout/inout.sock")
	if noted {
		if err := os.WriteFile(socket+".lock", []byte(filepath.Join(its, ".local/share/inout")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("INOUT_STATE_DIR", "")
	t.Setenv("INOUT_CONFIG_DIR", "")
	t.Setenv("INOUT_SOCKET", socket)
	t.Setenv("HOME", its)
	return its, other, fakeServer(t, socket, protocol.Message{Type: protocol.TypeReply})
}

func TestACallMeantForAnotherInOutIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		env  func(t *testing.T, other string)
		says string // the setting that points at the other
	}{
		"HOME":             {func(t *testing.T, other string) { t.Setenv("HOME", other) }, "HOME"},
		"INOUT_CONFIG_DIR": {func(t *testing.T, other string) { t.Setenv("INOUT_CONFIG_DIR", other+"/.config/inout") }, "INOUT_CONFIG_DIR"},
		"INOUT_STATE_DIR":  {func(t *testing.T, other string) { t.Setenv("INOUT_STATE_DIR", other+"/.local/share/inout") }, "INOUT_STATE_DIR"},
		"a folder that isn't there yet": {func(t *testing.T, other string) {
			t.Setenv("HOME", other+"/new")
		}, "HOME"},
	} {
		t.Run(name, func(t *testing.T) {
			its, other, got := aTabAndAnother(t, true)
			c.env(t, other)
			for op, call := range map[string]func() error{
				"Call": func() error { return Call(ctx(t), "tab-new", "1", nil, nil) },
				"Watch": func() error {
					return Watch(ctx(t), "1", "deliveries", nil, func(protocol.Message) error { return nil })
				},
			} {
				err := call()
				if !errors.Is(err, ErrTwoInOuts) || errors.Is(err, ErrNoServer) {
					t.Fatalf("%s: %v, want ErrTwoInOuts", op, err)
				}
				for _, want := range []string{"INOUT_SOCKET", its + "/", c.says, other + "/"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s said %q, without %q", op, err, want)
					}
				}
			}
			select {
			case m := <-got:
				t.Fatalf("the server was sent %+v", m)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}

func TestACallInATabGoesToItsInOut(t *testing.T) {
	for name, c := range map[string]struct {
		noted bool
		env   func(t *testing.T, its, other string)
	}{
		"nothing changed": {true, func(*testing.T, string, string) {}},
		"another home, with both folders the tab's": {true, func(t *testing.T, its, other string) {
			t.Setenv("HOME", other)
			t.Setenv("INOUT_CONFIG_DIR", its+"/.config/inout")
			t.Setenv("INOUT_STATE_DIR", its+"/.local/share/inout")
		}},
		"by a link": {true, func(t *testing.T, its, other string) {
			if err := os.Symlink(its, other+"/link"); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", other+"/link")
		}},
		"no home": {true, func(t *testing.T, _, _ string) { t.Setenv("HOME", "") }},
		// One from before it was noted: only the socket's folder is known.
		"a server that noted nothing": {false, func(t *testing.T, _, other string) {
			t.Setenv("INOUT_STATE_DIR", other+"/.local/share/inout")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			its, other, got := aTabAndAnother(t, c.noted)
			c.env(t, its, other)
			if err := Call(ctx(t), "echo", "1", nil, nil); err != nil {
				t.Fatal(err)
			}
			if m := <-got; m.Op != "echo" {
				t.Fatalf("the server was sent %+v", m)
			}
		})
	}
}

// With no server at INOUT_SOCKET there's nothing to act in by mistake, and it's
// said as before.
func TestNoServerIsSaidBeforeTwoInOuts(t *testing.T) {
	_, other, _ := aTabAndAnother(t, true)
	t.Setenv("INOUT_SOCKET", other+"/none.sock")
	if err := Call(ctx(t), "echo", "1", nil, nil); !errors.Is(err, ErrNoServer) {
		t.Fatalf("Call = %v, want ErrNoServer", err)
	}
}

// A Claude with a home of its own is still in the tab, and its hooks say so.
func TestHooksGoByTheirTab(t *testing.T) {
	_, other, got := aTabAndAnother(t, true)
	t.Setenv("HOME", other)
	GoByTab()
	t.Cleanup(func() { byTab = false })
	if err := Call(ctx(t), "hook", "1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if m := <-got; m.Op != "hook" {
		t.Fatalf("the server was sent %+v", m)
	}
}

func TestOneInOutIsAskedBeforeACall(t *testing.T) {
	_, other, _ := aTabAndAnother(t, true)
	if err := OneInOut(ctx(t)); err != nil {
		t.Fatalf("in its own tab: %v", err)
	}
	t.Setenv("HOME", other)
	if err := OneInOut(ctx(t)); !errors.Is(err, ErrTwoInOuts) {
		t.Fatalf("for another: %v", err)
	}
	t.Setenv("INOUT_SOCKET", other+"/none.sock")
	if err := OneInOut(ctx(t)); err != nil {
		t.Fatalf("with no server: %v", err)
	}
}
