# Bar sections and harness keys Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Inside a project the tab bar shows a PROJECT section (forum, main agent) and a TABS section, and new keys drop down the harness for where A is or the top-level harness.

**Architecture:** The window reorders its own copy of the project's tabs into the two sections and adds two non-selectable row kinds to the bar's row list; the server and home page don't change their tree. The harness drop-down learns to drop down a project's main agent: the window's harness request carries an optional project, and the server answers with that project's main agent instead of the harness.

**Tech Stack:** Go, bubbletea v2 / ultraviolet, InOut's own `internal/app`, `internal/keys`, `internal/server`, `internal/protocol`.

**Spec:** `docs/superpowers/specs/2026-12-09-bar-sections-and-harness-keys-design.md`

## Global Constraints

- Section headings read exactly `PROJECT` and `TABS` (d85), drawn muted. The break is one empty row.
- No sections at the top level, and none when either section would be empty.
- Keys: prefix `space` and `ctrl+shift+h` = harness for where A is; prefix `shift+space`, prefix `S` and `ctrl+alt+shift+h` = top-level harness (d86, d88, d96). ultraviolet writes modifiers as ctrl, alt, shift, so the key string is `ctrl+alt+shift+h`.
- "Where A is" is `m.project`, never the project A is browsing with tab 2's rows.
- The server's tree order, the protocol's tab list and the home page don't change.
- Tasks 4 and 5 start only after the projects-in-tab-list branch has merged to main and this branch is rebased on it (row kinds `rowProject`/`rowBack` and the row cursor come from there, p4). Tasks 1 to 3 don't touch its code and can go first.
- Run tests with `make test`. A single package: `go test -race ./internal/app/ -run <Name>`.

## Review Focus

1. A project with a main agent but nothing else (no forum, no other tabs): no headings, just the tree. Pinned in Task 3.
2. A project with no main agent: prefix space drops down the top-level harness. Pinned in Task 1.
3. Main agent's tab closes while it's dropped down: the drop-down goes away as the harness's does today. Pinned in Task 1.
4. Selection on the main agent, j once: lands on the first tab under TABS, never on a heading or the break; k from there comes back. Pinned in Task 4.
5. Clicking a section heading or the break does nothing (no tab picked, no drag starts). Pinned in Task 4.

---

### Task 1: Harness for where A is, and the top-level harness

**Files:**
- Modify: `internal/keys/keys.go` (actions, labels, `All()`, `defaultDirect`, `afterPrefix` "Projects" group)
- Modify: `internal/keys/keys_test.go:141-165` (`TestPopupGroups` expects the new keys)
- Modify: `internal/app/harness.go` (`toggleHarness`, title row)
- Modify: `internal/app/keypress.go:321` (action switch)
- Modify: `internal/app/model.go:138-146` (drop-down state)
- Modify: `internal/server/client.go:669-685` (`(*client).harness`)
- Modify: `internal/protocol/protocol.go:129-133` (TypeHarness comment: Project)
- Test: `internal/app/harness_test.go`, `internal/server/harness_test.go`

**Interfaces:**
- Produces: `keys.TopHarness Action = "top-harness"`, label `"Top-level harness"`. `keys.Harness` keeps its name and becomes "the harness for where you are", label `"Harness"`.
- Produces: `func (m *Model) toggleHarness(top bool)`; `Model.harnessTop bool` (which one is down).
- Produces: `TypeHarness` from a window with `Project` set asks for that project's main agent; empty asks for the top-level harness. The reply is unchanged.
- Consumes: `func (s *Server) mainOf(project string) string` (`internal/server/calls.go:547`).

- [ ] **Step 1: Write the failing key tests** in `keys_test.go`

`TestPopupGroups`: the "Projects" group's shown keys are `h o m f space S` and actions `Home ProjectPicker MoveTab Forum Harness TopHarness`. The `S` item's keys are `[]string{"S", "shift+space"}`.
`TestHarnessDirectKeys`: `Resolve` with default settings maps `ctrl+shift+h` to `Harness` and `ctrl+alt+shift+h` to `TopHarness`. `TestEveryActionHasALabel` passes with `TopHarness` in `All()` after `Harness`.

- [ ] **Step 2: Run them, see them fail**

Run: `go test ./internal/keys/ -run 'TestPopupGroups|TestHarnessDirectKeys|TestEveryActionHasALabel'`
Expected: FAIL, `TopHarness` undefined.

- [ ] **Step 3: Add the action and keys** in `keys.go`. Direct keys go in `defaultDirect` with short labels `"harness"` and `"top harness"`, both in `notInStrip` (the strip has no room). Shown key in the popup is `S`; `shift+space` is the second key of the same item.

- [ ] **Step 4: Run, see them pass.** Same command, expected PASS.

- [ ] **Step 5: Write the failing window tests** in `harness_test.go`, using `treeWindow(t, o, project, on, tabs)` with a project `"p1"` holding a forum, a tab `{ID: "main1", ProjectID: "p1", Key: "main", Name: "planner"}`, a shell `"s1"` focused, and the top-level harness `{ID: "h", Role: "harness"}`:

- `TestHarnessKeyInProjectAsksForMain`: press prefix then `space`; the fake server got `TypeHarness` with `Project == "p1"`. Reply `{TypeHarness, ID: same, Tab: "main1"}`; the view's box title row contains `planner`, and keys go to `main1`.
- `TestTopHarnessKeyInProject`: prefix then `S`; the message has `Project == ""`. Reply with `Tab: "h"`; title row contains `Harness`.
- `TestHarnessKeyAtTopLevelAsksForHarness`: window at the top level, prefix `space`, `Project == ""`.
- `TestHarnessSwapAndHide`: main agent down, prefix `S` sends a new ask with `Project == ""` (swap, not hide); with the top-level harness down, prefix `S` again hides it.
- `TestHarnessKeyOnMainSaysSo`: focused on `main1`, prefix `space`; no message sent, notice `You're on planner`.
- `TestMainDropDownGoesWhenItCloses`: main agent down, server sends tabs without `main1`; the drop-down is gone.

- [ ] **Step 6: Run, see them fail.** `go test -race ./internal/app/ -run 'TestHarness|TestTopHarness|TestMainDropDown'` → FAIL.

- [ ] **Step 7: Implement in the window.** `toggleHarness(top bool)`: if a drop-down is up and `harnessTop == top`, hide it; if one is up for the other, hide it and carry on to ask. The target is the project's main agent when `!top && m.project != ""`, else the harness; the "You're on" check compares the focused tab to that target (the harness by `Role == "harness"`, the main agent by `Key == "main" && ProjectID == m.project`) and the notice is `"You're on " + name`, `"You're on the harness"` for the harness. Send `Project: m.project` only for the main agent. The title row shows `"Harness"` for the harness and the tab's name otherwise. The keypress switch: `keys.Harness` → `toggleHarness(false)`, `keys.TopHarness` → `toggleHarness(true)`. If the project has no main agent in `allTabs`, treat it as `top`.

- [ ] **Step 8: Run, see them pass.** Same command, PASS.

- [ ] **Step 9: Write the failing server test** in `internal/server/harness_test.go`, using `projectWindow(t)`:

`TestHarnessMessageWithProjectGivesMain`: the client sends `{TypeHarness, ID: "a1", Project: <its project>}`; the reply's `Tab` is the project's main agent's id, and the harness's `harnessShown` time is unchanged (no fresh-start logic ran). With `Project` naming a project that has no main agent, the reply's `Tab` is the harness's id.

- [ ] **Step 10: Run, see it fail.** `go test -race ./internal/server/ -run TestHarnessMessageWithProject` → FAIL.

- [ ] **Step 11: Implement in `(*client).harness`:** when `m.Project != ""` and `c.srv.mainOf(m.Project) != ""`, use that id and skip `openHarness`; otherwise as today. Update the `TypeHarness` comment in `protocol.go`.

- [ ] **Step 12: Run `make test`.** Expected: all PASS.

- [ ] **Step 13: Commit**

```bash
git add internal/keys internal/app/harness.go internal/app/harness_test.go internal/app/keypress.go internal/app/model.go internal/server/client.go internal/server/harness_test.go internal/protocol/protocol.go
git commit -m "feat(harness): prefix space drops down the project's main agent; S and ctrl+alt+shift+h the top-level harness"
```

### Task 2: Seeing shift+space (spike, A checks by hand)

**Files:**
- Modify: `internal/app/view.go:11-14`
- Test: `internal/app/model_test.go` (or `keypress_test.go`)

**Interfaces:**
- Consumes: `keys.TopHarness` bound to `shift+space` after the prefix (Task 1).

- [ ] **Step 1: Write the failing test** `TestViewAsksForAllKeys`: `m.View().KeyboardEnhancements` has `ReportAllKeysAsEscapeCodes` and `ReportAlternateKeys` true, and `ReportEventTypes` false.

- [ ] **Step 2: Run, see it fail.** `go test ./internal/app/ -run TestViewAsksForAllKeys` → FAIL.

- [ ] **Step 3: Set the two flags** on the view in `View()`.

- [ ] **Step 4: Run `make test`**, PASS.

- [ ] **Step 5: Hand check (A).** Build (`make build` or `go build ./cmd/inout`) and reload a window onto it. A, in the new build: type in a Claude tab, vim and zsh; shifted symbols `!@#£$%^&*()_+{}:"<>?`; ctrl+c, ctrl+r, alt+b in zsh; paste a few lines; then prefix then shift+space. Put this to A as a "for you to do" task in the decisions pane and wait.

- [ ] **Step 6: Act on the result.** All fine: commit. Anything broken: revert `view.go`, remove `shift+space` from the `S` item's keys (and the test), commit that instead, and tell A prefix `S` is the key (d86's condition).

```bash
git commit -am "feat(keys): ask the terminal for every key so prefix then shift+space can open the top-level harness"
```

### Task 3: The sectioned order

**Files:**
- Modify: `internal/app/bartree.go` (`barTabs` and a new function)
- Test: `internal/app/bartree_test.go` (create if it doesn't exist)

**Interfaces:**
- Produces: `func sectionTabs(tabs []protocol.TabInfo) (out []protocol.TabInfo, own int)` - `tabs` is one project's tabs in server tree order; `out` is the forum then the main agent, then the rest; `own` is how many lead `out` (0 means no sections).
- Produces: `barTabs(all, project)` returns `sectionTabs` of its result inside a project, and `Model.barOwn int` holds `own` (set where `m.tabs` is set, `server.go:179`).

- [ ] **Step 1: Write the failing tests** `TestSectionTabs`, table-driven, each case tab ids and depths in and out:

| Case | In (id:depth) | Out | own |
| --- | --- | --- | --- |
| planned project | forum:0 ask:0 main:0 1B1:1 1B1x:2 2A1:1 zsh:0 | forum:0 main:0 1B1:0 1B1x:1 2A1:0 ask:0 zsh:0 | 2 |
| no forum | main:0 a:1 zsh:0 | main:0 a:0 zsh:0 | 1 |
| no main | forum:0 zsh:0 | forum:0 zsh:0 | 1 |
| only main and forum | forum:0 main:0 | forum:0 main:0 | 0 |
| neither | zsh:0 c:1 | zsh:0 c:1 | 0 |

Forum is `Kind == "forum"`, main `Key == "main"`. The input slice isn't changed (depths are changed on copies).

- [ ] **Step 2: Run, see it fail.** `go test ./internal/app/ -run TestSectionTabs` → FAIL.

- [ ] **Step 3: Implement `sectionTabs`** and call it from `barTabs` when `project != ""`; store `own` on the model.

- [ ] **Step 4: Run `make test`.** Existing tab bar tests that assume the old order inside a project with Asks before main will fail; update their expected order to the sectioned one only where it's that reason, and say which in the commit.

- [ ] **Step 5: Commit**

```bash
git commit -am "feat(bar): inside a project the forum and main agent lead the bar, the main agent's sessions one level up"
```

### Task 4: Section headings and the break (after rebasing on projects-in-tab-list)

**Files:**
- Modify: `internal/app/mouse.go` (`barLineKind`, `barLayout`, `barTabAt`, drag clamp at :402)
- Modify: `internal/app/tabbar.go` (`tabBar` row switch, `scrollBar` :450)
- Modify: `internal/app/rail.go` (`rail`, `railSpan` :56, `scrollRail` :139)
- Modify: the row cursor tab 2 adds for j/k (skip list)
- Test: `internal/app/tabbar_test.go`

**Interfaces:**
- Consumes: `Model.barOwn` (Task 3); tab 2's row kinds and row cursor.
- Produces: `rowSection` (the line's `tab` is -1, a new field or the kind's position says which heading) and `rowBreak`, both not selectable and not clickable.

- [ ] **Step 1: Write the failing tests** with `treeWindow` on the planned project from Task 3, bar open:

- `TestBarSectionsDrawn`: `plain()` lines in order contain `‹ Back to top level`, the project's name, `PROJECT`, `1 Forum`, `2 planner`, an empty line, `TABS`, `3 1B1`.
- `TestBarSectionsKeys`: selection on `planner`, `j` → `1B1`; `k` → `planner`; `G` and `g` (or tab 2's end keys) reach the last and first tab rows.
- `TestBarSectionHeadingClickDoesNothing`: a click on the `TABS` row and on the empty row: focus unchanged, no drag.
- `TestBarNoSectionsWhenOneEmpty`: project with only forum and main: no `PROJECT` or `TABS` in the view.
- `TestBarSectionsScroll`: a bar too short for every row, selection moved to the last tab: the last tab is drawn (the scroll counts the extra rows).
- `TestRailSectionsBreakOnly`: rail mode: an empty row between `planner`'s symbol and `1B1`'s, no heading words.

- [ ] **Step 2: Run, see them fail.** `go test -race ./internal/app/ -run 'TestBarSection|TestBarNoSections|TestRailSections'` → FAIL.

- [ ] **Step 3: Implement.** `barLayout` adds `rowSection` "PROJECT" before the first tab when `barOwn > 0`, and `rowBreak` then `rowSection` "TABS" before tab index `barOwn`. They scroll with the tabs (the project name heading and tab 2's Back row stay as they are). Scroll arithmetic counts rows from `barLayout`, not tabs times two.

- [ ] **Step 4: Run, see them pass,** then `make test`.

- [ ] **Step 5: Commit**

```bash
git commit -am "feat(bar): PROJECT and TABS headings inside a project"
```

### Task 5: Next, previous, numbers and dragging follow the sections

**Files:**
- Modify: `internal/app/keypress.go:269-272` (NextTab, PrevTab)
- Modify: `internal/app/bartree.go:267` (`dropsOnto`)
- Test: `internal/app/tabbar_test.go`

**Interfaces:**
- Consumes: `m.tabs` in sectioned order (Task 3).

The server walks its own tree for next and previous, which inside a project is forum, Asks, main agent, its sessions, the rest. With sections, the bar's order differs, so inside a project with `barOwn > 0` the window picks the next or previous tab from `m.tabs` and goes there the way a click in the bar does (`clickTab`, `mouse.go:424`), wrapping at the ends as the server does. Elsewhere it sends `TypeNext`/`TypePrevious` as today.

- [ ] **Step 1: Write the failing tests:**

- `TestNextTabFollowsSections`: focused on `planner`, ctrl+shift+n: the window asks to go to `1B1` (not `ask`).
- `TestPrevTabWraps`: focused on `forum`, ctrl+shift+p: goes to `zsh`.
- `TestNumberKeysFollowSections`: prefix then `3` goes to `1B1`. If prefix 1-9 is server-side today, route it the same way as next.
- `TestDragNotAcrossRealParent`: dragging `1B1` onto `zsh`: `dropsOnto` is false (different `ParentID`), no move sent; dragging `zsh` onto `ask` is allowed.

- [ ] **Step 2: Run, see them fail.** `go test -race ./internal/app/ -run 'TestNextTabFollows|TestPrevTabWraps|TestNumberKeysFollow|TestDragNotAcross'` → FAIL.

- [ ] **Step 3: Implement** next/prev and numbers as above; `dropsOnto` also requires `m.tabs[from].ParentID == m.tabs[onto].ParentID`.

- [ ] **Step 4: Run `make test`**, PASS.

- [ ] **Step 5: Commit**

```bash
git commit -am "feat(bar): next, previous, tab numbers and dragging follow the bar's sections"
```

### Task 6: Docs

- [ ] Update `README.md`'s keys table and the projects-and-harness spec's tab bar paragraph (`docs/superpowers/specs/2026-12-04-projects-and-harness-design.md:235`) to describe the sections and the new keys. Commit `docs: bar sections and harness keys`.
