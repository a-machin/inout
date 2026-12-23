package desktop

import (
	"errors"
	"os/exec"
	"testing"
)

func says(out string, err error) func(string, ...string) (string, error) {
	return func(string, ...string) (string, error) { return out, err }
}

func TestMacLight(t *testing.T) {
	ended := exec.Command("sh", "-c", "exit 1").Run()
	for _, c := range []struct {
		out       string
		err       error
		light, ok bool
	}{
		{"Dark\n", nil, false, true},
		{"", ended, true, true}, // the setting isn't there
		{"", errors.New("took too long"), false, false},
	} {
		if light, ok := macLight(says(c.out, c.err)); light != c.light || ok != c.ok {
			t.Errorf("%q %v: %v %v", c.out, c.err, light, ok)
		}
	}
}

type portal struct{ reply []any }

func (p portal) Call(string, string, string, ...any) ([]any, error) {
	if p.reply == nil {
		return nil, errNoBus
	}
	return p.reply, nil
}

func TestLinuxLight(t *testing.T) {
	missing := says("", errors.New("no gsettings"))
	for _, c := range []struct {
		name      string
		bus       Bus
		run       func(string, ...string) (string, error)
		light, ok bool
	}{
		{"portal, dark", portal{[]any{uint32(1)}}, missing, false, true},
		{"portal, light", portal{[]any{uint32(2)}}, missing, true, true},
		{"portal, no preference", portal{[]any{uint32(0)}}, missing, true, true},
		{"GNOME, dark", portal{}, says("'prefer-dark'\n", nil), false, true},
		{"GNOME, light", nil, says("'default'\n", nil), true, true},
		{"nothing answers", nil, missing, false, false},
	} {
		if light, ok := linuxLight(c.bus, c.run); light != c.light || ok != c.ok {
			t.Errorf("%s: %v %v", c.name, light, ok)
		}
	}
}
