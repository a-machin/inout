package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/godbus/dbus/v5"
)

type call struct {
	dest, path, method string
	args               []any
}

type fakeBus struct {
	calls   []call
	replies map[string][]any
	errs    map[string]error
}

func (f *fakeBus) Call(dest, path, method string, args ...any) ([]any, error) {
	f.calls = append(f.calls, call{dest, path, method, args})
	if err := f.errs[method]; err != nil {
		return nil, err
	}
	return f.replies[method], nil
}

const (
	readOne = "org.freedesktop.portal.Settings.ReadOne"
	startTU = "org.freedesktop.systemd1.Manager.StartTransientUnit"
	notify  = "org.freedesktop.Notifications.Notify"
)

func TestNotifyCall(t *testing.T) {
	b := &fakeBus{}
	if err := Notify(b, "Title", "Body", false); err != nil {
		t.Fatal(err)
	}
	if len(b.calls) != 1 {
		t.Fatalf("calls = %d", len(b.calls))
	}
	c := b.calls[0]
	if c.dest != "org.freedesktop.Notifications" || c.path != "/org/freedesktop/Notifications" || c.method != notify {
		t.Fatalf("call = %+v", c)
	}
	if c.args[0] != "InOut" || c.args[1] != uint32(0) || c.args[2] != "" {
		t.Fatalf("args = %#v", c.args)
	}
	if c.args[3] != "Title" || c.args[4] != "Body" {
		t.Fatalf("title/body = %#v", c.args)
	}
	if !reflect.DeepEqual(c.args[5], []string{}) || !reflect.DeepEqual(c.args[6], map[string]dbus.Variant{}) {
		t.Fatalf("actions/hints = %#v", c.args)
	}
	if c.args[7] != int32(-1) {
		t.Fatalf("timeout = %#v", c.args[7])
	}
}

// The desktop picks the sound: its own for a message.
func TestNotifyWithASound(t *testing.T) {
	b := &fakeBus{}
	if err := Notify(b, "Title", "Body", true); err != nil {
		t.Fatal(err)
	}
	want := map[string]dbus.Variant{"sound-name": dbus.MakeVariant("message-new-instant")}
	if got := b.calls[0].args[6]; !reflect.DeepEqual(got, want) {
		t.Fatalf("hints = %#v", got)
	}
}

func TestReduceMotionOrder(t *testing.T) {
	boom := errors.New("boom")
	kde := func(t *testing.T, content string) string {
		home := t.TempDir()
		if content != "" {
			dir := filepath.Join(home, ".config")
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "kdeglobals"), []byte(content), 0o644)
		}
		return home
	}
	tests := []struct {
		name     string
		bus      func() Bus
		gs       string
		gsErr    error
		kde      string
		want     bool
		wantRuns int
	}{
		{"portal on", func() Bus { return &fakeBus{replies: map[string][]any{readOne: {uint32(1)}}} }, "", nil, "", true, 0},
		{"portal off", func() Bus { return &fakeBus{replies: map[string][]any{readOne: {uint32(0)}}} }, "", nil, "", false, 0},
		{"gsettings false", func() Bus { return &fakeBus{errs: map[string]error{readOne: boom}} }, "false\n", nil, "", true, 1},
		{"gsettings true", func() Bus { return &fakeBus{errs: map[string]error{readOne: boom}} }, "true\n", nil, "", false, 1},
		{"kde zero", func() Bus { return &fakeBus{errs: map[string]error{readOne: boom}} }, "", boom, "[KDE]\nAnimationDurationFactor=0\n", true, 1},
		{"kde half", func() Bus { return &fakeBus{errs: map[string]error{readOne: boom}} }, "", boom, "[KDE]\nAnimationDurationFactor=0.5\n", false, 1},
		{"nothing", func() Bus { return &fakeBus{errs: map[string]error{readOne: boom}} }, "", boom, "", false, 1},
		{"nil bus", func() Bus { return nil }, "false\n", nil, "", true, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runs := 0
			run := func(name string, args ...string) (string, error) {
				runs++
				if name != "gsettings" || !reflect.DeepEqual(args, []string{"get", "org.gnome.desktop.interface", "enable-animations"}) {
					t.Errorf("run(%q, %v)", name, args)
				}
				return tc.gs, tc.gsErr
			}
			got := ReduceMotion(tc.bus(), run, kde(t, tc.kde))
			if got != tc.want || runs != tc.wantRuns {
				t.Fatalf("got %v with %d runs, want %v with %d", got, runs, tc.want, tc.wantRuns)
			}
		})
	}
}

func TestReduceMotionPortalCall(t *testing.T) {
	b := &fakeBus{replies: map[string][]any{readOne: {uint32(1)}}}
	ReduceMotion(b, nil, t.TempDir())
	c := b.calls[0]
	if c.dest != "org.freedesktop.portal.Desktop" || c.path != "/org/freedesktop/portal/desktop" || c.method != readOne {
		t.Fatalf("call = %+v", c)
	}
	if !reflect.DeepEqual(c.args, []any{"org.freedesktop.appearance", "reduced-motion"}) {
		t.Fatalf("args = %#v", c.args)
	}
}

func TestStartScopeCall(t *testing.T) {
	b := &fakeBus{}
	name, err := StartScope(b, 4242)
	if err != nil {
		t.Fatal(err)
	}
	if name != "inout-server-4242.scope" {
		t.Fatalf("name = %q", name)
	}
	c := b.calls[0]
	if c.dest != "org.freedesktop.systemd1" || c.path != "/org/freedesktop/systemd1" || c.method != startTU {
		t.Fatalf("call = %+v", c)
	}
	if c.args[0] != "inout-server-4242.scope" || c.args[1] != "fail" {
		t.Fatalf("args = %#v", c.args)
	}
	props, ok := c.args[2].([]struct {
		Name  string
		Value dbus.Variant
	})
	if !ok || len(props) != 2 {
		t.Fatalf("props = %#v", c.args[2])
	}
	if props[0].Name != "PIDs" || !reflect.DeepEqual(props[0].Value.Value(), []uint32{4242}) {
		t.Fatalf("PIDs = %#v", props[0])
	}
	if props[1].Name != "CollectMode" || props[1].Value.Value() != "inactive-or-failed" {
		t.Fatalf("CollectMode = %#v", props[1])
	}
	aux, ok := c.args[3].([]struct {
		Name  string
		Props []struct {
			Name  string
			Value dbus.Variant
		}
	})
	if !ok || len(aux) != 0 {
		t.Fatalf("aux = %#v", c.args[3])
	}
}

func TestSandbox(t *testing.T) {
	tests := []struct {
		name   string
		env    map[string]string
		exists []string
		want   string
	}{
		{"host", nil, nil, ""},
		{"flatpak", nil, []string{"/.flatpak-info"}, "flatpak"},
		{"toolbox", map[string]string{"TOOLBOX_PATH": "/usr/bin/toolbox"}, []string{"/run/.containerenv"}, "toolbox"},
		{"distrobox", map[string]string{"container": "podman", "DISTROBOX_ENTER_PATH": "/usr/bin/distrobox-enter"}, nil, "distrobox"},
		{"docker", map[string]string{"container": "docker"}, nil, "container"},
		{"containerenv only", nil, []string{"/run/.containerenv"}, "container"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string { return tc.env[k] }
			exists := func(p string) bool {
				for _, e := range tc.exists {
					if e == p {
						return true
					}
				}
				return false
			}
			if got := Sandbox(getenv, exists); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnwrapVariants(t *testing.T) {
	got := unwrap([]any{dbus.MakeVariant(dbus.MakeVariant(uint32(1))), "x"})
	if !reflect.DeepEqual(got, []any{uint32(1), "x"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestNilBusErrors(t *testing.T) {
	if err := Notify(nil, "a", "b", false); err == nil {
		t.Fatal("Notify on a nil bus should error")
	}
	if _, err := StartScope(nil, 1); err == nil {
		t.Fatal("StartScope on a nil bus should error")
	}
}
