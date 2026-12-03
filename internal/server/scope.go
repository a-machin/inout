package server

import (
	"errors"
	"fmt"

	"github.com/AaronMachin/inout/internal/store"
)

// Why mayTouch refuses. The op puts "tab <n> " in front.
var (
	errOtherProject   = errors.New("is in another project")
	errProjectUnknown = errors.New("isn't known to be in this project yet")
	errNotOpenedHere  = errors.New("wasn't opened by this session")
)

// mayTouch says whether the tab caller (the tab or float whose Claude is
// asking) may do op to target, and why not when it may not. This is the
// only place the rule lives (decided by A, 3 December, d536):
//
//   - read-tab: any tab in the caller's git project. A project not yet
//     known (git hasn't answered, just after a restart) is no one's.
//   - send-tab, close-tab: only a tab this session opened, which is the
//     caller tab and its current Claude session both. A tab opened before
//     a /clear was opened by another session.
//   - update-tab: that, or the caller itself. A float is its own caller:
//     its Claude never changes the tab it floats over, whose own Claude
//     names that tab.
func mayTouch(op string, caller, target store.TabRecord) error {
	switch op {
	case "read-tab":
		switch {
		case caller.Project == "" || target.Project == "":
			return errProjectUnknown
		case caller.Project != target.Project:
			return errOtherProject
		}
		return nil
	case "update-tab":
		if target.ID == caller.ID {
			return nil
		}
		fallthrough
	case "send-tab", "close-tab":
		if !openedBy(caller, target) {
			return errNotOpenedHere
		}
		return nil
	}
	return fmt.Errorf("no rule for %s", op)
}

// openedBy reports whether target was opened by caller's current Claude
// session. Empty sessions match nothing.
func openedBy(caller, target store.TabRecord) bool {
	if caller.Claude == nil || caller.Claude.ID == "" {
		return false
	}
	o := target.OpenedBy
	return o != nil && o.Session != "" && *o == store.Opener{Tab: caller.ID, Session: caller.Claude.ID}
}
