# Next/previous through every tab and project Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** ctrl+shift+n/p walk every tab in every project with project rows and Back as stops, in and out of the tab bar; project rows numbered at the top level; one numbering for screen, keys and tools; clicks on project/Back rows and on Home go there; a visible selected row.

**Architecture:** A new package `internal/barorder` owns the bar's order and numbers, used by the window and the server. The window works out the walk and numbers itself (it already has every tab and project) and moves by going to a tab (`focusAsInput`, the server follows it into the tab's project) or by `TypeProject` (empty project, or out to the top level). The server's own next/previous/go-to-number stay for older windows but the new window stops sending them.

**Tech Stack:** Go, Bubble Tea v2, lipgloss.

**Spec:** docs/superpowers/specs/2026-12-11-tab-walk-everything-design.md

## Global Constraints

- Tests set INOUT_CONFIG_DIR and INOUT_STATE_DIR to temp folders and blank INOUT_SOCKET and INOUT_TAB_ID (the existing harnesses do). Never run an installed inout, `make install` or `inout restart`.
- `make build test lint` passes at every commit (TestInfoIsQuick and TestReplayOnConnect are known flaky: rerun alone).
- Commits end with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Selected background `#363a52`; marker `▶` (white) before the number on the selected row.
- Archived projects get no row, no number and no stop.

## Review Focus

- The window's project changes asynchronously (server Tabs message): a Back stop or project stop must still be right after the server's reply lands (Home still open on the project; bar highlight on the project row). Tests in Tasks 3 and 4 deliver the server's reply and assert after it.
- A server focus change while Home is open (landing on the harness after Back) must not close Home. Task 3 test.
- Harness dropped down, or the floating space showing, when ctrl+shift+n is pressed: harness goes first, float keeps its own switching. Task 3 test for the harness.
- Folded tabs in the bar still count in numbers and the walk (as today). Task 1 test.
- A project with no tabs, and a top level with no projects (plain bar): walk and numbers behave as today. Task 1 and 3 tests.

---

### Task 1: `internal/barorder` - order, numbers and the walk

**Files:**
- Create: `internal/barorder/barorder.go`, `internal/barorder/barorder_test.go`
- Modify: `internal/app/bartree.go` (`barTabsOwn` and `sectionTabs` move out; `barTabsOwn` becomes a call to `barorder.Tabs`)

**Interfaces:**
- Produces:
  - `func Section(tabs []protocol.TabInfo) (out []protocol.TabInfo, own int)` - today's `sectionTabs`, unchanged behaviour.
  - `func Tabs(all []protocol.TabInfo, project string) ([]protocol.TabInfo, int)` - today's `barTabsOwn`.
  - `type Row struct { Tab string; Project string }` - a numbered row: a tab (Tab set) or, at the top level, a project (Project set).
  - `func Rows(all []protocol.TabInfo, projects []protocol.ProjectInfo, project string) []Row` - the list's rows in order, numbered from 1 by place. Top level: tabs in order, with every non-archived project's row inserted before the first depth-0 tab that isn't the harness (`Role == "harness"`), or at the end if there's none (the same placement `barEntries` uses today). Inside a project: `Tabs(all, project)`. Folded tabs count.
  - `func Number(all []protocol.TabInfo, projects []protocol.ProjectInfo, tab string) int` - the tab's number in its own project's Rows, 0 if not there.
  - `type Stop struct { Tab string; Project string; Back bool }` - Tab only: a tab. Project set, Back false: a project row (Tab is the tab it lands on, the first of `Tabs(all, project)`, "" for an empty project). Back true: leaving Project.
  - `func Walk(all []protocol.TabInfo, projects []protocol.ProjectInfo) []Stop` - the loop: top-level Rows in order; a tab row is a tab stop; a project row is a project stop, then that project's tabs after its first, then a Back stop.

- [ ] **Step 1: Write failing tests** in `barorder_test.go`, with the spec's worked example as a fixture (harness `h`; InOut `in` with forum `inf` (Kind "forum"), main `inm` (Key "main"), `1a1` (Parent inm, Depth 1); SD-616 `sd` with forum `sdf`, main `sdm`; loose `scratch`, `notes`; all in tree order as the server sends them):
  - `TestRowsTopLevel`: `Rows(all, projects, "")` is `h, in, sd, scratch, notes` (Number of `scratch` is 4).
  - `TestRowsInProject`: `Rows(all, projects, "in")` is `inf, inm, 1a1`; `Number(all, projects, "1a1") == 3`.
  - `TestRowsSkipArchived`: SD-616 archived: top-level Rows `h, in, scratch, notes`.
  - `TestRowsHarnessChildrenBeforeProjects`: a tab under the harness (Depth 1) comes before `in`.
  - `TestRowsNoProjects`: no projects: Rows is just the tabs.
  - `TestWalkWorkedExample`: `Walk` is exactly `{Tab:h} {Project:in,Tab:inf} {Tab:inm} {Tab:1a1} {Project:in,Back:true} {Project:sd,Tab:sdf} {Tab:sdm} {Project:sd,Back:true} {Tab:scratch} {Tab:notes}`.
  - `TestWalkEmptyProject`: a project with no tabs gives `{Project:p}` then `{Project:p,Back:true}`.
  - Move today's `sectionTabs` tests from `internal/app` (if any) here as `Section` tests.

- [ ] **Step 2: Run** `go test ./internal/barorder/` - FAIL (package missing).
- [ ] **Step 3: Implement** the functions; move `sectionTabs`; `barTabsOwn` in app calls `barorder.Tabs`.
- [ ] **Step 4: Run** `go test ./internal/barorder/ ./internal/app/` - PASS.
- [ ] **Step 5: Commit** `feat(barorder): one place for the bar's order, numbers and the walk`.

### Task 2: One numbering everywhere

**Files:**
- Modify: `internal/app/tabbar.go` (numbers on tab rows and project rows), `internal/app/bartree.go` (`barEntries` built from `barorder.Rows`, keeping only shown tabs), `internal/app/keypress.go` (`do` for `TabNumber`, `tabBarKey` digits), `internal/server/calls.go` (`listed`, `numberOf`)
- Test: `internal/app/tabbar_test.go`, `internal/server/server_test.go` (or the calls test file next to `listed`'s tests)

**Interfaces:**
- Consumes: `barorder.Rows`, `barorder.Number`.
- Produces: `func (m *Model) goToRow(r barorder.Row)` - a tab row goes to the tab (`focusAsInput` via `clickTab`-like path, unfolding with `revealTab`); a project row goes into the project (`m.landProject(id)` from Task 3; until then implement `landProject` here: if the project has tabs, go to its first, else send `TypeProject{Project: id}`).

- [ ] **Step 1: Failing tests:**
  - `TestTopLevelProjectRowsNumbered` (app): `treeWindow(t, o, "", "h", treeTabs)`; `barText` shows `1 harness`, `2` on the SD-616 row, `3` on SD-700, `4 zsh`.
  - `TestNumberKeyIntoProject` (app): at the top level, prefix then 2 focuses `main` (SD-616's first tab) and sends a show for it, no `TypeGoToNumber`.
  - `TestNumberKeyLooseTabAfterProjects`: prefix then 4 focuses `loose`.
  - `TestTabBarDigitOnProjectRow`: in the tab bar at the top level, `2` goes into SD-616.
  - `TestListTabsNumbersMatchScreen` (server): with `projectWindow(t)`, each listed tab's `Number` equals `barorder.Number` over the server's own `tabsMessage` tabs and projects, and a top-level tab after the projects gets its number counting the project rows; sd-616's main agent's number is its place in sd-616's list, not the whole list.
- [ ] **Step 2: Run** `go test ./internal/app/ ./internal/server/ -run 'Numbered|NumberKey|DigitOnProject|NumbersMatch'` - FAIL.
- [ ] **Step 3: Implement.** Left list numbers come from the row's place in `barorder.Rows(m.allTabs, m.projects, m.barProject())`; project rows draw their number where `▸` was (keep `▸` after the number). Number keys always resolve in the window (drop the `sectionsApply` branch and the `TypeGoToNumber` send). `listed` builds `[]protocol.TabInfo` (ID, Kind, Key, Role, ProjectID, Depth) and `[]protocol.ProjectInfo` (ID, Archived) from `inTreeOrder` and `s.work.List()`, in-bar tabs only, and sets `Number: barorder.Number(...)`; `numberOf` the same. Update `TestLookHelp`'s golden only if its text changes.
- [ ] **Step 4: Run** `make test` - PASS.
- [ ] **Step 5: Commit** `feat: number project rows and use one numbering for the bar, keys and list_tabs`.

### Task 3: The walk outside the tab bar

**Files:**
- Modify: `internal/app/keypress.go` (`NextTab`/`PrevTab` in `do`; `stepBarTab` replaced), `internal/app/model.go` (field `walkBack string`), `internal/app/home.go` (ctrl+shift+n/p reach `do` from Home; a server focus change doesn't close Home while `walkBack` is set)
- Test: `internal/app/tabbar_test.go` (new `walk_test.go` if it reads better)

**Interfaces:**
- Consumes: `barorder.Walk`, `landProject`.
- Produces:
  - `func (m *Model) walk(delta int)` - finds the current stop (Back(walkBack) when `walkBack != ""` and Home shows or the tab bar has the keys; else the stop whose `Tab == m.focused`, a project stop counting as its Tab; none: next goes to the first, previous to the last), steps round, and lands.
  - `func (m *Model) landBack(project string)` - sends `TypeProject{Project: ""}` if `m.project != ""`; outside the tab bar opens Home with `project:<id>` highlighted; in the tab bar `browseTo("")` and picks the project's row. Sets `walkBack = project`.
  - `walkBack` is cleared by any other landing, by closing Home, and by leaving the tab bar.

- [ ] **Step 1: Failing tests,** a fixture with the spec's worked example (`walkTabs`, `walkProjects`) and the fake server answering shows and `TypeProject` (extend `answerMoves` if needed):
  - `TestWalkForwardWorkedExample`: from `h`, ten ctrl+shift+n presses land in turn on inf, inm, 1a1, Back(in) (Home open, row `project:in` highlighted, window project ""), sdf, sdm, Back(sd), scratch (Home closed), notes, h.
  - `TestWalkBackwardIsReverse`: the same ten with ctrl+shift+p from `h` give the reverse.
  - `TestWalkBackSurvivesServerReply`: after landing on Back(in), deliver the server's Tabs (project "") and show for `h`: Home still open on `project:in`, next goes to sdf.
  - `TestWalkHarnessDroppedDown`: harness up over `inm`: ctrl+shift+n hides it and lands on 1a1.
  - `TestWalkEmptyProject`: a project with no tabs: landing on its stop sends `TypeProject{Project: id}`; next lands on its Back.
  - `TestWalkFromHome`: Home opened by A (no walk), focused `inm`: ctrl+shift+n closes Home and lands on 1a1.
  - Replace `TestNextTabFollowsSections`, `TestPrevTabWraps`, `TestNextTabOutsideSectionsAsksServer` with walk equivalents (no `TypeNext`/`TypePrevious` sent).
- [ ] **Step 2: Run** `go test ./internal/app/ -run Walk` - FAIL.
- [ ] **Step 3: Implement** `walk`, `landBack`, `landProject` (moved here if written in Task 2), and the Home key routing.
- [ ] **Step 4: Run** `make test` - PASS.
- [ ] **Step 5: Commit** `feat(app): next/previous walk every tab and project, with project rows and Back as stops`.

### Task 4: The walk in the tab bar

**Files:**
- Modify: `internal/app/keypress.go` (`tabBarKey`: ctrl+shift+n/p, matched by the keymap's `NextTab`/`PrevTab`, run `walk` before `nav.Feed`)
- Test: `internal/app/tabbar_test.go`

- [ ] **Step 1: Failing tests:**
  - `TestTabBarWalkKeepsBarOpen`: tab bar open on `inm`: ctrl+shift+n lands on 1a1, mode still `modeTabBar`, `barSelection` on 1a1.
  - `TestTabBarWalkBackHighlightsProject`: from 1a1 in the tab bar, ctrl+shift+n: window project "" after the server's reply, the bar shows the top level with the InOut row picked, Home not open; next again lands on sdf, bar still open.
  - `TestTabBarWalkFromBrowse`: browsing SD-616 while on `inm`: ctrl+shift+n lands on 1a1 and browsing ends.
  - `TestTabBarJKStillOnlyHighlight`: j moves the highlight, no show sent.
- [ ] **Step 2: Run** `go test ./internal/app/ -run TabBarWalk` - FAIL.
- [ ] **Step 3: Implement.** The walk's landing in tab bar mode keeps `modeTabBar` (don't call `clickTab`, which leaves it) and moves `barSel`/`barPick` to the landing row.
- [ ] **Step 4: Run** `make test` - PASS.
- [ ] **Step 5: Commit** `feat(app): ctrl+shift+n/p walk in the tab bar too`.

### Task 5: Clicking project rows and Back in the left list

**Files:**
- Modify: `internal/app/mouse.go` (`barPress`: project row → `landProject`, Back row → `landBack(m.barProject())`; `clickBrowse` goes if nothing else uses it)
- Test: `internal/app/tabbar_test.go` (rewrite `TestTabBarClickBackRow`, `TestTabBarClickProjectRow`)

- [ ] **Step 1: Failing tests:**
  - `TestClickProjectRowGoesIn`: top level on `h`, click SD-616's row: focuses `main`, window not in tab bar mode.
  - `TestClickBackGoesOut`: in SD-616 on `1b1`, click Back: sends `TypeProject{Project: ""}`, Home opens on `project:sd-616`.
  - `TestClickBackInTabBar`: same with the tab bar holding the keys: bar shows the top level with SD-616 picked, Home not open.
  - `TestEnterProjectRowStillPeeks`: `TestTabBarEnterProjectRow` unchanged and passing.
- [ ] **Step 2: Run** - FAIL. **Step 3: Implement.** **Step 4: Run** `make test` - PASS.
- [ ] **Step 5: Commit** `feat(app): clicking a project row or Back goes there`.

### Task 6: Home numbers and clicks

**Files:**
- Modify: `internal/app/home.go` (`homeTreeRow` draws the number; `homeKey` digits 1-9 before `nav.Feed`; `homeMouse` click = press and release on the same row → `homeEnter`, on the fold arrow → `homeFold`), `internal/app/model.go:367` (wheel in Home steps the highlight one row per notch)
- Test: `internal/app/home_test.go`

- [ ] **Step 1: Failing tests:**
  - `TestHomeNumbers`: top-level Home shows `1` on harness, `2` on SD-616, `3` on SD-700, `4` on the loose zsh; SD-616's tabs show no number.
  - `TestHomeDigitGoes`: `2` on Home closes it and goes into SD-616 (focuses `main`); `4` goes to `loose`.
  - `TestHomeClickTabGoes`: click on the 1B1 row: Home closes, 1B1 focused.
  - `TestHomeClickProjectGoesIn`: click on the SD-700 row: Home closes, focuses `other`.
  - `TestHomeClickFoldArrow`: click on SD-616's fold arrow folds it, Home stays open.
  - `TestHomeDragStillMoves`: existing drag test still passes.
  - `TestHomeWheel`: wheel down moves the highlight down one row.
- [ ] **Step 2: Run** `go test ./internal/app/ -run Home` - FAIL. **Step 3: Implement.** **Step 4: Run** `make test` - PASS.
- [ ] **Step 5: Commit** `feat(app): numbers and one-click go on Home`.

### Task 7: The selected row's look

**Files:**
- Modify: `internal/theme/theme.go` (`Selected` → `#363a52`), `internal/app/tabbar.go` (▶ before the number on the selected row: tab, project and Back rows; bold name follows `barSelection()` in tab bar mode, the focused tab otherwise), `internal/app/rail.go` (rail keeps the background only, no room for ▶), `internal/app/home.go` (`homeTreeRow` uses `t.Selected` and ▶ instead of `t.Highlight`)
- Test: `internal/app/tabbar_test.go`, `internal/app/home_test.go`, golden views as they change

- [ ] **Step 1: Failing tests:**
  - `TestSelectedRowMarker`: tab bar on `1b1`: its row starts `▶`, no other row does.
  - `TestTabBarBoldFollowsHighlight`: in the tab bar with the highlight moved off the focused tab, the highlighted name is bold and the focused one isn't.
  - `TestHomeSelectedNotPurple`: Home's selected row background is `#363a52`, not `#2c2250`.
- [ ] **Step 2: Run** - FAIL. **Step 3: Implement**; numbers keep their width (the ▶ takes the cell before the number, a space on other rows). **Step 4: Run** `make build test lint` - PASS.
- [ ] **Step 5: Commit** `feat(app): a selected row you can see`.

### Task 8: Help and docs, whole-branch check

- [ ] Update the help text and any docs that say next/previous stays in a project or that project rows have no number (`grep -rn "next tab\|no number" internal docs README*`), regenerate goldens.
- [ ] Run `make build test lint`; commit `docs: next/previous walks every project`.
