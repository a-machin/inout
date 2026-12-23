# 2F Drag to split: plan

> **For agentic workers:** use superpowers:executing-plans. The tasks share files, so they go one after another in one session. Test first in each.

**Goal:** drag a tab from the list, or a pane by its title, onto a pane, and see exactly where it will land.
**Spec:** `docs/superpowers/specs/2026-12-23-sp-2F-drag-to-split-design.md`
**Design:** `Model.mouse` keeps a press on something that can be dragged (`listBlock.held`) without acting on it. The release gives `mouse` that press again if no drag began. Otherwise it drops.
**Run tests with:** `go test -c` once, then `-test.run`, all with `GOFLAGS=-buildvcs=false`. The full package goes through `scripts/test`.

- [x] **1. A click opens on the release.** `panedrop.go`: `heldPress`, `holdPress(c) bool`, `stillOn(x, y) bool`, `heldTo(msg) tea.Cmd`, `letGo(h) tea.Cmd`, `endDrag() bool`. `listblock.go`: `dragAt(m, x, y) (tab string, session bool)`, replacing `pressed`. Tests: press alone changes nothing and sends nothing; the release opens; the row moved or gone in between; a slip along the row still opens; headings, +new and a decision mark act on the press; a pop-up coming up meanwhile; the existing tests that expected the press to open.
- [x] **2. Where a drop goes.** `panedrop.go`: `paneDrop{at, side, rect, why}`, `dropPane() (paneDrop, bool)`, `nearestSide(r, x, y, sides) layout.Side`, `landing(tab, at, side) Rect`. Tests: each side of one pane and of one in a split; the rect equals `paneRect` after the drop, for a new tab, one from this split, a third pane and with the strip there; narrow windows take the sides with room; no room; own pane; float, strip, side view, empty project.
- [x] **3. Dropping.** The release calls `AddPane`. Tests: each side; the keys and the list's cursor stay; letting go outside and esc leave the model and the server as before the press; esc reaches no program and neither does the release after it; Projects takes sessions only.
- [x] **4. Showing it.** `dropLayers` in `view.go`, the words in `strip.go`. Tests: the lit cells are the rect and name the tab; no room is said on the pane and in the bar; a float is drawn over it; nothing is drawn with no drag.
- [x] **5. A pane by its title.** `holdPress` keeps a press on a pane's top row. Tests: moves to another side; a click still gives the keys; the side view's name in the title still works; no split, no change.
- [x] **6. Finish.** README's mouse rows. Try it by hand in a throwaway InOut. Merge `split-panes` once 0A1 posts the combined commit. Full `internal/app` run. Fresh review against this plan. `status` to main.
