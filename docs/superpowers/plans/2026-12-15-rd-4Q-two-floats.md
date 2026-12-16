# 4Q Two Floats Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One float for the project A is in and one for everything global, each with its tabs down the left, replacing the harness float, the floating space and the notes float.

**Architecture:** The server stops tying shells and notes to another tab: a shell has `FloatShell` and a project, and notes are a tab of kind `notes`. In the window one `scopeFloat` implements `TabFloat` and shows one of a list of tabs, each a server tab or a `FloatPage`. The slot in `floatslot.go` (one float at a time, stack, focus going back) stays.

**Tech Stack:** Go, Bubble Tea v2, lipgloss; tests in `internal/app` with the fake server (`start`, `press`, `server`, `golden`), `internal/server` with its own helpers.

**Spec:** `docs/superpowers/specs/2026-12-15-rd-4Q-two-floats-design.md`

## Global Constraints

- **Nothing is built until** `git -C /Users/aaronmachin/inout-redesign merge-base --is-ancestor rd-integration redesign` succeeds. 4R's key-tables commit has to be in `redesign` too before Task 4, as `Board` and the swap of prefix `space` and `S` come with it. Then `git merge redesign` here, and `make test` before the first task.
- **A task that deletes something moves its callers in the same commit**, so every commit builds and passes. Task 10 is only what's left.
- The floats' key hints come out of the drawing and stay in `Hints()` (p325).
- Margin 8% of the window each side; 200x50 gives 168x42. Side margin shrinks evenly from 120 columns to 2 at 80. Top and bottom never under 1.
- Tab column 28 wide; 5 wide when the tab would get under 70 columns.
- Permanent names: `harness`, `notes`, `forum`, `board` (project), `harness` (global).
- A project's harness never shows in the global float, nor the main one in a project's.
- Only each permanent tab's own key is drawn in the float. Every other hint is in the bottom bar.
- Typing never goes to a program A didn't mean, keys go back where they were on closing, nothing typed in notes is lost (`evidence/1F/rulings.md`).
- Files outside 4Q's change only in the lines a task names, agreed in the forum first (Task 0).
- `env -u INOUT_TAB_ID -u INOUT_SOCKET` before every `go test`. Never A's InOut, never a real Claude.
- UK English, no em-dashes. Commits end with the Co-Authored-By line.

## Review Focus

1. An InOut upgraded with scratch shells and a notes editor running: shells keep running and become global, half-typed notes stay (Tasks 1, 2: `TestOldShellsBecomeFloatShells`, `TestOldNotesSpaceBecomesTheTab`).
2. Typing at once after swapping to a tab that isn't there yet: it reaches that tab, or is dropped, and never the session under it (Tasks 6, 8: `TestKeysWaitForTheTab`, `TestSwapDropsHeldKeys`).
3. An agent's goto while A types in the project float: the float stays, and the server isn't pulled back to the old project (Tasks 3, 6: `TestFloatTabDoesNotMoveTheWindow`).
4. The same tab in the float and behind it: one size, no resize loop, and the main area gets its size back on closing (Task 6: `TestSameTabBehindTheFloat`).
5. A restart part-way through converting, and going back to the older build (main, p322): `TestConvertingTwiceIsTheSame`, `TestRestartPartWayThroughConverting`, `TestOlderBuildReadsTheRecords`, and the hand run in Task 12.
6. An agent's goto to a shell in another project while A types: nothing opens until A stops, and the window ends up in the shell's project (Task 7: `TestGoToAShellInAnotherProject`, `TestShellMessageWaitsForTyping`).
7. Two windows on one project, both opening Notes at once: one editor (Task 2: `TestTwoAsksOneNotesTab`).

## Order and parallel groups

- Task 0 now.
- Tasks 1, 2, 3 in order (they share `internal/server/tabs.go` and `client.go`). Tasks 4 and 5 can run beside them.
- Tasks 6 to 10 in order, after 1 to 5.
- Tasks 11 and 12 last.
- **[4R]** Task 10 uses `GoToFixed`, `fixedCame` and `fixedRefused`. If they aren't in `redesign`, it uses the stand-ins it names.

---

### Task 0: Ask for the shared lines

- [ ] Forum `question` to 4R, 4S and main listing the lines Tasks 2, 4 and 10 change in files they own. Note the answers here.

### Task 1: Shells that belong to a float

**Files:** `internal/store/store.go`, `internal/protocol/protocol.go`, `internal/server/{tabs,restore,claude,server,client,harnesscalls,calls,plugins,deliver,watch,notify}.go`, `internal/app/server.go` and `floatspace.go` (the two filters), `internal/app/col1edit.go` (the archive question); test `internal/server/floatshell_test.go`

**Interfaces, produces:**
```go
// store.TabRecord
FloatShell bool `json:"floatShell,omitempty"` // a shell in a float: ProjectID's, "" the global one
func (r TabRecord) InBar() bool { return r.FloatOf == "" && r.PanelOf == "" && !r.FloatShell }
// protocol.TabInfo and protocol.Message: FloatShell bool `json:"floatShell,omitempty"`
// Asking for one: {Type: new, ID, Kind: "shell", FloatShell: true, Project, Tab} -> {Type: new, ID, Tab}
const TypeShell = "shell" // server to window: show shell Tab of Project in its float
func (r TabRecord) InFloat() bool { return r.FloatOf != "" || r.FloatShell }
func (s *Server) standIn(r store.TabRecord) string // FloatOf; a shell's main agent or the main harness; else ""
func (ts *Tabs) NewFloatShell(project, cwd string) (*Tab, error)
func asFloatShells(records []store.TabRecord) []store.TabRecord
```
`asFloatShells` runs on the records before `prepareStart`: `FloatOf != "" && Space == "" && Pin == ""` becomes `FloatShell`, with its owner's `ProjectID` ("" for the harness or an owner that's gone) and an empty `FloatOf`.

- [ ] Failing tests: `TestFloatShellIsNotInTheBar`; `TestFloatShellStartsInTheProjectFolder`; `TestGlobalShellStartsInTheOpenTabsFolder`; `TestFloatShellOutlivesTheMainAgent`, `TestGlobalShellOutlivesTheHarness` (close the owner that was, shell still listed); `TestArchivingClosesItsShells` (and leaves another project's and the global ones); `TestRestartKeepsFloatShells` (detach, start again, same ids and flag); `TestOldShellsBecomeFloatShells` (harness-owned, session-owned, owner gone; a pin and a plugin space unchanged); `TestNewShellRefusedForAnArchivedProject`; `TestGotoAShellSendsItsFloat` (the window gets its project's list, then `TypeShell`); `TestFloatShellNewsIsItsOwn`; `TestConvertingTwiceIsTheSame`; `TestRestartPartWayThroughConverting` (stop after some records are back, start from what's saved: every shell once, all running); `TestOlderBuildReadsTheRecords` (decoded with the old struct, a shell is `InBar` and no orphan); `TestWhoamiInAFloatShell`; `TestForumPostsNotGivenToAFloatShell`; `TestPluginsToldTheStandIn`, and nothing with no main agent; `TestWaitingShellIsNamedToANewWindow`; in `internal/app`, `TestFloatShellIsNotASession` and `TestArchiveNamesRunningShells`.
- [ ] Run them: they fail. Implement. `isShell` is `FloatShell || FloatOf != "" && Space == ""` (pins). `archiveProject` closes `r.InBar() || r.FloatShell`. `goTo` on a `FloatShell` sends the tabs and then `TypeShell`, and never moves the window itself: the window does that (Task 7), as it must send no show until its new screen comes (`floatmove.go`). Go through every reader of `FloatOf`: `whoami` answers a shell with its own record and no number; `forum-pending` and `forum-delivered` use `InFloat()`; `plugins.go` 217 and 354, `deliver.go` 188 and 242 and `watch.go` 97 and 252 use `standIn`, and tell nothing when it's ""; `floatClaude` stays about `FloatOf`. In the window, `applyTabs` puts a `FloatShell` in `m.floats`, and `spaceTabsIn` takes it. `startArchive` names every `FloatShell` of the project that's `Running`. Remove the plain-shell use of `NewFloat`, and `Another`, once nothing calls them.
- [ ] `go test -race ./internal/server ./internal/store ./internal/protocol -run 'Float|Shell|Archiv|Restore|Pin|Goto'`, then commit `feat(server): a shell in a float belongs to the project or to no one`.

### Task 2: Notes as a tab

**Files:** rewrite `internal/server/notestab.go`; modify `internal/notesview/notesview.go` (the footer loses its keys), `internal/app/frame.go` and `movepicker.go` (the kind), `internal/app/listrows.go` (the kind at 175, 308 and 523 of rd-integration, so it isn't drawn as a session until 4R's Notes row), `internal/store/store.go`, `tabs.go`, `restore.go`, `reload.go`, `closed.go`, `harnesscalls.go`, `forum.go`, `calls.go`, `board.go`, `spaces.go`, `internal/barorder/barorder.go`, `internal/builtin/notes/inout-plugin.toml`; tests `internal/server/notestab_test.go`, `internal/barorder/barorder_test.go`

**Interfaces, produces:**
```go
func asNotes(rec store.TabRecord) store.TabRecord         // Kind "notes", Space projectNotesSpace (for an older build), Name "Notes", argv inoutBin() builtin notes notebook
func (ts *Tabs) OpenNotes(project string) (*Tab, error)
func (s *Server) ensureNotesTab(project string) (string, error) // "" is the top level; waits for one that's closing
func oldNotes(records []store.TabRecord) (all []store.TabRecord, extra []string) // extra: second editors, left as they were, to end once attached
```

- [ ] Every place that names kinds `forum` and `board` gets `notes`: `tabs.go` 258, 870, 918; `restore.go` 125, 443; `reload.go` 317; `closed.go` 47; `harnesscalls.go` 576; `forum.go` 361; `calls.go` 468; `board.go` 122; `barorder.go` 49, 102 (lines at ad572de). Order: forum, board, notes. At the top level notes come after the harness. A notes tab can't post to the forum or board.
- [ ] Failing tests: `TestNotesTabPerProject`; `TestTopLevelHasNotes`; `TestTwoAsksOneNotesTab`; `TestNotesWaitForAClosingEditor` (close, then ask at once: the second starts after the first has exited, and reads what it saved); `TestMovingASessionLeavesTheNotes`; `TestArchivingSavesTheNotes` (half-typed line is in the file); `TestRestartKeepsHalfTypedNotes`; `TestOldNotesSpaceBecomesTheTab` (same id, holder still attached, project from its owner; of two, one is closed); `TestNotesComeBackWithReopenOff`; `TestNotesCannotMove`; `TestSpaceOpenForNotesOpensTheTab`; barorder: notes have no number and are in next and previous.
- [ ] Implement. Keep `leaveLocked`, `forWindows` and the 5 second wait, keyed on `Kind == "notes"`. `moveWithNotes` goes; its callers use `MoveToProject`. The order `afterMoves` gives stays. The `notes.project` space leaves the manifest. A record of kind `notes` is skipped by `closeStraySpaces` and by every other reader of `Space` (`restore.go` 379 comes after the kind is checked). The ids in `extra` stay in the records, so `prepareStart` keeps their files; once attached they're ended with `endNotes`, under `notesMu`, before `ensureNotesTab` can open or hand out a tab for that project. Tests: `TestSecondEditorSavesBeforeItEnds`, `TestNotesTabIsNotAStraySpace`, `TestOlderBuildFindsTheNotesOpen` (the record keeps its `Space`).
- [ ] `go test -race ./internal/server ./internal/barorder ./internal/notesview ./internal/builtin/...`; commit `feat(server): notes are a tab of the project's`.

### Task 3: Opening a tab without moving, and esc-unused

**Files:** `internal/protocol/protocol.go`, `internal/server/{client,calls,forumtab,boardtab}.go`; test `internal/server/floattab_test.go`

**Interfaces, produces:**
```go
const TypeNotes = "notes"
// Message: Stay bool `json:"stay,omitempty"`. Answer: same Type and ID, Project, Tab.
// call op "esc-unused" (no arguments, the caller's tab) -> {Type: TypeEscUnused, Tab} to windows showing it
const TypeEscUnused = "esc-unused"
```

- [ ] Failing tests: `TestStayOpensTheTabAndLeavesTheWindow` for forum, board and notes; `TestStayFailsForAnArchivedProject`; `TestNotesWithoutStayGoesThere`; `TestFloatTabDoesNotMoveTheWindow` (a show with another project's tab over the base leaves the window's project); `TestFloatTabIsNotTheLastTab` (`remember` isn't called for it); `TestEscUnusedReachesOnlyWindowsShowingIt`.
- [ ] Implement. In `follow`, `if over { return }`. `first && focused != base` is unchanged.
- [ ] Run, commit `feat(server): a project's tabs open in a float without moving the window`. Post to 4R that `esc-unused` is there.

### Task 4: Keys

**Files:** `internal/keys/keys.go`, `internal/keys/keys_test.go`

- [ ] Failing tests: `ctrl+\` is `Float`; `ctrl+shift+\`, `ctrl+|` and `ctrl+shift+|` are `GlobalFloat`; `NextTab` is only `ctrl+shift+n`; prefix `\` and `|`; no key is bound twice; labels "Project float" and "Global float".
- [ ] Implement on 4R's tables if they're merged (one line each), else on today's. Config names `float` and `global-float`. Commit `feat(keys): a key for each float`.

### Task 5: The frame and the tab column

**Files:** `internal/app/floatslot.go`; create `internal/app/floattabs.go`, `floattabs_test.go`

**Interfaces, produces:**
```go
func FloatFrame(window Rect) Rect
type floatRow struct {
	Key   string // a permanent tab's name or a server tab's id; "" for a heading or + New shell
	N     int    // its number, 0 for none
	Mark, Title, Hint string
	Waiting, New bool
}
const floatColW, floatColNarrow, floatTabMin = 28, 5, 70
func floatColumn(inner int) int // the column's width for a frame inner cells wide
func (m *Model) drawFloatRows(rows []floatRow, on string, top, w, h int) []string
func floatRowAt(rows []floatRow, top, y, h int) (floatRow, bool)
```

- [ ] Failing tests: `FloatFrame` at 200x50 is `{16,4,168,42}`, at 130x40 `{10,3,110,34}`, at 80x24 side margin 2 and top 1, never negative, and the margin never grows as the window narrows from 120 to 80; `floatColumn` either side of the 70 limit; rows cut to width with wide characters in a name; the showing row is in view in a long list; `+ New shell` on the last row; a click maps to the row drawn there.
- [ ] Implement, with margin `x = w*8/100` (from 120), `2 + (w-80)*7/40` (80 to 119), 2 below, and `y = max(h*8/100, 1)`. Commit `feat(app): the floats' one frame and their tab column`.

### Task 6: scopeFloat, with the harnesses

**Files:** create `internal/app/floatscope.go`, `floatscope_test.go`; delete `harnessfloat.go`; modify `harness.go`, `float.go`, `floatslot.go`, `floatmove.go`, `keypress.go` (`do`), `model.go`, `server.go`, `typing.go`, `noteread.go`; move what still applies from `harnessfloat_test.go`

**Interfaces, produces:** the contract in p314 (`FloatScope`, `OpenScope`, `ToggleScope`, `ScopeOpen`, `FloatTab`, `FloatPage`), and
```go
type scopeFloat struct {
	scope   FloatScope
	project string // "" for the global one
	on      string // the tab showing: a permanent name or a shell's id
	ask     string // message id the showing tab waits on, "" for none
	asks    []scopeAsk
	top     int
}
func (m *Model) openScope() *scopeFloat   // the open float, nil for another kind
func (f *scopeFloat) page() FloatPage      // nil for a server tab
func (f *scopeFloat) does(m *Model, a keys.Action) bool
```
`openTabFloat()` gives nil when `page()` isn't nil, so paste, wheel, copy mode and `shown()` treat a page as a float with no tab. `Model.lastFloatTab map[string]string` is keyed by project, with `"|"` for the global one.

- [ ] Failing tests: `TestFloatKeysSwap` (open, swap, close, last tab each time); `TestTopLevelProjectKeyOpensGlobal`; `TestPrefixSpaceChangesTab`; `TestProjectHarnessNeverInGlobal`, `TestMainHarnessNeverInProject` (a project with no main agent shows the line, and keys go nowhere); `TestKeysWaitForTheTab`; `TestSwapDropsHeldKeys`; `TestEscEscGoesToClaude`; `TestSameTabBehindTheFloat`; `TestFloatStaysWhileTyping`, `TestFloatClosesWhenTheWindowMoves`; `TestMainAgentEndingLeavesTheFloat`; `TestArchivedProjectHasNoFloat`; `TestTooSmallSaysSo`; `TestFocusLeftClosesAndGoesToColumn2`; `TestNextPreviousAndNumbers`; `TestReconnectWithAFloatOpen`.
- [ ] Implement. Opening the main harness always asks the server, as it may start it fresh, and `Tab()` is "" until it answers. Other tabs use `Find` first. `showMoves` and `floatHere` follow Task 3: no float moves the window.
- [ ] `go test -race ./internal/app`; commit `feat(app): the project float and the global float`.

### Task 7: Shells and pins in the floats

**Files:** create `internal/app/floatshells.go`; delete `floatspace.go`; modify `pins.go`, `tabcoming.go`, `server.go`; tests move from `floatspace_test.go`

**Interfaces:** `shellTabs(m *Model, scope FloatScope, project string) []protocol.TabInfo` (shells by `Order`, then pins of tabs in that project); `goToShell(id string)`; `FloatingSpaceTabs()` stays, as every shell and pin.

- [ ] Failing tests: `TestNewShellGoesToTheOpenFloat` (project and global messages); `TestShellsOfAnotherProjectDontShow`; `TestKeysHeldForANewShell`; `TestNewShellRefusedGoesBack`; `TestCloseShellAsksWhenRunning`; `TestClosingAPermanentTabClosesTheFloat`; `TestShellEndingShowsTheNext` (then the harness when it was the last shell); `TestPinOpensInItsProjectsFloat`; `TestGoToAShellInAnotherProject` (project first, float once its list comes); `TestShellMessageOpensItsFloat`; `TestShellMessageWaitsForTyping` (in a session, in a float, in the palette); `TestGoToAShellInAnEmptyProject`; `TestGoToAShellThatEnds` (gone before the window arrives: nothing opens); `TestStartOnAWaitingShell` (global, and a project's: its project, then its float).
- [ ] Implement, without the wait for the main harness. Going to a shell elsewhere is `askProject(project)` and `Model.shellAfter{id, project, at}`, opened after an update once `m.project == project` and neither `awaiting` nor `onTheWay()`, and dropped after `awaitFor` or when A goes elsewhere. `TypeShell` goes through `pluginFloatWaits` and `floatWaits` before any of that, so the window doesn't move mid-sentence either. `openOn` in `start.go` takes a shell's id as well as a tab's, and `waitingIn` only maps pins. Commit `feat(app): shells and pins in the two floats`.

### Task 8: Notes, forum and board in the project float

**Files:** rewrite `notesfloat.go` as `internal/app/floatfixed.go`; modify `spacefloat.go` (the notes kind goes), `openspace.go`, `floatwait.go`, `typing.go`, `forumseen.go` (one call); tests

- [ ] Failing tests: `TestFixedTabsAskWithStay`; `TestTypedNotesAreKeptWhenClosedEarly` (also when swapped away); `TestNotesEscCloses`; `TestEscUnusedClosesOnlyTheFloat` (nothing in the main area, nothing when another tab shows); `TestTypingAfterEscKeepsTheFloat` (the last key typed in the float has to be that esc); `TestForumInTheFloatCountsAsSeen`; `TestNotesEditorEndingIsAskedForOnce`; `TestProjectKeysChangeTab` (and leave the keys to 4R with the global float or none); `TestNotesCountAsTyping`.
- [ ] In `internal/server` (joined tests, `cmd` or `internal/joined` as 1F's): `TestForumDraftSurvivesTheFloat` and `TestHalfTypedCardSurvivesTheFloat`: type, float to main area and back, the text is still there.
- [ ] Implement, commit `feat(app): notes, forum and board in the project float`.

### Task 9: Pages and plugin windows

**Files:** `floatscope.go`, `spacefloat.go`, `panelfloat.go`, `floatslot.go`; tests

- [ ] Failing tests with a test-only page added to the global float: it gets keys, mouse from its own top left, wheel and hints; esc it doesn't take closes the float; paste goes nowhere; `Shown` is called as A comes to it; switching to it stops the tab before it being shown to the server. `TestPanelAndPlainSpaceUseTheFrame`, `TestPopoverKeepsItsSize`.
- [ ] From 3J, by main (p345): a file opened from a harness's links takes the float's place, and closing it has to go back to the float on the same tab, not to the session under it. `listTab` (`pluginlist.go`) asks the open scope float for its tab, and the space its list opens goes over the float (`OpenFloatOver`), also when the plugin opens it itself (`spaceFromServer`). Failing test first: `TestFileFromAHarnessesLinksGoesBackToIt`, for the main harness and a project's, with the plugin opening it and the window doing so.
- [ ] Implement; `FloatLarge`, `FloatHarness` and `largePanels` go (`popoverFloatRect` caps to `inset(term)`), and so does the key on a space's border. Draw `◫` on a harness tab when 4T's `sideViewHidden` says so, and let prefix `v` through to the window, if 4T is merged. Commit `feat(app): pages the window draws, and one frame for plugins`.

### Task 10: Everything that opened the old floats

**Files:** `harness.go`, `toast.go`, `everything.go`, `start.go`, `listblock.go`, `projects.go`, `siderail.go`, `palette.go`, `col1edit.go`, `col1rows.go`, `plugins.go`: only the calls below

| Was | Becomes |
|---|---|
| `OpenHarness("")`, `ToggleHarness("")` | `OpenScope(GlobalFloat, "harness")`, `ToggleScope(...)` |
| `OpenHarness(project)` | `GoToFixed(project, "harness")`; stand-in `goToTab(mainAgentOf(project))` |
| `toggleNotes`, `openNotes` from the main area | `GoToFixed(project, "notes")`; stand-in `askTab(TypeNotes, project)` |
| Column 2's Floating space row | `OpenScope(GlobalFloat, "")` |
| `openFloatSpace`, `openHarnessFloat`, `mainHarnessUp` tests | `ScopeOpen()` |

- [ ] Failing tests: a waiting project harness goes to the project from the toast, the list, Everything and the palette; a waiting shell opens its own float; start-up with nothing waiting opens the global float on Main harness; `harnessArrived` and `harnessRefused` call `fixedCame` and `fixedRefused` first.
- [ ] Implement. `grep -rn 'OpenHarness\|floatSpace\b\|harnessFloat\|spaceNotes' internal/app` finds nothing left over. `go vet ./...`. Commit `feat(app): every way in goes to the right float`.

### Task 11: Goldens and docs

- [ ] Goldens at 200x50, 130x40 and 90x30: each float on each tab, with shells, with a waiting shell, a project with no harness, the same tab behind. Read each one.
- [ ] README, help text and `docs/plugins.md`: the two floats, their keys, where shells live, notes as a tab, panels' size. Key sections in README are 4R's: send the lines or add them, as agreed.
- [ ] `env -u INOUT_TAB_ID -u INOUT_SOCKET make test`, `make lint`. Commit.

### Task 12: Real run and review

- [ ] `wt-run.sh 4Q <worktree> start 200 50` (then 130 40, 90 30). Captures of every state in the spec in `evidence/4Q/`, each listed in its README with the feedback number it answers.
- [ ] By hand: swap; type at once after each swap; restart with a half-typed note and a shell running; end a project's main agent; archive; upgrade from a state folder seeded by a build of `d34b7bc` with two scratch shells and notes open, half a line typed; stop that start part-way and start again; then go back to the `d34b7bc` build on the same folder and check every shell is there and the notes are whole. Write down what A would see in each.
- [ ] Ten minutes as A, keyboard only then mouse only.
- [ ] A fresh reviewer reads the diff against this plan and the checklist in `docs/design-guidelines.md`. Fix what it finds.
- [ ] Final `status` to main.
