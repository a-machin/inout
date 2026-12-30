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
	if !strings.Contains(h.plain(), "Update tab 2 to the newest InOut?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeReload)
	h.arm()
	h.press("n")
	h.srv.none(t, protocol.TypeReload)
	if strings.Contains(h.plain(), "Update tab 2 ") {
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
	if !strings.Contains(h.plain(), "Update tab 1 to the newest InOut?") {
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
	if p := h.plain(); !strings.Contains(p, "Update tab 3 to the newest InOut?") || !strings.Contains(boxText(h), want) {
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
	if !strings.Contains(h.plain(), "Update tab 2 to the newest InOut?") {
		t.Fatalf("no confirmation:\n%s", h.plain())
	}
	h.srv.none(t, protocol.TypeReload)
	h.arm()
	h.press("esc")
	h.srv.none(t, protocol.TypeReload)

	h.press("ctrl+alt+p")
	typeText(h, "Reload all tabs")
	h.press("enter")
	if p := h.plain(); !strings.Contains(p, "Update 3 tabs to the newest InOut?") || !strings.Contains(boxText(h), "1 will restart their program.") {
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
	if !strings.Contains(h.plain(), "Update 2 tabs and 1 floating terminal to the newest InOut?") {
		t.Fatalf("a float is reloaded too, so it's counted:\n%s", h.plain())
	}
}
