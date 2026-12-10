# Popover float Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Any InOut plugin can declare a `[[spaces]]` block with `kind = "popover"`, which opens as a float at the top centre of the tab area, sized to the plugin's maximum and drawn only as tall as the program's content, with no tab row or keys row. The opening key again or a tab switch hide it and its program keeps running; it ends when the program exits, through `space/close`, or through prefix close tab after a confirm.

**Architecture:** A popover is a space with a kind and a size. The manifest, catalogue and protocol carry the three new fields; the server treats a popover exactly as a space (one per owner tab and space, reused on the next open). All drawing and behaviour changes live in `internal/app/float.go` (and the cursor in `view.go`), switching on "is the shown float a popover".

**Tech Stack:** Go, Bubble Tea, lipgloss, `charmbracelet/x/ansi`. Tests with `go test -race`.

**Spec:** `docs/superpowers/specs/2026-12-09-dr-popover-design.md`. Read it before any task.

## Global Constraints

- Work only in `/Users/aaronmachin/inout-dr-popover` on branch `dr-popover`. Never run against A's live InOut: no `make install`, no `inout restart`, no `inout` command without temporary `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR`.
- Files you may change: `internal/plugin/manifest.go`, `internal/plugin/catalogue.go`, `internal/protocol/protocol.go`, `internal/server/spaces.go`, `internal/server/plugins.go`, `internal/app/float.go`, `internal/app/view.go`, `internal/app/plugins.go`, `plugins/tally/**`, and their `_test.go` files. If a task genuinely needs another file (most likely `internal/app/model.go` for a field, or `internal/app/keypress.go`), stop and report back instead of editing it.
- `kind` is `""`, `"space"` or `"popover"`. `width` 20 to 200, `height` 3 to 60, required on a popover, refused on a space. `icon` optional on a popover only.
- Geometry (tab area `tw x th`): content width `cw = min(width, tw-4)`, terminal rows `ch = min(height, th-3)`; doesn't fit if `cw < 20` or `ch < 3`; drawn rows `dh` = last row with non-space text after `ansi.Strip`, plus one, clamped to `3..ch`; box `cw+2` by `dh+2` at `x = (tw-cw-2)/2`, `y = 1` relative to the tab area; terminal at box `x+1, y+1`.
- Error strings: lowercase, no trailing full stop, `space %q: ...` as the existing checks.
- Commits: `feat|fix|docs|test(area): plain sentence`. UK English in user-facing text, no em-dashes.
- Before each commit: `make test` and `make lint` pass.

## Review Focus

- A tab with a space float open when the popover opens: the popover shows, and closing it returns to the tab, not the space float. Test in Task 4.
- The popover's program exits while other space floats exist on that tab: keys go back to the tab, no space float pops up. Test in Task 4.
- A window resize while open, from large to below the 20 x 3 floor: the popover hides with the notice. Test in Task 4.
- The program has drawn nothing yet (all rows blank): the box is 3 rows tall, not 0. Test in Task 3.
- Opening a popover asks the server for nothing else: no hidden shell float under it. Test in Task 4.
- Reopening a hidden popover on the same tab shows the same program, with no `new` and no `close`. Test in Task 4.

---

### Task 1: Manifest fields and checks

**Files:**
- Modify: `internal/plugin/manifest.go` (`Space` struct ~:119, `checkSpaces` ~:519)
- Test: `internal/plugin/manifest_test.go` (rows in `TestParseRefuses` ~:254; a new pass test beside `TestSpaceIconsPass` ~:835)

**Interfaces:**
- Produces: `plugin.Space` gains `Kind string \`toml:"kind"\``, `Width int \`toml:"width"\``, `Height int \`toml:"height"\``; `const SpaceKindPopover = "popover"`; `func (s Space) Popover() bool`. Catalogue clones `Space` as is (`catalogue.go:359`), so no catalogue change unless a test shows one.

- [ ] **Step 1: Write failing tests.** `TestPopoverPasses`: `tallyManifest` plus a `[[spaces]]` block `id = "tally.peek"`, `title = "Tally"`, `kind = "popover"`, `width = 40`, `height = 8`, `command = ["bin/tally", "peek"]` and no icon parses, and `m.Spaces[...]` has `Kind "popover", Width 40, Height 8`, `Popover() == true`. Refusal rows, each with the words to find:
  - kind `"drawer"`: `space "tally.peek"`, `kind "drawer" must be "space" or "popover"`
  - popover with width 300: `width 300: must be 20 to 200`; width 19 likewise
  - popover with height 2: `height 2: must be 3 to 60`; height 61 likewise
  - popover missing height: `a popover needs width and height`
  - a plain space with `width = 40`: `width and height are only for a popover`
  - a plain space with no icon still refused as today
- [ ] **Step 2:** `go test ./internal/plugin/ -run 'TestPopoverPasses|TestParseRefuses'`, expect FAIL (unknown field kind).
- [ ] **Step 3:** Add the fields, constant and method; extend `checkSpaces` in the order kind, size, then icon (skipped for a popover).
- [ ] **Step 4:** Same command, expect PASS. Then `make test` and `make lint`.
- [ ] **Step 5:** Commit `feat(plugin): spaces can be popovers with a width and height`.

### Task 2: Protocol, plugin info and popovers on the server

**Files:**
- Modify: `internal/protocol/protocol.go` (`PluginSpace` ~:606), `internal/server/plugins.go` (where `PluginsInfo.Spaces` is built ~:738), `internal/server/spaces.go` (`Tabs.OpenSpace` ~:29, `Server.openSpace` ~:88)
- Test: `internal/server/plugins_test.go` or a new `internal/server/popover_test.go`

**Interfaces:**
- Consumes: `plugin.Space.Kind/Width/Height`, `Space.Popover()` (Task 1).
- Produces: `protocol.PluginSpace` gains `Kind string \`json:"kind,omitempty"\``, `Width int \`json:"width,omitempty"\``, `Height int \`json:"height,omitempty"\``.

- [ ] **Step 1: Failing tests.** `TestPluginsInfoCarriesPopover`: a plugin declaring the Task 1 popover shows up in the plugins message with `Kind "popover", Width 40, Height 8`. `TestPopoverOpenedAgainGivesSameTab`: open the popover over tab A (the existing space test helpers in `internal/server` show how), note its tab id, open it again over A twice without closing: the same tab id comes back each time and it is still running.
- [ ] **Step 2:** Run them, expect FAIL.
- [ ] **Step 3:** Add the fields; fill them where `PluginSpace` is built. `OpenSpace` needs no popover case: it returns the existing record for this owner and space, as for any space.
- [ ] **Step 4:** Run, expect PASS; `make test`, `make lint`.
- [ ] **Step 5:** Commit `feat(server): popovers reach the window`.

(Built first as "always opens fresh", closing the old tab on every open; replaced when A changed the lifetime so the program keeps running.)

### Task 3: Where a popover sits and how it is drawn

**Files:**
- Modify: `internal/app/float.go` (`floatRect` ~:222, `floatInner` ~:236, `termOrigin` ~:213, `floatFits` ~:242, `floatBox` ~:506, `spaceTabs`/`floatTabsRow` ~:540, `spaceTabAt` ~:575), `internal/app/plugins.go` (where plugin info is kept, so a space's kind and size can be looked up), `internal/app/view.go` (cursor ~:185-206)
- Test: `internal/app/float_test.go` (new `TestPopover...` tests; harness `start`, `h.server`, `h.view`, `h.plain`, `last(t, typ)` from `model_test.go`)

**Interfaces:**
- Consumes: `protocol.PluginSpace.Kind/Width/Height` (Task 2).
- Produces, in `float.go`:
  - `func popoverRect(tw, th, width, height, drawn int) (x, y, w, h, termRows int, ok bool)`: pure geometry relative to the tab area, per Global Constraints; `w, h` is the box, `termRows` is `ch`.
  - `func drawnRows(lines []string, max int) int`: last row with non-space text after `ansi.Strip`, plus one, clamped to `3..max`.
  - `func (m *Model) popoverOf(floatID string) (width, height int, ok bool)`: looks the float's `TabInfo.Space` up by its bare id (after the `/`) in the plugin info.
  - `func (m *Model) shownPopover() bool`: the shown float is a popover.

- [ ] **Step 1: Failing tests.**
  - `TestPopoverRect` (table, popover asking 100 x 24, drawn 6): tab 200x50 gives box 102x8 at 49,1, termRows 24; 90x29 gives 88x8 at 1,1, termRows 24; 40x10 gives 38x8 at 1,1, termRows 7; 22x10 gives ok false.
  - `TestDrawnRows`: all blank lines give 3; text on row 5 (0-based 4) of 24 gives 5; text on the last row gives 24; a row of only spaces with ANSI colour counts as blank.
  - `TestPopoverDrawsWithoutTabsOrKeysRow`: start 120x32, plugin info with the popover, a float tab whose `Space` is `tally/tally.peek`, shown; the show message sizes the float's terminal at `cw x ch` (from `popoverRect` on the tab area); the view at row `by` is the top border, `by+1` is the program's first line (not a tab row), and no row contains the float keys row text; the tab underneath is visible to the left of the box.
  - `TestPopoverHeightFollowsContent`: the float's screen has text on 2 rows, the box is 5 rows tall (3 minimum plus border); after the screen gains text on row 10 the box is 12 tall.
  - `TestPopoverNotInSpaceTabs`: a tab with a space float and a popover lists only the space float in `spaceTabs`.
  - `TestPopoverCursorHiddenBelowBox`: cursor on row 10 with 2 rows drawn is not drawn.
- [ ] **Step 2:** `go test ./internal/app/ -run 'Popover|DrawnRows'`, expect FAIL.
- [ ] **Step 3:** Implement the helpers; make `floatRect`, `floatInner`, `termOrigin`, `floatFits`, `floatBox`, `spaceTabs` and `spaceTabAt` take the popover path when `shownPopover()`. `floatInner` returns the terminal size (`cw` minus gutter as today, `ch`); `floatRect` returns the drawn box. Leave other `termArea()` callers on the terminal size.
- [ ] **Step 4:** Run, expect PASS; `make test`, `make lint`.
- [ ] **Step 5:** Commit `feat(app): popovers sit at the top centre, as tall as what they draw`.

### Task 4: Opening, keys and closing

**Files:**
- Modify: `internal/app/float.go` (`toggleSpace` ~:147, `newSpaceTab` ~:111, `shownFloat` ~:66, `switchSpace` ~:88, `closeFloat` ~:288, `hideFloat` ~:356, `hideFloatIfTooSmall` ~:250, `floatsChanged` ~:454)
- Test: `internal/app/float_test.go`, `internal/app/spaces_test.go` (the `notesInfo` pattern, with a popover command added)

**Interfaces:**
- Consumes: `shownPopover`, `popoverOf` (Task 3).
- Produces: `func (m *Model) hidePopover()`: forgets the focused tab's popover ask, hides the float, `syncShow()`. Every hiding route calls it; nothing in it sends `close`. `func (m *Model) popoverTab(owner, space string) string`: the tab's running popover of that space, from `m.floats`.

- [ ] **Step 1: Failing tests** (each hiding test asserts no `close` is sent and that the next show message focuses the tab underneath):
  - `TestPopoverCommandOpensAndHides`: running the popover command sends `new` with `FloatOf` and `Space`; keys pressed before it arrives are held and reach it once it's there, and nothing else (no shell float `new`) is sent; running the command again hides it; once more shows the same tab with no `new`.
  - `TestPopoverKeysGoToIt`: while shown, a typed key is sent to the popover's tab; after hiding, to the tab.
  - `TestPopoverHidesOnTabSwitch`: next tab hides it and focuses the next tab (one press, not two); back on the first tab the command shows the same program.
  - `TestPopoverPrefixTabKeysHideIt`: prefix next, previous and new tab hide it and then do what they would without it.
  - `TestPopoverPrefixCloseTabAsksThenEndsIt`: prefix close tab asks "Close <title>? Its program stops."; no keeps it; yes sends `close` for the popover only and the tab underneath stays.
  - `TestPopoverProgramExitGivesKeysBack`: the tab has a space float too; the popover's tab disappears from Tabs; `floatShown` is false and keys go to the tab, not the space float.
  - `TestPopoverCoversSpaceFloat`: a space float shows, opening the popover shows the popover; hiding it leaves no float shown.
  - `TestPopoverReplacesPopover`: popover A shows, running popover B's command hides A (no `close`) then opens B; A's command then shows A again.
  - `TestPopoverHidesWhenTooSmall`: resize to 22x10 hides it with the existing too-small notice.
  - `TestPopoverLetGoOfStaysHiddenWhenItComes`: a popover let go of while starting (tab switch, or the key pressed twice) arrives and stays hidden, with no `close`; the command shows it. Pressed three times, the waiting ask gets the one tab and it shows.
  - `TestUnaskedPopoverLeftAlone`: a popover this window didn't ask for stays hidden until the server says to show it.
- [ ] **Step 2:** `go test ./internal/app/ -run Popover`, expect FAIL.
- [ ] **Step 3:** Implement per the spec's Keys and Closing sections. `switchSpace` and `newSpaceTab` on a popover call `hidePopover()` then `m.do(<the same action>)` so `do()` (`keypress.go`) takes the normal path now that no float shows. `newSpaceTab` for a popover shows `popoverTab` when there is one and sends `new` only when there isn't. `closeFloat` on a popover uses the space float's confirm and close. `askFloat` asks for nothing while a popover shows or is being made. Exclude popovers from `shownFloat`'s fallbacks so held keys wait for the popover.
- [ ] **Step 4:** Run, expect PASS; `make test`, `make lint`.
- [ ] **Step 5:** Commit `feat(app): popovers take the keys and hide, keeping their program`.

### Task 5: Tally's test popover

**Files:**
- Modify: `plugins/tally/inout-plugin.toml`, `plugins/tally/main.go`
- Create: `plugins/tally/peek.go`, `plugins/tally/peek_test.go`

**Interfaces:**
- Consumes: the manifest shape (Task 1).
- Produces: `tally peek`, a program that draws the turn counts it can read (or "No turns counted yet") and the line "esc closes", and exits 0 on esc or q.

- [ ] **Step 1: Failing tests.** In `peek_test.go`: the peek model's view contains "esc closes"; sending esc returns `tea.Quit`; q likewise. In `internal/plugin/manifest_test.go`, `TestTallyManifestParses` (if not already present) parses `plugins/tally/inout-plugin.toml` and finds `tally.peek` as a popover 40 x 8 with key `ctrl+shift+l`.
- [ ] **Step 2:** `cd plugins/tally && go test ./...` and `go test ./internal/plugin/`, expect FAIL.
- [ ] **Step 3:** Add the `[[spaces]]` block from the spec, a `[[commands]]` `tally.peek` with `space = "tally.peek"`, and a `[[keys]]` entry `ctrl+shift+l` for it (same form as tally's existing `[[keys]]`); add the `peek` subcommand.
- [ ] **Step 4:** Run, expect PASS; `make test`, `make lint`.
- [ ] **Step 5:** Commit `feat(tally): a popover to prove popovers work`.

### Task 6: See it in a throwaway InOut (done by the main session, not a subagent)

- [ ] Build to a temp folder, set fresh `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` (short path), unset `INOUT_SOCKET` and `INOUT_TAB_ID`, `inout plugin install <copy of plugins/tally> --yes`, start InOut in a shell tab of my own, press ctrl+shift+l: a small box at the top centre with the tab visible around it, no tab or keys row. esc ends it; ctrl+shift+l twice opens and hides, a third time shows the same program; a tab switch hides it; prefix close tab asks, then ends it. Capture with `inout tab read` on that throwaway server for the status post.

## Order

Tasks 1 to 5 run in order (each consumes the one before), except Task 5's manifest part, which only needs Task 1. Task 6 after Task 5. No task depends on another workstream.
