package desktop

import "github.com/godbus/dbus/v5"

// Notify shows a desktop notification through the freedesktop notification
// service. The timeout of -1 leaves how long it stays up to the desktop.
func Notify(b Bus, title, body string) error {
	if b == nil {
		return errNoBus
	}
	_, err := b.Call("org.freedesktop.Notifications", "/org/freedesktop/Notifications",
		"org.freedesktop.Notifications.Notify",
		"InOut", uint32(0), "", title, body, []string{}, map[string]dbus.Variant{}, int32(-1))
	return err
}
