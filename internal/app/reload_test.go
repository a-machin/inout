package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// staleTabs are three tabs: a holder of this build, one of another build
// that can swap, and one too old to swap.
var staleTabs = []protocol.TabInfo{
	{ID: "a", Name: "zsh", Kind: "shell", Cwd: "/home/me/one", Repo: "/home/me/one", Order: 0},
	{ID: "b", Name: "claude", Kind: "claude", Cwd: "/home/me/two", Repo: "/home/me/two", Running: true, Order: 1, Stale: true},
	{ID: "c", Name: "logs", Kind: "shell", Cwd: "/srv/three", Repo: "/srv/three", Order: 2, Stale: true, OldHolder: true},
}

func TestReloadTabAsksFirst(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, staleTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.press("ctrl+b", "L")
	if !strings.Contains(h.plain(), "Reload tab 2?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeReload)
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeReload)
	if strings.Contains(h.plain(), "Reload tab 2") {
		t.Fatal("n should cancel")
	}
	h.press("ctrl+b", "L")
	h.arm()
	h.press("esc")
	h.srv.none(t, protocol.TypeReload)

	h.press("ctrl+b", "L")
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeReload); m.Tab != "b" {
		t.Fatalf("y sent %+v", m)
	}

	// A tab that isn't stale still reloads when asked.
	h.press("ctrl+b", "1", "ctrl+b", "L")
	if !strings.Contains(h.plain(), "Reload tab 1?") {
		t.Fatalf("no confirmation for a fresh tab:\n%s", h.plain())
	}
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeReload); m.Tab != "a" {
		t.Fatalf("y sent %+v", m)
	}
}

func TestReloadOfAnOldHolderWarnsItRestarts(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, staleTabs)
	h.press("ctrl+b", "3")
	h.srv.take()
	h.press("ctrl+b", "L")
	want := "has to restart."
	if p := h.plain(); !strings.Contains(p, "Reload tab 3?") || !strings.Contains(boxText(h), want) {
		t.Fatalf("no warning:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeReload)
	h.arm()
	h.press("y")
	if m := h.srv.last(t, protocol.TypeReload); m.Tab != "c" {
		t.Fatalf("y sent %+v", m)
	}
}

func TestPaletteReloadsAskFirst(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, staleTabs)
	h.press("ctrl+b", "2")
	h.srv.take()

	h.press("ctrl+alt+p")
	typeText(h, "Reload tab")
	h.press("enter")
	if !strings.Contains(h.plain(), "Reload tab 2?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeReload)
	h.arm()
	h.press("esc")
	h.srv.none(t, protocol.TypeReload)

	h.press("ctrl+alt+p")
	typeText(h, "Reload all tabs")
	h.press("enter")
	if p := h.plain(); !strings.Contains(p, "Reload 3 tabs?") || !strings.Contains(boxText(h), "1 will restart their program.") {
		t.Fatalf("no confirmation:\n%s", p)
	}
	h.srv.none(t, protocol.TypeReloadAll)
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeReloadAll)

	h.press("ctrl+alt+p")
	typeText(h, "Reload all tabs")
	h.press("enter")
	h.arm()
	h.press("y")
	h.srv.last(t, protocol.TypeReloadAll)
}

func TestReloadAllCountsFloats(t *testing.T) {
	tabs := append(staleTabs[:2:2], protocol.TabInfo{ID: "fa", Name: "zsh", Kind: "shell", FloatOf: "a", OldHolder: true, Stale: true})
	h := start(t, testSettings(t), 120, 30, tabs)
	h.press("ctrl+alt+p")
	typeText(h, "Reload all tabs")
	h.press("enter")
	if !strings.Contains(h.plain(), "Reload 2 tabs and 1 floating terminal?") {
		t.Fatalf("a float is reloaded too, so it's counted:\n%s", h.plain())
	}
}

func TestBarMarksStaleTabs(t *testing.T) {
	offScreen(t, "the tab bar")
	h := start(t, testSettings(t), 120, 30, staleTabs)
	rows := barColumns(h, 30)
	row := func(name string) string {
		for _, r := range rows {
			if strings.Contains(r, name) {
				return r
			}
		}
		t.Fatalf("no row for %s:\n%s", name, strings.Join(rows, "\n"))
		return ""
	}
	if strings.Contains(row("zsh"), "↻") {
		t.Errorf("a fresh tab is marked: %q", row("zsh"))
	}
	if !strings.Contains(row("claude"), "↻2") || !strings.Contains(row("logs"), "↻3") {
		t.Errorf("stale tabs show ↻ before the number: %q %q", row("claude"), row("logs"))
	}
	// The mark takes the space before the number, so names still line up.
	if strings.Index(row("zsh"), "zsh") != strings.Index(row("claude"), "claude")-len("↻")+1 {
		t.Errorf("names don't line up:\n%q\n%q", row("zsh"), row("claude"))
	}
}

func TestRailMarksStaleTabs(t *testing.T) {
	offScreen(t, "the rail")
	h := start(t, testSettings(t), 120, 30, staleTabs)
	h.press("ctrl+b", "R")
	bar := strings.Join(barColumns(h, 4), "\n")
	if n := strings.Count(bar, "↻"); n != 2 {
		t.Fatalf("%d marks, want 2:\n%s", n, bar)
	}
	// A selected stale tab keeps its mark.
	h.press("ctrl+b", "2")
	if n := strings.Count(strings.Join(barColumns(h, 4), "\n"), "↻"); n != 2 {
		t.Fatalf("%d marks with a stale tab selected, want 2", n)
	}
}
