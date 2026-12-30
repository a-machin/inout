package app

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/layout"
	"github.com/AaronMachin/inout/internal/settings"
	"github.com/AaronMachin/inout/internal/theme"
)

var focusBorder = theme.Default().Focus

func TestWorkingMarkTurnsOnlyWithMotionOn(t *testing.T) {
	h := sessionWindow(t, "a", sessionTabs())
	h.m.set.Motion = "off"
	if h.m.spinTick() != nil || !strings.Contains(col2Text(h), "◌") {
		t.Fatal("with motion off the mark turns")
	}
	h.m.set.Motion, h.m.spinTicking = "on", false
	if h.m.spinTick() == nil || !strings.Contains(col2Text(h), "◜") || strings.Contains(col2Text(h), "◌") {
		got := col2Text(h)
		t.Fatalf("no turning mark:\n%s", got)
	}
	if h.m.spinTick() != nil {
		t.Fatal("two ticks at once")
	}
	h.update(spinTickMsg{})
	if !strings.Contains(col2Text(h), "◝") {
		t.Fatalf("the mark didn't move on:\n%s", h.plain())
	}
	idle := sessionTabs()
	for i := range idle {
		idle[i].State = "done"
	}
	still := sessionWindow(t, "a", idle)
	still.m.set.Motion = "on"
	if still.m.spinTick() != nil {
		t.Fatal("a tick with nothing working")
	}
}

func TestLightThemeCoversEveryColour(t *testing.T) {
	v := reflect.ValueOf(theme.Light())
	for i := range v.NumField() {
		f := v.Field(i)
		name := v.Type().Field(i).Name
		switch name {
		case "Edge", "Paint":
		case "Symbols":
			for j := range f.Len() {
				if f.Index(j).IsNil() {
					t.Errorf("symbol %d has no colour", j)
				}
			}
		default:
			if f.IsNil() {
				t.Errorf("%s has no colour", name)
			}
		}
	}
}

func TestThemeAndLayoutSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"theme":"sepia","layout":"odd","scrollback":2000}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(path)
	if err != nil || s.Theme.Name != "sepia" || s.Layout != "full" {
		t.Fatalf("unknown values: %v %q %q", err, s.Theme, s.Layout)
	}
	h := sessionWindow(t, "a", sessionTabs())
	h.m.settingsFile = path
	for _, a := range []string{"Toggle light and dark", "Wide or narrow projects list", "Animation on or off"} {
		h.press("ctrl+alt+p")
		typeInto(h, a)
		h.press("enter")
	}
	s, err = settings.Load(path)
	if err != nil || s.Theme.Name != "light" || s.Layout != "compact" || s.Motion != "on" || s.Scrollback != 2000 {
		t.Fatalf("written: %v %+v", err, s)
	}
	if h.m.theme.Background != theme.Light().Background {
		t.Error("the window didn't take the light theme")
	}
	if r, _ := h.m.blockRect(BlockProjects); r.W != layout.StripCols {
		t.Errorf("compact at 200 wide: column 1 is %d", r.W)
	}
}

func TestCompactLayout(t *testing.T) {
	s := layout.ShellFor(160, 40, false, true, false, layout.Widest{})
	if s.Mode != layout.ShellStrip || s.Col1.W != layout.StripCols {
		t.Errorf("%+v", s)
	}
	if s := layout.ShellFor(100, 40, false, true, false, layout.Widest{}); s.Mode != layout.ShellRail {
		t.Errorf("under the strip's width compact changes nothing: %+v", s)
	}
}
