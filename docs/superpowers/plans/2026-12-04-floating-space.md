# Floating space Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each tab's floating terminal becomes a floating space with its own row of tabs that you switch, add to and close inside.

**Architecture:** The server allows several floats per owner (`new` with `floatOf` and `another`). The window keeps the space tab showing per owner and routes next, previous, new and close to the space while it's open.

**Tech Stack:** Go, Bubble Tea v2.

**Spec:** `docs/superpowers/specs/2026-12-04-floating-space-design.md`

## Global Constraints

- Tests never touch A's live InOut (temp state and config folders, blank `INOUT_SOCKET` and `INOUT_TAB_ID`).
- Plain `new` with `floatOf` keeps its meaning (first float, or a new one), so an older window still works.
- Keys row text: `ctrl+\ hide  ctrl+shift+n/p switch  ^t new  ^b x close` (built from the keymap, not hard-coded).

## Review Focus

- The space tab showing is closed from inside (its shell exits): the next one shows, or the space hides when none is left.
- Two quick `ctrl+t` presses before the server answers: two terminals, each shown in turn, no lost focus.
- Owner closed while its space is open: the space hides, no panic on a missing owner.
- Restart with three floats for one owner: all come back and the row lists all three.
- Changing the main tab by clicking the bar while the space is open hides it.

---

### Task 1: Server: several floats per tab

**Files:**
- Modify: `internal/protocol/protocol.go` (`Message.Another bool json:"another,omitempty"`), `internal/server/tabs.go` (`NewFloat`), `internal/server/client.go:167`, `internal/store/store.go` (comment: "a tab has at most one" goes)
- Test: `internal/server/tabs_test.go`

**Interfaces:**
- Produces: `func (ts *Tabs) NewFloat(owner, cwd string, another bool) (*Tab, error)`.

- [ ] **Step 1:** `TestNewFloatAnother`: `NewFloat(a, dir, false)` twice gives one float; `NewFloat(a, dir, true)` gives a second with a new id; closing `a` closes both (`waitEvent` removed for each). Run; FAIL.
- [ ] **Step 2:** Implement: with `another`, skip the "return the existing one" loop (pending and held-aside checks still apply only without it). Pass `m.Another` from client. Run `go test ./internal/server -run Float`; PASS. Commit "feat(server): A tab can have several floating terminals".

### Task 2: Window: the space's own row, switching, new and close

**Files:**
- Modify: `internal/app/float.go`, `internal/app/model.go` (fields), `internal/app/keypress.go` (`do` for NextTab, PrevTab, NewTab, CloseTab while `floatShown`), `internal/app/server.go` (tabs message: focus change hides), `internal/app/mouse.go` (click in the row picks a space tab)
- Test: `internal/app/float_test.go` (rewrite `TestNextAndPreviousMoveBetweenFloats`, which tests the old behaviour)

**Interfaces:**
- Produces: `func (m *Model) spaceTabs(owner string) []protocol.TabInfo` (owner's floats in order); `m.floatCur map[string]string` (owner → space tab showing); `func (m *Model) newSpaceTab(pin string)` (asks for another terminal, or a pin's tab when pin != "", and marks the owner's floats known so the new one shows when it comes); `shownFloat()` now returns `floatCur[focused]` when it still exists, else the owner's first.

- [ ] **Step 1:** Tests, harness 120×30 with threeTabs and `fa1`, `fa2` floats of `a`:
  - `TestSpaceSwitchesOwnTabs`: open, `ctrl+shift+n` shows `fa2`, again wraps to `fa1`, `ctrl+shift+p` to `fa2`; `h.m.focused` stays `a` throughout.
  - `TestSpaceNewTerminal`: open, `ctrl+t` sends `new` with `floatOf a, another true` and no plain new tab; the server adding `fa3` makes it the one shown.
  - `TestSpaceRemembersLast`: show `fa2`, hide, reopen: `fa2` shows.
  - `TestSpaceHidesOnTabChange`: open, click tab 2 in the bar: `floatShown` false, focused `b`.
  - `TestSpaceRowListsOnlyOwnTabs`: with `fb` for `b`, the box's top row has `⌗ 1` and `⌗ 2` and no text from `b`.
  - `TestSpaceCloseLastHides`: prefix `x` on an idle `fa1` (only one) sends close and hides.
- [ ] **Step 2:** Run; FAIL. Implement. The row is `⌗ <n> <name>` (pins: `📌 <n> <name>`, by `TabInfo.Pin != ""`, which the pins plan adds; until then everything is ⌗). Keys row per Global Constraints.
- [ ] **Step 3:** Run the app package; PASS (fix tests that asserted the old row of every tab's float). Update README's floating terminal section and the design's Decided row reference in `docs/roadmap.md` stays. Commit "feat(app): The floating terminal becomes a floating space per tab".
