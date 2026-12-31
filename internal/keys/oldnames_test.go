package keys

import "testing"

// The user's keys under the old build's action names still work on the actions that
// took their place.
func TestOldActionNamesCarryTheirKeys(t *testing.T) {
	for old, now := range map[string]Action{"tab-bar": FocusList, "notes.open": Notes, "notes.record": RecordFloat} {
		s := defaults(t)
		s.Keys = map[string]string{old: "ctrl+]"}
		km := Resolve(s)
		if a, _ := km.Direct("ctrl+]"); a != now {
			t.Errorf("%s: ctrl+] does %q, want %q", old, a, now)
		}
		if k := km.DirectKey(now); k != "ctrl+]" {
			t.Errorf("%s: %s is on %q, want only ctrl+]", old, now, k)
		}

		s.Keys = map[string]string{old: ""}
		if k := Resolve(s).DirectKey(now); k != "" {
			t.Errorf("%s turned off: %s is still on %q", old, now, k)
		}

		// The new name, once the settings have it, is the one that counts.
		s.Keys = map[string]string{old: "ctrl+]", string(now): "ctrl+y"}
		km = Resolve(s)
		if a, ok := km.Direct("ctrl+]"); ok {
			t.Errorf("%s beside %s: ctrl+] still does %q", old, now, a)
		}
		if a, _ := km.Direct("ctrl+y"); a != now {
			t.Errorf("%s beside %s: ctrl+y does %q", old, now, a)
		}
	}
}
