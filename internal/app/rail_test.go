package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/AaronMachin/inout/internal/protocol"
)

func TestRailAndZoomSendNothingWhenTheSizeIsTheSame(t *testing.T) {
	h := start(t, testSettings(t), 50, 20, threeTabs) // too narrow for any bar
	h.srv.take()
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "z")
	h.srv.none(t, protocol.TypeShow)
	h.press("ctrl+b", "z")
	h.srv.none(t, protocol.TypeShow)
	h = start(t, testSettings(t), 80, 20, threeTabs) // a rail already
	h.srv.take()
	h.press("ctrl+b", "R")
	h.srv.none(t, protocol.TypeShow)
}

func TestKeysStillGoToTheTabWhenZoomed(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "z")
	h.srv.take()
	h.press("x")
	if k := h.srv.last(t, protocol.TypeKey); k.Tab != "a" || k.Key.Text != "x" {
		t.Errorf("sent %+v", k)
	}
}

func colourSeq(hex string) string {
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
}

func TestTabBorderTakesTheActiveRepoColour(t *testing.T) {
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.m.shell.focus = BlockList // while the terminal has focus its border is blue; no key can move it here, terminal-only
	fg := strings.Replace(colourSeq("#7dcfff"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("the frame beside the terminal isn't in the focused tab's repo colour")
	}
	h.press("ctrl+b", "2")
	fg = strings.Replace(colourSeq("#e0af68"), "48;", "38;", 1)
	if !strings.Contains(h.view()[0], fg) {
		t.Errorf("after moving to tab 2 the frame should take its repo colour")
	}
}

func TestRailSymbolsAreOneCellWide(t *testing.T) {
	m := New(newFake(), Options{})
	for _, tab := range []protocol.TabInfo{
		{Kind: "shell"}, {Kind: "claude"}, {Kind: "command"},
		{Kind: "claude", State: "needs_you"}, {Kind: "claude", State: "working"},
		{Kind: "claude", State: "done"}, {Kind: "claude", Look: "stuck"},
	} {
		if sym, _ := m.railSymbol(tab); ansi.StringWidth(sym) != 1 {
			t.Errorf("%s %s%s symbol %q is %d cells wide", tab.Kind, tab.State, tab.Look, sym, ansi.StringWidth(sym))
		}
	}
	h := start(t, testSettings(t), 120, 30, threeTabs)
	h.press("ctrl+b", "R")
	for i, row := range strings.Split(h.m.tabBar(4, 29), "\n") {
		if w := ansi.StringWidth(row); w != 4 {
			t.Errorf("rail row %d is %d wide", i, w)
		}
	}
}

func TestFullBarRowsStayTheSameWidthWithWideNames(t *testing.T) {
	tabs := []protocol.TabInfo{
		{ID: "a", Name: "日本語のとても長いタブの名前です", Kind: "shell", Cwd: "/home/me/日本語のフォルダ/さらに深い", Repo: "/p", Colour: "#7dcfff", Running: true, Order: 0},
		{ID: "b", Name: "x", Kind: "claude", Order: 1},
	}
	h := start(t, testSettings(t), 120, 30, tabs)
	for i, row := range strings.Split(h.m.tabBar(28, 29), "\n") {
		if w := ansi.StringWidth(row); w != 28 {
			t.Errorf("row %d is %d wide: %q", i, w, ansi.Strip(row))
		}
	}
	if edge := string([]rune(ansi.Strip(strings.Split(h.m.tabBar(28, 29), "\n")[1]))[1:2]); edge != "▎" {
		t.Errorf("edge %q", edge)
	}
}
