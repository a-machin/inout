package app

import (
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/keys"
)

// The top bar's buttons and the pages they open go by the names the palette has.
func TestTheTopBarSaysThePalettesNames(t *testing.T) {
	h := start(t, testSettings(t), 200, 40, threeTabs)
	left, right := h.m.topButtonsAt(0, 1)
	names := map[string]keys.Action{"overview": keys.Overview, "catchup": keys.CatchUp, "notifications": keys.Notifications, "help": keys.Help}
	for _, b := range append(left, right...) {
		if a, ok := names[b.name]; ok {
			delete(names, b.name)
			if b.text != a.Label() {
				t.Errorf("the bar says %q and the palette %q", b.text, a.Label())
			}
		}
	}
	if len(names) != 0 {
		t.Errorf("not in the bar: %v", names)
	}
	for old, a := range map[string]keys.Action{"session timeline": keys.Timeline, "session overview": keys.Overview, "tab history": keys.TabHistory} {
		if actionScore(old, a, a.Label()) < 0 || strings.EqualFold(old, a.Label()) {
			t.Errorf("%q no longer finds %q", old, a.Label())
		}
	}
}
