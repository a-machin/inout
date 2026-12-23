package desktop

import "github.com/godbus/dbus/v5"

// Notify shows a desktop notification through the freedesktop notification
// service, with the desktop's own sound for a message if sound is set. The
// timeout of -1 leaves how long it stays up to the desktop.
func Notify(b Bus, title, body string, sound bool) error {
	if b == nil {
		return errNoBus
	}
	hints := map[string]dbus.Variant{}
	if sound {
		hints["sound-name"] = dbus.MakeVariant("message-new-instant")
	}
	_, err := b.Call("org.freedesktop.Notifications", "/org/freedesktop/Notifications",
		"org.freedesktop.Notifications.Notify",
		"InOut", uint32(0), "", title, body, []string{}, hints, int32(-1))
	return err
}
