package app

import (
	"fmt"
	"strings"
	"testing"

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
