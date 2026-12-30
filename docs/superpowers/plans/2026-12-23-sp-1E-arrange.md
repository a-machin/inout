# 1E Arrange: plan

Spec: `docs/superpowers/specs/2026-12-23-sp-1E-arrange-design.md`. Each task starts with a failing test and ends with a commit. The tasks build on each other, so one session does them in order.

## 1. Resize and swap in the split type
Files: `internal/layout/panes.go`, `panes_test.go`.
- `Resized(area, at, side, cells) (Panes, bool)`: finds the innermost group going side's way that has `at`. Moves the edge after its kid, or the one before for the last kid. Clamps to both kids' `Least`. Sets every kid's share to its size in cells. The bool is false with no such group; the result has the same rects as `p` when the edge can't move.
- `Swapped(a, b)`: exchanges the two tabs, shares stay with the places.
- Tests: left and right pane both ways; middle and last of three; a stack inside a row; stopping at the least size, a nested one too; the last short step; neighbours beyond the edge unchanged; exact sizes from `Rects` afterwards; the old value untouched; swap across groups, and with a tab that isn't there.

## 2. The key
Files: `internal/keys/keys.go`, `menu_test.go`, README key tables, prefix menu goldens, `tabcoming.go`, `floatscope.go`.
- `ArrangePanes Action = "arrange-panes"`, prefix `Z`, View group.

## 3. The mode: start, resize, swap, end
Files: new `internal/app/arrange.go`, `arrange_test.go`; `model.go` (mode, paste), `mouse.go` (`popupMode`), `view.go` (cursor), `keypress.go`, `hints.go`, `strip.go`.
- Tests: each key; where it can't start; from a column, side view, strip and float; esc and enter; every other key, a paste, a click and the wheel reach no program; `ctrl+shift` keys between panes; the bar at 80 columns.

## 4. Filling the panel
Files: `panes.go` (`panesWith`, `shownSplit`, one line in `SplitBeside`), `model.go` (end of `Update`), `arrange.go`.
- Tests: the show message has only the filling pane, and all of them after; remembered when the user leaves and returns; ended by going to another pane and by adding one; not by another closing; with no split nothing changes.

## 5. Taking out, and tabs that close
- Tests: `x` with three panes and with two; `x` while filling; the pane with the keys closing, another closing, and the split ending while arranging, each followed by keys that reach nothing.

## 6. Help and README
- README's "Two tabs side by side" section gets arranging. Help shows what the README and keys say, so its tests are run.

## 7. Together (1G, 2F, 1H)
- Merge `split-panes` once sp-kept is in it. `rearrange` calls `changeSplits` (1G). A test that a press sends the splits once. Rerun the tests, try it by hand in a throwaway InOut, a fresh review of the diff, then the `status` post.
