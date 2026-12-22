package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/protocol"
)

// J and K on a row that isn't a session move nothing: not the open session,
// which the cursor isn't on.
func TestMoveKeysOnOtherListRowsMoveNothing(t *testing.T) {
	h := treeWindow(t, Options{}, "ab-616", "1c1", treeTabs)
	h.m.zoomed = false // as a window this wide is
	h.resize(200, 50)
	h.m.Focus(BlockList)
	h.plain()
	rows := colRows(h)
	i := slices.IndexFunc(rows, func(r listRow) bool { return r.Kind == lrHeading && strings.HasPrefix(r.Left, "SESSIONS") })
	if i < 0 {
		t.Fatalf("no heading in %q", colLefts(rows))
	}
	h.m.shell.list.put(rows, i)
	h.srv.take()
	h.press("K", "J")
	h.srv.none(t, protocol.TypeMove)
}
