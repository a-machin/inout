# Stage 5 Parity Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The settings page, the `tabBarWidth` and `reopenTabs` settings, settings that apply without a restart, and the small floatterm gaps the parity sweep found.

**Architecture:** Settings gain two fields and an ordered single-key writer. The app reloads and applies settings after the page saves and tells the server, which swaps its own copy (an atomic pointer) and tells the other windows. The page is a new app mode drawn with the dropped-list helpers in `droplist.go`.

**Tech Stack:** Go, Bubble Tea v2 (`charm.land`), lipgloss v2.

**Spec:** `docs/superpowers/specs/2026-12-04-stage-5-parity-design.md`

## Global Constraints

- Never touch A's live InOut: tests set `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blank `INOUT_SOCKET` and `INOUT_TAB_ID`. Never run an installed `inout`, `make install` or `inout restart`; never write under `~/.config/inout` or `~/.local/share/inout`; never write `~/.claude/settings.json`.
- `make build test lint` passes. `TestInfoIsQuick` and `TestReplayOnConnect` are known flaky: rerun alone.
- Commit messages follow the repo's style (`feat(app): ...`, plain UK English, no em-dashes) and end with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- `tabBarWidth` default 28, range 16 to 60. `reopenTabs` default `true`.
- Full bar from `width + 72` columns, rail from 60, nothing below. Rail stays 4.
- Page opens with the prefix then `,` and "Settings" in the palette; action name `settings`; its direct keys `ctrl+shift+,` and `ctrl+<` come in Task 7.
- Any plugin-facing or popup UI must look, move and take keys (vim keys too) exactly as the native lists do.
- Comments and user-facing text in the codebase's voice: plain sentences, UK spelling.

## Review Focus

- A `settings.json` that doesn't parse must never be overwritten by the page (Task 1 test, Task 5 test).
- A hand-ordered file with unknown keys keeps its order and unknown keys after one setting changes (Task 1 test).
- Settings swapped on the server while tabs are being opened must not race under `-race` (Task 3 test).
- A narrow window with a wide `tabBarWidth` (60 in a 110-column window) still gets a rail, not a bar that leaves no room (Task 2 test).
- `reopenTabs` off must never stop or replace a tab whose program still runs (Task 4 test).

---

### Task 1: Settings fields and the single-key writer

**Files:**
- Modify: `internal/settings/settings.go`
- Create: `internal/settings/write.go`
- Test: `internal/settings/settings_test.go`, `internal/settings/write_test.go`

**Interfaces:**
- Produces: `Settings.TabBarWidth int` (`json:"tabBarWidth"`), `Settings.ReopenTabs bool` (`json:"reopenTabs"`); consts `MinTabBarWidth = 16`, `MaxTabBarWidth = 60`, `DefaultTabBarWidth = 28`; `func Set(path, key string, value any) error` where `key` is a top-level name or `parent.child` for one nested level (`keyPopup.corner`); `var ErrUnreadable` wrapped when the file exists but doesn't parse.

- [ ] **Step 1: Failing tests.** `TestTabBarWidthDefaultAndClamp`: no file gives 28 and `ReopenTabs` true; `{"tabBarWidth": 5}` gives 16; `{"tabBarWidth": 99}` gives 60; `{"reopenTabs": false}` gives false. `TestSetKeepsOrderAndUnknownKeys`: file `{"zeta":1,"vim":true,"keyPopup":{"corner":"top-left","delayMs":300},"future":{"a":[1,2]}}`; `Set(p, "vim", false)` then `Set(p, "keyPopup.delayMs", 0)`; the file's top-level keys in order are `zeta, vim, keyPopup, future`, `vim` is false, `keyPopup.corner` still `top-left`, `delayMs` 0, `future` unchanged, and the file is indented by two spaces and ends in a newline. `TestSetAddsMissingKey`: `Set(p, "tabBarWidth", 32)` on `{"vim":true}` appends it last. `TestSetCreatesFile`: missing file gives `{"tabBarWidth": 32}` only. `TestSetRefusesBrokenFile`: file `{"vim": tru`; `Set` returns an error that `errors.Is(err, ErrUnreadable)` and the file's bytes are unchanged.
- [ ] **Step 2:** `go test ./internal/settings/` fails.
- [ ] **Step 3: Implement.** Defaults and clamping in `defaults()`/`Load`. `Set` reads the top-level object with `json.Decoder` tokens into an ordered list of `(key, json.RawMessage)`; for a dotted key it does the same one level down on that value (creating `{}` when missing); marshals `value`, replaces in place or appends, re-encodes with `json.Indent(…, "", "  ")`, writes to `path+".tmp"` and renames it over `path` (creating the folder if missing).
- [ ] **Step 4:** `go test ./internal/settings/` passes.
- [ ] **Step 5:** README settings table gains `tabBarWidth` (28) and `reopenTabs` (true) with one sentence each in the paragraph under it. Commit `feat(settings): tabBarWidth, reopenTabs and writing one setting in place`.

### Task 2: The tab bar's width

**Files:**
- Modify: `internal/layout/layout.go`, `internal/app/model.go`, `internal/app/motion.go`, any test using `FullBarCols` or `BarCols`
- Test: `internal/layout/layout_test.go` (create if missing), `internal/app/rail_test.go`

**Interfaces:**
- Consumes: `Settings.TabBarWidth` (Task 1).
- Produces: `func BarCols(cols, width int, rail, zoom bool) int`; `FullBarCols` is removed in favour of `settings.DefaultTabBarWidth`; `func (m *Model) fullBarWidth() int` in the app (the setting, clamped).

- [ ] **Step 1: Failing tests.** `TestBarColsWidth`: `BarCols(100, 28, false, false) == 28`; `BarCols(99, 28, …) == 4`; `BarCols(110, 40, …) == 4`; `BarCols(112, 40, …) == 40`; `BarCols(59, 28, …) == 0`; rail and zoom as today. App test: a model with `TabBarWidth: 40` at 140 columns draws the bar 40 wide (the tab's origin x is 41 when framed).
- [ ] **Step 2:** tests fail.
- [ ] **Step 3: Implement.** Full bar when `cols >= width+72`. `barWidth()` and the slide in `motion.go` pass `m.fullBarWidth()`.
- [ ] **Step 4:** `go test ./internal/layout/ ./internal/app/` passes.
- [ ] **Step 5:** Commit `feat(app): the tab bar's width is a setting`.

### Task 3: The server's settings can change while it runs

**Files:**
- Modify: `internal/server/tabs.go`, `internal/server/claude.go`, `internal/server/closed.go`, `internal/server/notify.go`, `internal/server/pins.go`, `internal/server/restore.go`, `internal/server/server.go`, `internal/server/client.go`, `internal/protocol/protocol.go`
- Test: `internal/server/settings_test.go`

**Interfaces:**
- Produces: `protocol.TypeSettingsChanged = "settings-changed"` (app to server: reload; server to app: reload, sent to every window but the one that asked); `func (ts *Tabs) cfg() settings.Settings` reading an `atomic.Pointer[settings.Settings]`; `func (ts *Tabs) setSettings(s settings.Settings)`; the server reloads from `paths.Settings()` (or a path option the tests set) and keeps the old settings, logging, when the file can't be read.

- [ ] **Step 1: Failing tests.** `TestSettingsChangedReloads`: start a test server with settings file A (`shell` `/bin/sh`), rewrite the file with `shell` `/bin/bash`, send `settings-changed` from window 1; a tab opened after it runs `/bin/bash -l` (check the record's Argv), window 2 receives `settings-changed` and window 1 doesn't. `TestSettingsSwapRace`: open tabs in a loop on one goroutine while another calls `setSettings` 100 times; passes under `-race`. Follow the existing server tests' helpers for starting a server and windows.
- [ ] **Step 2:** `go test -race ./internal/server/ -run Settings` fails.
- [ ] **Step 3: Implement.** Replace every `ts.settings.X` / `tabs.settings` read with `ts.cfg().X`. The plugin host's `Settings:`/`Reserved:` at start keep the value at start. Handle the message in `client.go`.
- [ ] **Step 4:** `go test -race ./internal/server/` passes.
- [ ] **Step 5:** Commit `feat(server): settings-changed reloads the server's settings and tells the other windows`.

### Task 4: reopenTabs off sends lost tabs to the tab history

**Files:**
- Modify: `internal/server/restore.go`, `internal/server/closed.go`
- Test: `internal/server/restore_test.go` (or the file holding Start's tests)

**Interfaces:**
- Consumes: `ts.cfg().ReopenTabs` (Tasks 1, 3).
- Produces: `func (ts *Tabs) keepLostLocked(rec store.TabRecord, after string)`: adds a record that never ran in this server to the front of the closed tabs, as `keepClosedLocked` does for a live entry, and saves `closed.json`.

- [ ] **Step 1: Failing tests.** `TestReopenTabsOffKeepsLostTabsInHistory`: records for a tab whose holder answers and a bar tab whose holder is gone with no exit file; with `ReopenTabs: false`, after `Start` the first tab is running, the second isn't, and `ClosedTabs()[0].Record.ID` is the second's id with its `After` set from the order. A float whose owner was lost is dropped, not kept. `TestReopenTabsOnRestoresAsBefore`: the same records with true restore both (the existing tests should already cover it; keep them passing).
- [ ] **Step 2:** tests fail.
- [ ] **Step 3: Implement** in `startOne`/`bringBack`: when the holder is gone without an exit file and `ReopenTabs` is false, don't launch; for an `InBar()` record call `keepLostLocked`, then drop it as a failed restore is dropped (pins kept with the closed record, as `keepClosedLocked` keeps them). Send `closedTabsChanged` once after the restore loop if any were kept.
- [ ] **Step 4:** `go test -race ./internal/server/` passes.
- [ ] **Step 5:** Commit `feat(server): with reopenTabs off, tabs whose program was lost wait in the tab history`.

### Task 5: The window applies settings again

**Files:**
- Create: `internal/app/applysettings.go`
- Modify: `internal/app/model.go` (message handling), `internal/app/palette.go` (the "Reload settings" entry), `internal/keys/keys.go` (`ReloadSettings` action, palette only)
- Test: `internal/app/applysettings_test.go`

**Interfaces:**
- Consumes: `settings.Load`, `protocol.TypeSettingsChanged`.
- Produces: `func (m *Model) applySettings(s settings.Settings)` (sets `m.set`, rebuilds the keymap with plugins' keys, the navs that take vim, the theme's icons, and calls `syncShow` when the bar's width changed); `func (m *Model) reloadSettings(tellServer bool) error` (loads `m.settingsFile`; on error shows the strip notice "settings.json can't be read: <err>" and keeps what it had; on success applies and, when `tellServer`, sends `settings-changed`); `keys.ReloadSettings Action = "reload-settings"`, label "Reload settings".

- [ ] **Step 1: Failing tests.** `TestReloadSettingsAppliesVimAndPrefix`: model on a temp settings file, rewrite it with `"vim": false, "prefix": "ctrl+a"`, call `reloadSettings(true)`; `ctrl+a` then `t` opens a new tab (assert the message sent), `j` in the tab history no longer moves, and a `settings-changed` message was sent. `TestReloadSettingsWidthResizes`: rewriting `tabBarWidth` to 40 sends a new `show` with the smaller tab size. `TestSettingsChangedFromServerReloadsWithoutEcho`: a `settings-changed` from the server applies and sends nothing back. `TestBrokenSettingsKeepsCurrent`: a broken file leaves `m.set` as it was and the strip says "settings.json can't be read".
- [ ] **Step 2:** tests fail.
- [ ] **Step 3: Implement.** Look at how `New` sets up from `Options.Settings` and route both through `applySettings` so nothing is missed.
- [ ] **Step 4:** `go test ./internal/app/ ./internal/keys/` passes.
- [ ] **Step 5:** Commit `feat(app): settings apply without a restart, and Reload settings in the palette`.

### Task 6: The settings page

**Files:**
- Create: `internal/app/settingspage.go`
- Modify: `internal/app/model.go` (`modeSettings`, field `settingsPage *settingsPage`, and the mode lists that name `modeTabHistory`), `internal/app/keypress.go`, `internal/app/mouse.go`, `internal/app/view.go`, `internal/app/topbar.go`, `internal/keys/keys.go` (action `Settings = "settings"`, label "Settings", prefix `,` in the "View" group)
- Test: `internal/app/settingspage_test.go`

**Interfaces:**
- Consumes: `settings.Set`, `settings.ErrUnreadable` (Task 1), `m.reloadSettings` (Task 5), `dropList`, `dropKey`'s moves, `m.raisedBox`, `NewInput`.
- Produces: `type settingRow struct { key, label, about string; kind rowKind; choices []choice; min, max, step int }` with kinds `rowChoice, rowBool, rowNumber, rowText, rowWords, rowKey, rowShown`; `var settingsRows []settingRow` in the spec's order with the spec's bounds; `func (m *Model) openSettings()`, `closeSettings()`, `settingsKey(k string)`, `settingsClick(x, y int)`, `settingsBox() (box string, x, y int)`.

- [ ] **Step 1: Failing tests.** Golden-free assertions on `settingsBox()` text (strip ANSI): `TestSettingsPageRows` lists every label in the spec's order and shows `‹ 28 ›` on Tab bar width when selected. `TestSettingsChangeWritesFile`: open, move to Tab bar width, `l` writes `30` to the temp file and the bar redraws 30 wide; `h` from 16 stays 16. `TestSettingsChoiceStopsAtEnds` and `TestSettingsEnterCyclesChoice` on Tab icons. `TestSettingsTypedNumberOutOfRange`: Enter on Tab bar width, clear, type `99`, Enter: file unchanged, strip says "Tab bar width must be 16 to 60". `TestSettingsPrefixCapture`: Enter on Prefix, press `ctrl+a`: file has `"prefix": "ctrl+a"` and the keymap's prefix is `ctrl+a`; pressing `x` instead leaves it and says the prefix needs ctrl or alt. `TestSettingsTextRow`: Edit program typed `code -w` saves `["code","-w"]`. `TestSettingsShownRowDoesNothing` on Keys. `TestSettingsBrokenFile`: broken file, page shows defaults, its description line has "can't be read", `l` leaves the file's bytes unchanged. `TestSettingsEOpensFile`: `e` sends a new-tab message running the edit program on the settings file and closes the page. `TestSettingsPrefixCommaToggles` and Esc close. `TestSettingsVimOff`: with vim off, `j` doesn't move, the arrows do. `TestSettingsClickPicksChoice`: a click on "symbols" in Tab icons' row saves it; a click outside closes.
- [ ] **Step 2:** tests fail.
- [ ] **Step 3: Implement.** Width `min(80, tabW-4)`, at least the toast's width when there's room; rows drawn as label padded to 24 then the value; a rule then the selected row's `about` (wrapped to one or two lines) above the footer `" ←/→ change   enter edit   e settings.json   j/k move   esc close "` (h/l and j/k with vim on, `dropMoves`), with a short form when it doesn't fit. While a text box or the prefix capture is up, keys go to it first. Each save calls `settings.Set` then `m.reloadSettings(true)`. The text box draws in place of the value with the rename's cursor style. Every row's `about` sentence says when it applies (window-side ones "Applies now", shell and scrollback "Applies to tabs opened from now on", reopenTabs "Applies the next time InOut's server starts", plugins "Edit in settings.json; plugins pick it up after inout restart").
- [ ] **Step 4:** `go test ./internal/app/ ./internal/keys/` passes.
- [ ] **Step 5:** README: the prefix table gains `,` Settings; a "The settings page" paragraph under "Settings and state"; `settings` and `reload-settings` in the list of `keys` names. Commit `feat(app): the settings page`.

### Task 7: Tab bar keys and key aliases

**Files:**
- Modify: `internal/keys/keys.go` (default direct keys), `internal/app/keypress.go` (the tab bar's keys), `internal/app/strip.go` if the bar's hints list its keys
- Test: `internal/keys/keys_test.go`, `internal/app/tabbar_test.go`

**Interfaces:**
- Consumes: `keys.Settings` action (Task 6).
- Produces: default direct keys `NextTab` += `ctrl+shift+\`; `MoveTabEarlier` += `ctrl+alt+up`, `ctrl+alt+left`; `MoveTabLater` += `ctrl+alt+down`, `ctrl+alt+right`; `Settings` = `ctrl+shift+,`, `ctrl+<`.

- [ ] **Step 1: Failing tests.** Keymap: each new key resolves to its action, and a `keys` setting of `{"next-tab": ""}` removes `ctrl+shift+\` along with the rest (match how existing multi-key actions behave). Check with `keys.ValidName` that each name is valid; if `ctrl+shift+,` isn't, use the name the key parser produces for it and say so in the report. Tab bar: in the bar with vim on, `q` leaves the bar as Esc does; `l` moves the highlight down and `h` up; `L` moves the selected tab down and `H` up (as `J`/`K`). With vim off, `h`/`l`/`H`/`L` do nothing and `q` still leaves.
- [ ] **Step 2:** tests fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4:** `go test ./internal/keys/ ./internal/app/` passes.
- [ ] **Step 5:** README: the direct keys table gains the aliases (`ctrl+shift+n` / `ctrl+shift+\`, `ctrl+alt+↑`/`←` and `↓`/`→`) and `ctrl+shift+,` Settings; "In the tab bar" sentence gains `q`, `h`/`l` and `H`/`L`. Commit `feat(app): the floatterm's tab bar keys and key aliases`.

### Task 8: Key hints setting

**Files:**
- Modify: `internal/settings/settings.go`, `internal/app/strip.go`, `internal/app/settingspage.go` (a row "Key hints", shown / hidden, after Top bar)
- Test: `internal/settings/settings_test.go`, `internal/app/strip` tests (find the file testing the strip's hints), `internal/app/settingspage_test.go`

**Interfaces:**
- Produces: `Settings.KeyHints bool` (`json:"keyHints"`), default true.

- [ ] **Step 1: Failing tests.** Default true; with `KeyHints: false` the strip has no key hints (assert a hint text that shows by default, such as the tab bar's key, is absent) but a waiting count `● 1 waiting` and a notice still show. The page has the "Key hints" row and toggling it writes `"keyHints": false`.
- [ ] **Step 2:** tests fail. **Step 3:** implement. **Step 4:** `go test ./internal/settings/ ./internal/app/` passes.
- [ ] **Step 5:** README settings table and paragraph. Commit `feat(app): keyHints hides the strip's key hints`.

### Task 9: Restoring Claude tabs whose conversation has gone, and saying what a restore did

**Files:**
- Modify: `internal/server/restore.go`, `internal/server/closed.go` (reopen), `internal/claude/` (a transcript lookup, if none exists already: search the package first)
- Test: `internal/server/restore_test.go`, `internal/claude/*_test.go`

**Interfaces:**
- Produces: `func claude.TranscriptExists(home, session string) bool` (any `<home>/.claude/projects/*/<session>.jsonl`; reuse an existing lookup if the package has one); the server's toast via the existing server toast path (find how "Moved Claude Code's InOut hooks" is toasted and use the same).

- [ ] **Step 1: Failing tests.** With a temp HOME: a restored Claude record whose transcript exists starts with `--resume <id>`; one whose transcript is missing starts a fresh `claude` in its folder (the Argv the record had at first, as `restored` does when no session is known) and the session id is cleared. The same for `Reopen` from the tab history. A `Start` that relaunched 3 tabs, one fresh, ends with one toast "Reopened 3 tabs · 1 started fresh, its conversation had gone" ("3 tabs · 2 started fresh, their conversation had gone" for plurals); a `Start` that only reattached sends none. With 2 or more Claude tabs to relaunch, a toast "Reopening 2 Claude tabs, one every 1.5 s" comes first. With `ReopenTabs` false (Task 4), tabs sent to the history don't count as reopened.
- [ ] **Step 2:** tests fail. **Step 3:** implement. **Step 4:** `go test -race ./internal/server/ ./internal/claude/` passes.
- [ ] **Step 5:** README: a sentence in the stage-1 restore paragraph (find where "come back after a Mac restart" is described, else the Install section's reload paragraph). Commit `feat(server): a Claude tab whose conversation has gone starts fresh, and a restore says what it did`.

### Final task: docs

- [ ] `docs/roadmap.md` Stage 5: mark the settings page, the two settings and the small gaps done (4 December); the overview "built as part of the Projects home page (agreed with that session)"; the InOut skill "waits for notes and Asks on main"; the larger missing items listed with a line each. README updated for anything not covered by earlier tasks. Commit `docs: stage 5 parity in the README and roadmap`.
