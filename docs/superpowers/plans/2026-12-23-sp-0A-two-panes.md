# Two Panes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The session panel shows two or more existing tabs, and only the one with the keys gets what the user types.

**Architecture:** `layout.Panes` is a pure tree of tabs. The model holds a list of them and draws the one `m.focused` is in. The show names the pane with the keys first and the others after it, marked.

**Tech Stack:** Go, Bubble Tea v2, Lip Gloss v2.

**Spec:** `docs/superpowers/specs/2026-12-23-sp-0A-two-panes-design.md`

## Global Constraints

- A pane is at least 42 columns by 8 rows, border included.
- With no split the window draws and sends exactly what it did: every existing golden and test passes unchanged.
- No new keys and nothing on show that adds a pane.
- `scroll.go`, `selection.go` and `copymode.go` aren't changed.
- `GOFLAGS=-buildvcs=false` in front of every go command, tests through `scripts/test`.
- UK English, no em-dashes, no real names, hosts or home paths.
- Commits end `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review Focus

- A float over the panes showing a tab that's also a pane: the tab is in the show once, at the float's size, and the panes stay drawn under it. (Task 3)
- The project the window is in is emptied, with the tab it left in a split: no pane shows or is in the show. (Task 3)
- The strip has the keys and there's a pane below or beside: `ctrl+shift+j/l` goes there, not to the strip's program. (Task 4)
- A rename is open and the user clicks another pane: the rename keeps its tab. (Task 4)
- Two tabs of a three-pane split close in one list: one tab is left, alone, and there's no split. (Task 3)

---

### Task 1: The split type

**Files:** Create `internal/layout/panes.go`, `internal/layout/panes_test.go`

**Interfaces:** Produces the `Panes`, `Pane` and `Side` contract posted to the forum: `OnePane`, `Tabs`, `Has`, `Beside`, `Without`, `Rects`, `Towards`.

- [ ] Failing tests:
  - `TestBesideEachSide`: `OnePane("a").Beside("a","b",SideRight)` in 100x40 gives a at `{0,0,50,40}`, b at `{50,0,50,40}`; left swaps them; down gives heights 20 and 20.
  - `TestBesideTakesHalfOfItsNeighbour`: a, b side by side, c right of b in 200x40 gives widths 100, 50, 50, one group of three kids.
  - `TestBesideAcross`: c below b gives a group in a group.
  - `TestWithoutFillsTheSpace`: from a | (b / c), without b leaves two kids, c the full height; without a leaves the b / c stack alone; without all gives the zero value.
  - `TestWithoutJoinsGroupsGoingTheSameWay`: a / (b | (c / d)) without b is one stack of three.
  - `TestRectsKeepTheMinimums`: shares 9 to 1 in 100 wide give 58 and 42. 83 wide, or 15 high stacked, doesn't fit; 84 and 16 do.
  - `TestRectsTile`: for several trees and every size from the minimum up to 220x60, the areas add up to the whole and none overlap.
  - `TestTowards`: in a | (b / c): right of a is the one sharing most of its edge, first on a tie; left of c is a; up from c is b; right of c is "".
  - `TestPanesJSON`: marshals and unmarshals to the same value.
- [ ] Run `scripts/test ./internal/layout`: fails to build.
- [ ] Implement. Shares: `Beside` doubles every share in the group, then halves at's between the two; divide by the common divisor after.
- [ ] Tests pass. Commit `feat(layout): a tree of panes for the session panel`.

### Task 2: The server takes panes

**Files:** Modify `internal/protocol/protocol.go` (`ShownTab.Pane`), `internal/server/client.go` (`showIf`, `inViewLocked`, `vanished`, `goTo`). Test: `internal/server/panes_test.go`

**Interfaces:** Produces `ShownTab.Pane bool`, `client.panes []string`, `client.hidden map[string]bool`.

- [ ] Failing tests:
  - `TestGotoAPaneKeepsItsSize`: showing a 60x20 and b 40x10 as a pane, goto b gives b's screen with Focused b, and b is never sized to 60x20.
  - `TestClosingThePaneWithTheKeysGoesToTheNextPane`: tabs a, b, c in one project, a shown with c as a pane; a closes and the window is told Focused c, not b.
  - `TestSwitchingPanesResizesNothing`: the same show in the other order sends no full screen.
  - `TestPanesUnderAPageAreNotInView`: with Hidden on both, neither counts in `shownInWindow`, and the float's tab does.
- [ ] Implement. `vanished` picks the first of `c.panes` still in `left`.
- [ ] Run `scripts/test ./internal/server -run 'Pane|Goto|Shown|Move|Float|Vanish|Closing|Focus|Show'` and `scripts/test ./internal/protocol`. Commit.

### Task 3: The window holds and draws panes

**Files:** Create `internal/app/panes.go`, `internal/app/panes_test.go`. Modify `model.go` (`splits`, `shownBase`, `syncShow`), `view.go`, `frame.go`, `sideview.go` (`mainSplit`, `sessionArea`, `sessionOrigin`, `sessionAreaOf`, `sideCanGrow`), `dock.go`, `server.go` (`applyTabs`)

**Interfaces:** Consumes Task 1 and 2. Produces `splitWith`, `panes`, `paneRect`, `paneAt`, `SplitBeside`, `LeaveSplit` as in the contract.

- [ ] Failing tests, on a 200x50 window with tabs a, b, c:
  - `TestTwoPanesShowAtTheirOwnSizes`: after `SplitBeside("b","a",SideRight)` the show is a then b with Pane, sizes the insides of their rects, and both screens' text is in the drawing inside their own rects, a too wide line of b cut at its border.
  - `TestNoRoomForAPane`: a third pane that doesn't fit returns `"No room for another pane"` and changes nothing.
  - `TestATabIsInOneSplit`, `TestSplitBesideRefusesATabThatIsnt`.
  - `TestOutsideAndBack`: going to c shows c alone at the whole panel's size; going to b shows both, b first in the show.
  - `TestAPaneCloses`, for the pane with the keys and the one without: the rest fill the space; with two gone at once one tab is alone.
  - `TestTooNarrowForTheSplit`: at 100 columns only the tab with the keys is shown; widening brings b back.
  - `TestFloatOverPanes`, `TestNothingOpenShowsNoPanes`, `TestStripOnlyInThePaneWithTheKeys`, `TestSideViewCoversASplit`, `TestTabShownAtAnotherSize`.
  - `TestLeavingASplitDrawsAsBefore`: the drawing and the show before a split and after it's undone are the same.
- [ ] Implement, `boxed` for every pane while a split shows. Pop-ups keep `tabArea` and `tabOrigin`, the whole panel.
- [ ] `scripts/test ./internal/app` passes with no golden changed. Commit.

### Task 4: Keys, paste, clicks and moving

**Files:** Modify `focus.go` (`moveFocus`), `keypress.go` (the strip's branch), `shellmouse.go` (`BlockAt`, `shellPress`, `blockWheel`). Test: `internal/app/panekeys_test.go`

- [ ] Failing tests:
  - `TestKeysAndPasteReachOnlyThePaneWithTheKeys`: every key and paste sent names a, never b; after moving, b, never a. The cursor is inside the pane with the keys.
  - `TestMovingBetweenPanesAndOnToTheBlocks`: `ctrl+shift+l` a to b, `ctrl+shift+h` b to a, again to column 2, and `ctrl+shift+l` back to a; the same with prefix arrows; j and k in a stack.
  - `TestAClickGivesAPaneTheKeysAndReachesItsProgram`: b tracks the mouse, the press is sent to b with b's own cell, none to a. With line numbers on, the cell allows for the gutter.
  - `TestADragStaysWithItsPane`: motion and release over a go to b.
  - `TestAClickInAnotherPaneKeepsARename`, `TestAWheelOverAnotherPaneScrollsNothing`, `TestStripGoesOnToAPane`.
  - `TestTheNextKeysAreHeldWhenAPaneCloses`: typing in a, a goes, the next key isn't sent to b.
- [ ] Implement. A pane move is `m.focusAsInput(tab)`. In `shellPress` refresh `m.gutter` after the switch.
- [ ] `scripts/test ./internal/layout ./internal/app ./internal/protocol` passes. Commit.

### Task 5: Check and hand over

- [ ] A fresh subagent reviews the diff against this plan for gaps. Fix what it finds, test first.
- [ ] Merge `split-panes`, run Task 2's and Task 4's commands again, check the diff for names, hosts and home paths.
- [ ] Post `status` to main.
