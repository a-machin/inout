# Projects in the tab list Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** At the top level the tab bar shows each project as one row you can enter; inside a project a "Back to top level" row takes you back out; moving in and out only changes the list while the tab bar is open.

**Architecture:** The window gets a browse state beside `m.project`. `m.tabs` (the bar's tabs) becomes the tabs of the project the bar shows (`barProject()`), which is the browsed one while browsing and the window's otherwise. The bar's scrolled rows become a list of entries (a tab or a project); the Back row is a fixed row under the heading. Selection stays a tab index (`barSel`) plus a small "picked non-tab row" value. The server's only change is the waiting count.

**Tech Stack:** Go 1.26, Bubble Tea v2, lipgloss v2. Tests: Go `testing`, the app test harness in `internal/app/model_test.go`, goldens in `internal/app/testdata`.

**Spec:** `docs/superpowers/specs/2026-12-09-projects-in-tab-list-design.md`

## Global Constraints

- Work only in `/Users/aaronmachin/inout/.claude/worktrees/projects-in-tab-list` on branch `projects-in-tab-list`. Never touch `/Users/aaronmachin/inout` itself, never push, never bare `git stash`, never `make install` or `inout restart`.
- Project rows: after the harness (and anything under it), before loose tabs, in the order `m.projects` gives them (the order they were made). Archived projects get no row.
- Project rows have no number. Numbers 1 to 9 still go to tabs.
- Project row text: `▸ <name>` on its name row, with ` ● N` right-aligned in `t.NeedsYou` when N > 0; detail row `N tabs` (`1 tab` for one) muted. Purple background (`t.LookBackground`) when any tab in the project has `Look != ""`.
- Waiting counts tabs whose state is needs you or that are purple, everywhere: strip, project row, picker, home.
- Back row text: `‹ Back to top level`. It is the first row inside a project, above the heading.
- Rail: a project row is `▸`, a Back row is `‹`.
- Going in and out never changes the focused tab or sends anything to the server. Only picking a tab does.
- Writing: UK English, no em-dashes, in comments and commit messages. Commit style as `git log --oneline -10` shows (`feat(app): ...`).

## Review Focus

1. A tab in the browsed project closes, or a new one opens, while A is browsing: the list keeps showing the browsed project and the selection stays on a real row.
2. The focused tab closes while A is browsing another project: focus goes to a neighbour in the window's own project, not a browsed one.
3. A browsed project is archived (or has no tabs left) while A is inside it: the list goes back to the top level rather than showing an empty project with no way out except esc.
4. The bar is too short for every project row: scrolling keeps the selected row (project or tab) in view.
5. Leaving the tab bar by a route other than esc (a digit, the tab bar key again, `q`, a click on a tab, a top bar item): the list is back on the window's project afterwards.

---

### Task 1: Waiting counts purple as well as needs you

**Files:**
- Modify: `internal/server/server.go:1023-1040` (where `ProjectInfo.Waiting` is counted)
- Test: the existing test of `Waiting` in `internal/server` (find it with `grep -rn "Waiting" internal/server/*_test.go`), or a new `TestProjectWaitingCountsLook` in `internal/server/server_test.go`

**Interfaces:**
- Produces: `protocol.ProjectInfo.Waiting` = tabs in the bar in that project whose Claude state is needs you **or** whose `Look` is set (the field `flagLook` sets, `internal/server/claude.go:561`).

- [ ] **Step 1: Failing test.** Two tabs in project `p`: one needs you, one done but flagged (Look set). Assert `Waiting == 2`. A third tab both needs you and is flagged counts once (`Waiting == 3` with all three).
- [ ] **Step 2:** `go test ./internal/server -run Waiting` fails with 1 (or 2).
- [ ] **Step 3:** Change the condition to needs you or `r.Claude.Look != ""`. Update the `Waiting` field comment in `internal/protocol/protocol.go:483-490`.
- [ ] **Step 4:** Test passes; `go test ./internal/app -run 'Picker|Home'` still passes (they show whatever Waiting says).
- [ ] **Step 5:** Commit `feat(server): A project's waiting count includes tabs that flagged A, as the strip's does`.

### Task 2: Browse state, and the Back row inside a project

**Files:**
- Modify: `internal/app/model.go:114-153` (fields), `internal/app/bartree.go`, `internal/app/server.go:179,204`, `internal/app/model.go:310-324` (`Update`), `internal/app/mouse.go:29-96` (row kinds, `barLayout`), `internal/app/tabbar.go:47-71` (drawing the Back row), `internal/app/keypress.go:472-565` (`tabBarKey`)
- Test: `internal/app/tabbar_test.go` (new tests below), golden `testdata/tree-back.golden`

**Interfaces:**
- Produces:
  - fields `browsing bool`, `browse string` (the project the bar shows while browsing, `""` the top level), `barPick barPick` where `type barPick struct { back bool; project string }` (zero value: the selection is the tab `barSel`).
  - `func (m *Model) barProject() string`: `m.browse` while `m.browsing`, else `m.project`.
  - `func (m *Model) browseTo(project string)`: sets `browsing`, `browse`, rebuilds `m.tabs = barTabs(m.allTabs, project)`, puts the selection on the first selectable row (the Back row inside a project, the first entry at the top level), `barTop` 0.
  - `func (m *Model) endBrowse()`: clears browsing, rebuilds `m.tabs` for `m.project`, `barSel` back on `m.shownTab(m.focusedIndex())`, `barPick` zero.
  - row kind `rowBack` in `barLineKind` (tab -1).
  - `heading()` and `headingRows()` go by `barProject()`; inside a project `headingRows()` is 2 (Back, then heading).
- Rules:
  - `applyTabs` builds `m.tabs` from `barProject()`. While browsing, if the browsed project is gone from `m.projects` or archived, call `endBrowse` first and then `browseTo("")` (Review Focus 3). The focused-tab fallback at server.go:216-218 must pick its neighbour from the window's project, not the browsed list (Review Focus 2): keep a `barTabs(oldAll, m.project)` for `neighbour`.
  - `Update` ends browsing when the mode is no longer the tab bar and isn't a mode that comes back to it (rename, close confirm, project picker, found, offer, command all set a `back` of `modeTabBar`; check `m.back`, and the picker's own `back`).
  - Enter on the Back row: `browseTo("")`.
  - Enter on a tab: as today (`focusAsInput`), which already switches project on the server for a tab in another project. Browsing then ends because the mode is `modeTab`.
  - Digits 1 to 9 while browsing pick `m.tabs[n-1]` locally with `focusAsInput`, since the server numbers the window's project, not the browsed one. Not browsing: unchanged.
  - `x r m f c K J H L - + za` and plugin bar keys do nothing while `barPick` is non-zero.

- [ ] **Step 1: Failing tests** in `tabbar_test.go`, using `treeTabs`/`treeProjects`:
  - `TestTabBarBackRowInProject`: `treeWindow(t, Options{}, "ab-616", "main", treeTabs)`; `bar[0] == " ‹ Back to top level"`, `bar[1] == " AB-616"`, the forum or first tab follows. `golden(t, h, "tree-back")`.
  - `TestTabBarBackGoesToTopLevelWithoutMoving`: window in ab-616 on `main`; `h.press("ctrl+shift+b", "home", "enter")` (home selects the Back row); `barText(h)[0] == " Top level"`; `h.m.focused == "main"`; `h.srv.none(t, protocol.TypeProject)` and no show sent for another tab.
  - `TestTabBarEscEndsBrowse`: as above then `h.press("esc")`; `barText(h)[0] == " ‹ Back to top level"` again, `h.m.browsing == false`.
  - `TestTabBarBrowsedTabGoesThere`: window at top level on `loose`; browse into ab-616 (after Task 3 lands this is via its row; in this task call `h.m.browseTo("ab-616")` with the bar open); select `1b1` with `j`s, `enter`; the server gets a show for `1b1` (assert the same message `focusAsInput` sends today, as `TestHomeEnterTab` or similar in `home_test.go` asserts).
  - `TestTabBarDigitWhileBrowsing`: bar open, `browseTo("ab-616")`, press `2`; focus asked for the second ab-616 tab, and no `TypeGoToNumber` sent.
  - `TestTabBarBrowseKeepsFocusWhenFocusedTabCloses` (Review Focus 2): top level on `loose`, browse ab-616, server sends tabs without `loose`; focus goes to `h` (the window's project), not an ab-616 tab.
  - `TestTabBarBrowsedProjectArchived` (Review Focus 3): browsing ab-616, server sends projects with ab-616 archived; bar shows " Top level".
  - `TestTabBarLeavingAnyWayEndsBrowse` (Review Focus 5): table over `esc`, `q`, `ctrl+shift+b`, `1`; each leaves `browsing == false`.
- [ ] **Step 2:** `go test ./internal/app -run 'TabBar'` fails on the new tests only.
- [ ] **Step 3:** Implement as the Interfaces block says. The Back row draws like the heading row but selectable: `t.Selected` background when picked, `‹ Back to top level` in `t.Text`.
- [ ] **Step 4:** `go test ./internal/app` passes (rewrite only `tree-project` and the new golden with `-update`, and read the diff: the only change to `tree-project` is the Back row above the heading).
- [ ] **Step 5:** Commit `feat(app): Inside a project the bar starts with Back to top level, which shows the top level without leaving your tab`.

### Task 3: Project rows at the top level

**Files:**
- Modify: `internal/app/bartree.go` (entries), `internal/app/mouse.go` (`barLayout`, `barTabAt`, `barPress`, `dragOver`, `barScrollsDown`), `internal/app/tabbar.go` (`tabBar`, new `barProjectRows`, `scrollBar`, `barSelection`), `internal/app/keypress.go` (`barStep` callers, Accept), `internal/app/strip.go:172-180` only if a shared count helper is used
- Test: `internal/app/tabbar_test.go`, golden `testdata/tree-top-level.golden` (changes), `testdata/tree-project-rows.golden`

**Interfaces:**
- Consumes: Task 2's `barProject`, `browseTo`, `barPick`, `rowBack`.
- Produces:
  - `type barEntry struct { tab int; project string }` (tab -1 for a project row).
  - `func (m *Model) barEntries() []barEntry`: the shown tabs in order (`shownList()`), and when `barProject() == ""` a project entry per non-archived `m.projects` inserted before the first depth-0 tab that isn't the harness (at the end when there is none).
  - `m.barTop` becomes an index into `barEntries()`. `scrollBar`, `scrollRail`, `dragOver` and `barScrollsDown` move to entries. A project entry is two rows high in the full bar, as a tab is.
  - row kinds `rowProject` and `rowProjectDetail`; `barLine` gains `project string`.
  - `barStep(count)` moves through the selectable rows in order: the Back row (inside a project), then every entry. Up from the first entry reaches the Back row.
  - `func projectWaiting(tabs []protocol.TabInfo, id string) (waiting, count int, look bool)` in `bartree.go`: tabs in project `id` from `m.allTabs`, how many need you or are purple, how many there are, and whether any is purple.
  - Enter or a click on a project row: `browseTo(id)`. A click on a project row while not in tab bar mode opens tab bar mode first (`modeTabBar`, `barSel` as on entry), then browses.

- [ ] **Step 1: Failing tests:**
  - `TestTabBarTopLevel` (update): `bar[1]` harness, `bar[3]` is the AB-616 row: no digit in the number column, `▸ AB-616` after it (assert with `strings.Contains(bar[3], "▸ AB-616")` and that `bar[3]` has no digit before the `▸`), and `strings.HasSuffix(bar[3], "● 1")` (treeTabs: `1c1` needs you), `bar[4]` contains `4 tabs` (main, 1b1, sh, 1c1), `bar[5]` `▸ AB-700`, `bar[6]` `1 tab`, then `bar[7]` starts `▎ 2  zsh`. `golden(t, h, "tree-top-level")` rewritten and read.
  - `TestTabBarProjectRowPurple`: set `Look: "question"` on `sh`; the AB-616 name row renders with `LookBackground` (check ANSI in `h.view()` as `TestRailHighlightsTheFocusedTab` does) and shows `● 2`.
  - `TestTabBarEnterProjectRow`: top level on `loose`; `h.press("ctrl+shift+b", "home", "j", "enter")` (home = harness, j = AB-616 row); `barText(h)[0] == " ‹ Back to top level"`, `[1] == " AB-616"`; `h.m.focused == "loose"`; nothing sent to the server.
  - `TestTabBarStepCrossesProjectRows`: from harness, `j j j` lands on `loose` (harness, AB-616, AB-700, zsh); `k` goes back to AB-700.
  - `TestTabBarNoProjectRowsInsideProject`: window in ab-616; no line contains `▸ AB-700`.
  - `TestTabBarProjectRowIgnoresTabKeys`: select AB-616 row, press `x`, `r`, `m`; no close confirm, no rename, no picker.
  - `TestTabBarClickProjectRow`: mouse click on the AB-616 row's y while in modeTab; mode is the tab bar and the bar shows AB-616.
  - `TestTabBarScrollsToProjectRow` (Review Focus 4): window 120x8 with treeTabs plus five extra projects; stepping down keeps the selected row inside `barText(h)`.
  - `TestTabBarBrowsedTabsChange` (Review Focus 1): browsing AB-616 with `1c1` selected, server sends tabs without `1c1`; selection on a real row and the bar still shows AB-616.
  - Picker and home: `TestPickerWaitingCountsLook` / `TestHomeWaitingCountsLook` with `Waiting` taken from the server as today (they only display it; Task 1 changed the count). Only add these if the existing tests assume the old count.
- [ ] **Step 2:** `go test ./internal/app -run 'TabBar'` fails on the new and changed tests.
- [ ] **Step 3:** Implement as the Interfaces block says. Project rows reuse the tab row's layout: the number column is blank, the fold column holds `▸`, the name is `cleanLine(p.Name)` bold, truncated with `fitStyled`.
- [ ] **Step 4:** `go test ./internal/app` passes; rewrite goldens with `-update` and read every changed golden's diff.
- [ ] **Step 5:** Commit `feat(app): At the top level each project is one row in the bar, with its tab count and what's waiting, and enter shows its tabs`.

### Task 4: The rail

**Files:**
- Modify: `internal/app/rail.go:15-160`
- Test: `internal/app/tabbar_test.go` (`TestRailShowsTree` sits there) or `rail_test.go`

**Interfaces:**
- Consumes: Task 3's `barEntries`, `rowProject`, `projectWaiting`; Task 2's `rowBack`.
- Produces: in the rail a project entry is one row: ` ▸`, the `▸` in `t.NeedsYou` when waiting > 0 and on `t.LookBackground` when any tab inside is purple; the Back row is ` ‹`, above the heading symbol.

- [ ] **Step 1: Failing tests:** `TestRailProjectRows`: top level, `ctrl+b R`; `barText(h)[:5]` is `" ⌂", "<harness symbol row>", " ▸", " ▸", "<zsh row>"` (take the harness and zsh symbols from the current golden/test). `TestRailBackRow`: in ab-616, first row ` ‹`, then ` ◆`.
- [ ] **Step 2:** fails.
- [ ] **Step 3:** Implement; `scrollRail`/`railSpan` count project rows as one.
- [ ] **Step 4:** `go test ./internal/app` passes; `make test` and `make lint` pass.
- [ ] **Step 5:** Commit `feat(app): The rail shows projects and the Back row as one symbol each`.

### Task 5: Try it in a running InOut

- [ ] **Step 1:** `make build` in the worktree.
- [ ] **Step 2:** Run the built `bin/inout` against a throwaway state folder (`INOUT_STATE_DIR` set to a folder in the scratchpad, and its own socket so the live server isn't touched; check `scripts/` and README for how other worktrees run a second copy). Make two projects and a few loose tabs, then: enter a project row, Back, esc, pick a browsed tab, flag a tab purple and watch its project row. Capture the bar as text with `read_tab` or screenshots.
- [ ] **Step 3:** Write down for A the exact commands to try it themselves.
