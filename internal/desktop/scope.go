package desktop

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

// StartScope puts the process into its own transient systemd scope, so
// stopping or restarting the terminal that launched it doesn't take it down.
// It returns the unit name, inout-server-<pid>.scope, once systemd has
// accepted the job, not once the scope exists.
func StartScope(b Bus, pid int) (string, error) {
	if b == nil {
		return "", errNoBus
	}
	name := fmt.Sprintf("inout-server-%d.scope", pid)
	props := []struct {
		Name  string
		Value dbus.Variant
	}{
		{"PIDs", dbus.MakeVariant([]uint32{uint32(pid)})},
		{"CollectMode", dbus.MakeVariant("inactive-or-failed")},
	}
	aux := []struct {
		Name  string
		Props []struct {
			Name  string
			Value dbus.Variant
		}
	}{}
	_, err := b.Call("org.freedesktop.systemd1", "/org/freedesktop/systemd1",
		"org.freedesktop.systemd1.Manager.StartTransientUnit", name, "fail", props, aux)
	if err != nil {
		return "", err
	}
	return name, nil
}
