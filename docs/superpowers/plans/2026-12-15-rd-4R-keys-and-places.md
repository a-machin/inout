# Keys and moving around (4R) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A can step through every tab in a project and every project from the keyboard, and the prefix menu shows every key under its level.

**Architecture:** One table in `internal/keys` gives the prefix keys, their groups and labels, and the menu is drawn from it. A new `internal/app/places.go` goes to a project's fixed rows in the main area and back again. The bottom bar's hints cover every state before they come out of the blocks.

**Tech Stack:** Go, Bubble Tea v2, lipgloss v2, toml manifests.

**Spec:** `docs/superpowers/specs/2026-12-15-rd-4R-keys-and-places-design.md`

## Global Constraints

- Nothing is built until `git -C /Users/aaronmachin/inout-redesign merge-base --is-ancestor rd-integration redesign` succeeds. Then `git merge redesign` into `rd-places`.
- Only the files in the brief's "What you may change", plus `places.go` (new), `internal/plugin/manifest.go` (groups), `internal/protocol/protocol.go` (own part) and the one server call in Task 8, which waits for main's yes.
- Never push, install, touch `main`, or run against A's InOut or `~/.claude`. Real runs go through `wt-run.sh 4R /Users/aaronmachin/inout-rd-places`.
- UK English, no em-dashes, the user is "A" in comments. Commit style `feat(app): ...`.
- Every key drawn is read from the keymap, never typed in.
- With vim off, arrows do what h/j/k/l do.
- Run tests as `env -u INOUT_TAB_ID -u INOUT_SOCKET go test ./internal/<pkg>/`.

## Review Focus

- A presses next twice quickly while the forum is still opening: it ends on the board, and the forum arriving late doesn't pull the window back (Task 3).
- A goes to the harness, the session they came from closes, and they press the key again: it goes to another session in the project, not to nothing (Task 2).
- A presses `ctrl+shift+s` with Everything picked: it goes to the window's project's harness, and again puts Everything back (Task 2).
- A has set `"palette": "shift+ctrl+k"` or `"cmd+j"` in settings: it works (Task 1).
- The window is 70 columns wide: the menu still opens, says `? has every key`, and esc closes it (Task 1).

## Order

Tasks 1 to 3 are in order. 4, 5 and 6 can run at once after 3. 7 needs 6. 8 needs main's yes. 9 is last. Parts marked **[4Q]** wait for 4Q's branch and are left as a follow-up commit if it isn't merged.

---

### Task 1: The key table and the prefix menu

Merged on its own by main, so 4Q, 4S and 4T add to the new table.

**Files:**
- Modify: `internal/keys/keys.go`, `internal/app/popup.go`, `internal/app/keypress.go` (`do`), `internal/app/strip.go` (`shortKey`), `internal/app/plugins.go:41-50`, `internal/plugin/manifest.go:96-127`, `internal/builtin/notes/inout-plugin.toml`, `internal/builtin/links/inout-plugin.toml`, `docs/plugins.md` (`keys.group`, `keys.label`)
- Test: `internal/keys/keys_test.go`, `internal/keys/menu_test.go` (new), `internal/app/popup_test.go`, `internal/plugin/manifest_test.go`

**Interfaces, produced:**

```go
const Board Action = "board"

// Group is a level in the prefix menu.
type Group string
const (
	GroupGlobal  Group = "Global"
	GroupProject Group = "Project"
	GroupSession Group = "Session"
	GroupView    Group = "View"
	GroupPlugins Group = "Plugins"
)

type MenuItem struct {
	Shown string   // "n p", "1-9", ": /"
	Keys  []string // every key after the prefix it stands for
	Label string   // at most 16 characters
}
type MenuGroup struct {
	Title Group
	Items []MenuItem
}
func (km Keymap) Menu() []MenuGroup // Global, Project, Session, View, Plugins; empty ones left out

// CanonKey is k with its modifiers in the decoder's order
// (ctrl, alt, shift, meta, hyper, super), cmd read as super.
func CanonKey(k string) string

type PluginKey struct{ Key, Command, Label string; Group Group; Short string } // Short is the menu's label, "" for Label
```

`PluginKey.Group` is worked out in `plugins.go`: the manifest's group if it's one of the four, else Session for a built-in, else Plugins.

- [ ] **Step 1: Tests in `internal/keys`**

```go
func TestMenuHasEveryPrefixKey(t *testing.T) {
	km := Resolve(settings.Default()).WithPlugins([]PluginKey{{Key: "prefix T", Command: "tally.reset", Label: "Reset the count", Group: GroupPlugins}})
	shown := map[string]bool{km.Prefix(): true} // the menu's last line has the prefix again
	for _, g := range km.Menu() {
		for _, it := range g.Items {
			for _, k := range it.Keys { shown[k] = true }
		}
	}
	for _, k := range km.PrefixKeys() {
		if !shown[k] { t.Errorf("prefix %s works but isn't in the menu", k) }
	}
}

func TestPrefixLetters(t *testing.T) {
	for k, want := range map[string]Action{
		"space": TopHarness, "S": Harness, "B": Board, "f": Forum, "e": Notes,
		"u": ReopenTab, "R": RecordFloat, "left": FocusLeft, "down": FocusDown, "up": FocusUp, "right": FocusRight,
	} { /* AfterPrefix(k) == want, and it's in the group the spec gives */ }
}

func TestCanonKey(t *testing.T) {
	for in, want := range map[string]string{
		"super+shift+ctrl+n": "ctrl+shift+super+n", "cmd+k": "super+k",
		"shift+ctrl+k": "ctrl+shift+k", "ctrl++": "ctrl++", "n": "n", "J": "J",
	} { /* CanonKey(in) == want */ }
}
```

Also: settings `{"palette": "shift+ctrl+k"}` gives `Direct("ctrl+shift+k") == Palette`; a manifest key `shift+ctrl+y` is found as `ctrl+shift+y`; `DirectKeysOf(Palette)` is `["ctrl+alt+p", "super+k"]`; every menu label is 16 characters or fewer.

- [ ] **Step 2: Run them.** `go test ./internal/keys/` fails to compile (`Menu` undefined).
- [ ] **Step 3: Implement.** `afterPrefix` becomes the spec's groups, each item with `shown`, `keys`, `actions` (one per key, for `n p`, `< >`, `J K` and the arrows) and `label`. `J K`, `v`, `X` and `|` aren't added here. `Resolve`, `WithPlugins`, `Direct` and `AfterPrefix` run keys through `CanonKey`. `ValidName` accepts `cmd`. `ctrl+space` after a ctrl prefix is still `space`.
- [ ] **Step 4: Run them.** PASS.
- [ ] **Step 5: Manifest tests.** Groups `Global`, `Project`, `Session`, `View`, `Tabs`, `Claude` load, `Nope` doesn't. Notes: `C` Session "Claude's summary", `E` Session "add a note", `O` Project "all notes", `a` Session "ask a question", `A` Session "asks". Links: `l` Session "links". Implement with the manifest's existing `label`.
- [ ] **Step 6: Popup tests** in `popup_test.go`, with every built-in plugin on:

```go
// at 100x30 and 200x50: every Shown and Label of Menu() is in the popup, the
// popup is inside the window above the bottom bar, and it has no "esc cancel".
func TestPopupShowsTheWholeMenu(t *testing.T)
// at 70x24: it's inside the window and its last line is "? has every key".
func TestPopupTooSmallSaysWhereTheRestIs(t *testing.T)
// the last line at 100x30 is "ctrl+b again, or a direct key, goes to the program"
func TestPopupSaysWhatGoesThrough(t *testing.T)
```

Plus goldens `prefix-menu-100x30` and `prefix-menu-200x50`.

- [ ] **Step 7: Implement `popup()`.** Fill columns with whole groups in order, starting a new column when the next group wouldn't fit the height (bar row less borders and the last line). Use the shortest height whose columns fit the room's width, so the groups sit side by side when there's width for it. If no height up to the window's fits, cut rows from the end and draw the small-window line. Delete `prefixPopupRows`, `prefixPopupRowsFrom`, `pluginPrefixKey` and `popupRow`. The bar's prefix line becomes `prefix › waiting for a key · esc cancel`.
- [ ] **Step 8: `do` gets `case keys.Board`** (`goToBoard`, which says "The top level has no board" there), `shortKey` draws super as `⌘`. Test both.
- [ ] **Step 9: Run** `go test ./internal/keys/ ./internal/plugin/ ./internal/app/ ./internal/cli/` and `make lint`. PASS.
- [ ] **Step 10: Commit** `feat(keys): the prefix menu has every key, by level`, then post to main that it's ready to merge, with the test lines.

### Task 2: Going to a project's fixed rows, and back

**Files:**
- Create: `internal/app/places.go`, `internal/app/places_test.go`
- Modify: `keypress.go` (`do`, `goToForum*`, `openForum`, `goToBoard`, `closeTab`, `renameTab`), `listblock.go` (`land`, `open`), `projects.go` (`open`, `number`, `land`), `everything.go` (`goToWaiting`), `siderail.go:208`, `col1edit.go:241`, `palette.go` (`paletteProjectActions`, `paletteAccept`), `col1rows.go` (`Open` of the harness row), `movepicker` entry `moveSession`

**Interfaces:**
- Consumes: `keys.Board` (Task 1), `SelectTab`, `askTab`, `mainAgentOf`, `topHarnessID`.
- Produces:

```go
func (m *Model) GoToFixed(project, which string) tea.Cmd // "harness", "forum", "board", "notes"
func (m *Model) fixedTab(project, which string) string   // its tab, "" when it isn't open
func (m *Model) fixedOf(tab string) (which string, ok bool)
func (m *Model) fixedKey(which string) tea.Cmd           // what the key does: go there, or back
func (m *Model) fixedComing() (project, which string, ok bool) // asked for and not here yet
func (m *Model) fixedCame(id, tab string) bool           // promised to 4Q in p317
func (m *Model) fixedRefused(id string) bool

type place struct { scope Scope; project, tab string; block BlockID }
```

- [ ] **Step 1: Tests** (`places_test.go`, on the fake server of `model_test.go`), each a name and what it asserts on `m.Selection()`, focus and what was sent:
  - `TestHarnessKeyGoesToTheMainAreaAndBack`: session a1, `ctrl+shift+s` gives Tab = main, no float; again gives a1 with the same block focused.
  - `TestFixedKeysGoBackOneAtATime`: S, f, f is the harness, then S is a1.
  - `TestFixedKeysDontLoop`: S, f, S is the harness, S is a1.
  - `TestGoingElsewhereForgetsTheWayBack`: S, then number 2, then S, S is session 2.
  - `TestBackToASessionThatClosed`: S, a1 closes, S is another session of the project.
  - `TestBackToEverything`: Everything picked, S, S has scope Everything again.
  - `TestAnotherProjectsHarnessGoesToThatProject`: from the palette in A to B: project B, scope Project, Tab = B's main, no float.
  - `TestProjectWithNoHarness`: notice `<name> has no harness`, selection unchanged.
  - `TestTopLevelHasNoForumOrBoard`, `TestTopLevelProjectHarnessKey` (notice "The top level has no project harness").
  - `TestMainHarnessRowShowsItInTheMainArea`: enter, click, `1` and j onto it; `TypeHarness` is sent, and Tab is the harness once answered.
  - `TestLateAnswerDoesntMoveTheWindow`: ask for the forum, go to session 2, answer comes: still on session 2.
  - `TestFixedTabsDontClose`: prefix x, r and m on the forum only give the notice "The forum is always there".
- [ ] **Step 2: Run** `go test ./internal/app/ -run 'Fixed|Harness|Back|TopLevel|Late'`. FAIL.
- [ ] **Step 3: Implement `places.go`.** The way back is `m.shell.places []place`. `fixedKey`: if the open tab is that row, pop (skipping places whose tab has gone; with none left go to the project's last session that isn't a fixed row, else `barorder.Rows`'s first, else stay). If that row is already in the list, cut the list to it and go there. Otherwise push where A is. The list is emptied in `selectionMoved` when the new selection isn't one this file asked for.
- [ ] **Step 4: Point the callers at it** (the spec's table). `goToWaiting` uses it for both kinds of harness. Until 4Q's `Stay` exists, forum and board go through `askTab`; write that choice in one function, `askFixed`.
- [ ] **Step 5: Run** the whole package, updating only the tests that assert a project's harness is a float. PASS.
- [ ] **Step 6: Commit** `feat(app): a project's harness, forum and board open in the main area, and the same key goes back`.
- [ ] **Step 7 [4Q]:** `askFixed` sends `Stay`; add notes (`Kind: "notes"`, `TypeNotes`) to `fixedTab`, `keys.Notes` to `fixedKey`, and the Notes row to column 2 under Board and at the top of Top level. Tests: `TestNotesKeyGoesToTheMainArea`, `TestTopLevelNotes`, `TestDraftSurvivesMovingBetweenFloatAndMainArea`.

### Task 3: Stepping

**Files:**
- Create: `internal/app/walk.go` (move `walk` here)
- Modify: `keys.go` (`NextPlace`, `PrevPlace`, `J K`, `super+k` is already in), `keypress.go`
- Test: `internal/app/walk_test.go`

**Interfaces:**
- Consumes: `fixedComing`, `GoToFixed`.
- Produces: `func (b *listBlock) stops(m *Model) []listRow`, `func (m *Model) walk(delta int) tea.Cmd`, `func (m *Model) walkPlaces(delta int) tea.Cmd`, actions `NextPlace` "next-place" and `PrevPlace` "prev-place".

- [ ] **Step 1: Tests**
  - `TestNextStepsThroughTheWholeProject`: harness, forum, board, sessions 1..n in drawn order, then the harness; previous is the reverse.
  - `TestNextTwiceWhileTheForumOpens`: from the harness with no forum or board tab, n n ends on the board, and the forum's answer changes nothing.
  - `TestNextSkipsFoldedSessions`, `TestNextSkipsAHarnessWithNoTab`.
  - `TestNextAtTopLevel`: every loose tab, not the floating space's row.
  - `TestNextInEverything`: the rows drawn, scope stays Everything.
  - `TestNumbersStillMeanSessions`: `ctrl+b 1` is the first session, not the harness.
  - `TestPlacesStepThroughColumnOne`: `ctrl+shift+super+n` goes Everything, main harness, Top level, project 1, 2, and wraps; a folded repo's projects and Archived are skipped; focus stays where it was.
  - `TestPlacesFromAProjectInAFoldedRepo`: next is the first project after that heading.
  - `TestPrefixJKStepPlaces`, and with a float open it closes.
- [ ] **Step 2: Run, FAIL. Step 3: Implement. Step 4: Run, PASS.** `stops` is `foldRows(rowsAt(...))` less headings, unselectable rows, `lrText` and harness rows with no tab.
- [ ] **Step 5: Commit** `feat(app): next and previous go through every row, and cmd with them through column 1`.

### Task 4: cmd+k, help and the README

**Files:** `help.go`, `help_test.go`, `palette.go`, `README.md` (Keys, Moving around)

- [ ] **Step 1: Tests.** `TestCmdKOpensThePalette` (the key `super+k` opens it, again closes it). `TestHelpListsEveryMenuKey` (every `Menu()` item and every direct key is in help). Help and the palette show `ctrl+alt+p` first.
- [ ] **Step 2: Implement.** Help's prefix section is drawn from `Menu()`.
- [ ] **Step 3: README.** The prefix table in the menu's groups. A "cmd keys" section: what iTerm2 and Warp do with `cmd+k` and how to let it through, checked against each terminal's own documentation by a web-fetch subagent, with the prefix keys as the way that always works.
- [ ] **Step 4: Run, PASS. Commit** `docs: keys by level, and letting cmd+k through`.

### Task 5: The global float's row and labels

**Files:** `listrows.go`, `projects.go`, `listrows_test.go`

- [ ] **Step 1: Tests.** Column 1's row reads "Main harness", column 2's "Project harness" where both can show (guideline 19) and fits 24 columns. Forum, Board and Notes rows show their keys at the right when there's no count. `^t new` follows a remapped `new-tab`.
- [ ] **Step 2: The older build mark** (main, p347). A muted `↻` before the name on session, harness, forum, board and notes rows when `TabInfo.Stale`. In a narrow row it goes after the state and before the context figure. The palette's "Reload all tabs" says how many are on an older build. Tests: `TestStaleTabsAreMarked`, `TestStaleMarkGivesWayBeforeContext`, `TestReloadAllSaysHowManyAreOlder`.
- [ ] **Step 3: Implement, run, commit** `feat(app): harness rows say which they are, and fixed rows show their keys`.

### Task 6: The bottom bar covers every state

**Files:** `hints.go`, `strip.go`, `mouse.go`, `block.go` (`Hint`), `listblock.go`, `projects.go`, and `hints()` beside each of `pins.go`, `tabhistory.go`, `projectpicker.go`, `pluginlist.go`, `plugininput.go`, `settingspage.go`, `pluginpopup.go`, `offer.go`. Test: `hints_test.go`

**Interfaces, produced:** `Hint.Press string`; `func (m *Model) modeHints() ([]Hint, bool)`; `func fitHints(hs []Hint, room int) []Hint`.

- [ ] **Step 1: Tests.** `TestEveryModeHasItsOwnHints` (a table of mode, the labels expected, in order; each ends in esc). `TestHintsDropFromTheRightButKeepEsc` (`fitHints` with five hints at falling widths). `TestHintClickPressesItsKey` (a click on `d delete` in pins deletes; on `⏎ go` in the palette goes). `TestProjectsHintsHaveNew`, `TestSessionHintsHaveClose`.
- [ ] **Step 2: Implement.** `barHints` asks `modeHints` first. `hintsText` and `hintAt` both use `fitHints`. `mouse()` lets a press on the bar through in the pop-up modes. A `Press` hint goes through `m.key` with that key. The bar's room is its width less the notice and, with the columns hidden, the waiting counts.
- [ ] **Step 3: Run, PASS. Commit** `feat(app): the bottom bar has the right hints in every pop-up, and each can be clicked`.

### Task 7: Hints come out of the blocks

**Files:** the "remove" rows of the research table that are in 4R's files: `projects.go:38`, `col1rows.go:172`, `col1edit.go:249`, `listblock.go:52-56`, `movepicker.go`, `pins.go`, `tabhistory.go`, `projectpicker.go`, `pluginlist.go`, `settingspage.go`, `plugininput.go`, `palette.go:812`, `help.go:662`, `plugins/tally/peek.go:41`. Test: `nohints_test.go` (new)

- [ ] **Step 1: The test.**

```go
// For each state in a table (every block focused, every pop-up mode, the
// palette, help and the move picker), no hint the bar shows appears in the
// window above it as "<key> <label>", nor "<label>" after its key on a border.
func TestNoHintIsDrawnOutsideTheBar(t *testing.T)
```

States owned by 4Q, 4S and 5U are listed in the table with a skip naming the owner, and the skips are in the last status.

- [ ] **Step 2: Run, FAIL for each. Step 3: Remove them**, giving the freed footer row back to the list. **Step 4: PASS**, goldens read and updated. **Step 5: Commit** `feat(app): hints for what's selected are only in the bottom bar`.

### Task 8: The forum's and board's hints (needs main's yes for the server call)

**Files:** `internal/protocol/protocol.go` (`TabHint`, `TabInfo.Hints`), `internal/server/calls.go` (`tab-hints`), `internal/boardview/{view,run}.go`, `internal/forumview/{forumview,run}.go`, `hints.go`

- [ ] **Step 1: Tests.** Server: `tab-hints` sets the calling tab's hints, at most 8, key and label one line of at most 20 characters each, cleared when the program ends. Board: hints for the list, a text box, the delete question and a filter. Forum: list and composer. Window: with the board's tab open and the terminal focused, the bar shows its hints before the terminal's, and a click on `a add` sends `a` to it.
- [ ] **Step 2: Implement** (each view calls only when its hints change), take the hint line out of both views, run, commit `feat: the forum and board show their keys in the bottom bar`.
- [ ] **Step 3 [4Q]:** both views call `esc-unused` where esc does nothing.

### Task 9: The real run and the finish

- [ ] Captures in `evidence/4R/` with a README: `menu-200x50`, `menu-100x30`, `menu-before` (main at 97fe609), `step-project-1..n`, `step-column1-1..n`. Send the cmd keys as `ESC [ 110 ; 14 u`, `ESC [ 112 ; 14 u` and `ESC [ 107 ; 9 u`.
- [ ] Time an unopened forum, board and notes from key to drawn. Over 150 ms: ask for them with `Stay` once A has been in a project for a second, with a test.
- [ ] Ten minutes with the keyboard only, then the mouse only, against A's words.
- [ ] `env -u INOUT_TAB_ID -u INOUT_SOCKET make test`, `make lint`.
- [ ] A fresh reviewer reads the diff against this plan and the guidelines' checklist. Fix what it finds.
- [ ] Last `status` to main.
