# Reuse or archive old projects Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The harness carries on in an existing project instead of making a duplicate, a main agent can join a project that has one, and finished idle projects archive themselves and come back when they wake.

**Architecture:** All server side (`internal/work`, `internal/server`, `internal/mcp`, the harness role text). Every view already hides archived projects, so flipping `Archived` on the server is the whole UI change. The server tracks a per-project last-activity time and runs a one-minute check.

**Tech Stack:** Go. Tests with the server test helpers in `internal/server/harnesscalls_test.go` (`harnessServer`, `inProject`, `withState`, `withSession`, `opAnswer`, `opCall`) and `internal/server/calls_test.go` (`callServer`).

**Spec:** `docs/superpowers/specs/2026-12-15-project-reuse-design.md`

## Global Constraints

- Never touch A's live InOut: tests run with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temp folders and `INOUT_SOCKET`, `INOUT_TAB_ID` blank (the existing helpers do this). Never run an installed `inout`, `make install` or `inout restart`.
- No change under `internal/app`.
- `make build test lint` must pass at the end of every task.
- Commit messages end with a blank line and `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Idle time before auto-archive: 24 hours. Check interval: 1 minute. Duplicate check looks at projects archived in the last 30 days.
- Comments and messages in plain UK English, the codebase's style (short sentences, no em-dashes).
- `work.Store.Restore(id string) error` and `protocol.TypeRestoreProject = "restore-project"` (Message{Project}) are a shape the redesign already agreed: keep exactly those names.

## Review Focus

1. **Server restart with done sessions in an auto-archived project.** Restoring tabs from disk must not count as a wake; the project stays archived. Test in Task 2.
2. **A context or look-line update on a done session** (EventChanged with no state change) must not restart the idle clock, or nothing ever archives. Test in Task 2.
3. **A window looking at a done session for over 24 hours.** The project must not archive under it. Test in Task 3.
4. **Moving a main agent whose own sessions come with it** into a project with a main: the sessions stay under the moved agent, only the moved agent changes parent. Test in Task 4.
5. **Reusing a project whose key "0" is already taken** (it was grown once before): the old main agent must not end up with a duplicate key. Test in Task 5.

---

### Task 1: Project activity time, archive time and Restore in the store

**Files:**
- Modify: `internal/work/projects.go` (Project struct :19-26, Archive :155)
- Test: `internal/work/projects_test.go`

**Interfaces:**
- Produces:
  - `Project.Active int64` (`json:"active,omitempty"`, unix seconds) and `Project.ArchivedAt int64` (`json:"archivedAt,omitempty"`)
  - `func (p Project) LastActive() time.Time` - `Active`, or `Created` when `Active` is 0
  - `func (s *Store) Touch(id string, now time.Time) error` - sets `Active` to now when now is later; no save when it isn't
  - `func (s *Store) ArchiveAt(id string, now time.Time) error` - `Archived = true`, `ArchivedAt = now`. `Archive(id)` becomes `ArchiveAt(id, time.Now())`
  - `func (s *Store) RestoreAt(id string, now time.Time) error` - `Archived = false`, `ArchivedAt = 0`, `Active = now`. `func (s *Store) Restore(id string) error` is `RestoreAt(id, time.Now())`

- [ ] **Step 1: Write failing tests**
  - `TestTouchMovesActiveForwardOnly`: Touch at t+10s then t+5s leaves `Active == t+10s`; reloading the store from its file gives the same.
  - `TestLastActiveFallsBackToCreated`: a project loaded from a work.json written without `active` has `LastActive() == Created`.
  - `TestArchiveAtAndRestore`: ArchiveAt(t) gives `Archived && ArchivedAt == t.Unix()`; RestoreAt(t2) gives `!Archived && ArchivedAt == 0 && Active == t2.Unix()`; both on an unknown id return an error naming it.
- [ ] **Step 2: Run** `go test ./internal/work/ -run 'Touch|LastActive|ArchiveAt' -v` - FAIL (undefined).
- [ ] **Step 3: Implement** the fields and methods above through the existing `change` helper.
- [ ] **Step 4: Run** the same - PASS; then `make build test lint`.
- [ ] **Step 5: Commit** `feat(work): projects keep their last activity and when they were archived, and can be restored`

### Task 2: Activity, wake and restore on the server

**Files:**
- Create: `internal/server/projectlife.go` (activity tracking, restore, standing check, later the archiver)
- Modify: `internal/server/server.go` (`handle` :719 calls the tracker; seed it before `readEvents` starts), `internal/server/closed.go` (Reopen's top-level rule :199-209 and `projectOpen` :374), `internal/server/client.go` (handle `TypeRestoreProject` beside `TypeArchiveProject` :297), `internal/protocol/protocol.go` (add `TypeRestoreProject = "restore-project"`), `internal/server/forum.go` (`postToForum` :81 touches the project), `internal/server/harnesscalls.go` (register `project-restore`), `internal/mcp/server.go` (tool `project_restore`, args `{project string}`)
- Test: `internal/server/projectlife_test.go`

**Interfaces:**
- Consumes: Task 1's `Touch`, `RestoreAt`.
- Produces:
  - `func (s *Server) restoreProject(id string) error` - `RestoreAt(id, s.clock())` then `s.resendTabs()`; no-op (nil) when the project isn't archived.
  - `func (s *Server) noteActivity(e Event)` - called from `handle` for every event but `EventOutput`. Keeps `s.lastSeen map[string]tabSeen` (`type tabSeen struct{ project string; state claude.State }`, guarded by `s.mu` or its own mutex). For e.Tab: if added, removed, or project or Claude state differs from what was seen, `Touch` the old and new project at `s.clock()`. If the tab's state just became `working` or `needs_you` and its project is archived, `restoreProject`.
  - `func (s *Server) seedSeen()` - fills `lastSeen` from `s.tabs.List()` without touching anything; called once before events are read.
  - `func (s *Server) isStanding(p work.Project) bool` - its name matches a `cfg().StandingProjects` entry's trimmed name, ignoring case.
  - Op `project-restore` (harness only via `harnessCaller`): `{project}` → `restoreProject`; answers `"restored <id>"`; error for an unknown id.
  - Reopen: a closed tab whose project still exists (archived or not) keeps its project; the server restores that project when the tab comes back. `projectOpen` keeps its name but means "exists". The existing "main agent reopened into a project with a main becomes an ordinary session" rule stays.
  - `postToForum` calls `Touch` on the post's project.

- [ ] **Step 1: Write failing tests** in `projectlife_test.go`, using `harnessServer`, a project made with `srv.work.Create`, and `srv.clock` set to a fixed time the test moves:
  - `TestStateChangeTouchesProject`: a tab in the project goes `working` → `done` (via `withState`, then deliver the event the way `handle` gets it: call `srv.noteActivity(Event{Kind: EventChanged, Tab: id})`); `LastActive()` is the clock's time.
  - `TestUnchangedStateDoesNotTouch` (Review Focus 2): a second `EventChanged` with the same state after the clock moves 1h leaves `Active` unchanged.
  - `TestWakeRestoresArchivedProject`: archive the project, set its done tab to `needs_you`, note the event; the project isn't archived and `Active` is now.
  - `TestRestartDoesNotRestore` (Review Focus 1): archive the project with a done tab in it, call `seedSeen()` then `noteActivity(Event{Kind: EventAdded, Tab: id})` for that same done tab; the project stays archived.
  - `TestRestoreOpAndMessage`: `opCall(... "project-restore", harness, {"project": id})` restores; the same from a non-harness tab is refused with "only the harness"; a `TypeRestoreProject` message from a client restores (follow how the existing archive-project client test drives `TypeArchiveProject`, if there is one; otherwise call the client handler the same way other client.go tests do).
  - `TestReopenBringsArchivedProjectBack`: close a tab in a project, archive the project, reopen the tab; it is in the project (not the top level) and the project is restored.
  - `TestForumPostTouchesProject`.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'Touch|Unchanged|Wake|RestartDoesNot|RestoreOp|ReopenBrings|ForumPostTouches' -v` - FAIL.
- [ ] **Step 3: Implement** as in Interfaces. MCP tool description: "Brings an archived project back into the project switcher. Harness only." Add `project_restore` wherever the harness tools are listed for the harness-only test (`TestHarnessToolsRefusedForOthers`).
- [ ] **Step 4: Run** the tests - PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(server): projects keep an activity clock and come back when a session in them wakes`

### Task 3: The auto-archiver

**Files:**
- Modify: `internal/server/projectlife.go`, `internal/server/server.go` (start the loop beside the other startup work :102; stop on `s.done`), `internal/server/tabs.go` (a locked accessor for `Tab.LastOutput` if none exists)
- Test: `internal/server/projectlife_test.go`

**Interfaces:**
- Consumes: Task 1, Task 2's `isStanding`.
- Produces:
  - `const autoArchiveAfter = 24 * time.Hour`, `const autoArchiveEvery = time.Minute`
  - `func (s *Server) autoArchive(now time.Time) []string` - archives (with `ArchiveAt(id, now)`, never closing tabs) and returns the ids of every project that: isn't archived; isn't standing; has no tab with a Claude session that isn't `done` or is flagged (`Claude.Look != ""`), and no Claude tab still starting (`Kind == "claude"`, `Claude == nil`, no `Resume`); has no tab (or float over one) for which `s.shownInWindow(id)` is true; and whose latest of `LastActive()` and its plain shell tabs' `LastOutput` is at least `autoArchiveAfter` before now. Forum tabs don't count either way. Calls `s.resendTabs()` once when it archived anything, and logs each id archived.
  - The loop: a goroutine with a `time.Ticker(autoArchiveEvery)` calling `s.autoArchive(s.clock())`.

- [ ] **Step 1: Write failing tests**, each with a project whose `Active` is set 25h before the test's now unless said:
  - `TestAutoArchivesQuietDoneProject`: one done session → archived, its tab still open (in `ts.List()`, `InBar()`).
  - `TestAutoArchiveWaitsForIdle`: Active 23h ago → not archived.
  - `TestAutoArchiveSkips` table: a working session; a needs_you session; a done but flagged session; a standing project (settings `StandingProjects` with its name in other case); a shell tab with output 1h ago → none archived.
  - `TestAutoArchiveSkipsProjectOnScreen` (Review Focus 3): a done session shown in a connected window (use however existing forum tests make `shownInWindow` true) → not archived.
  - `TestAutoArchiveEmptyProject`: a project with no tabs, quiet 25h → archived.
- [ ] **Step 2: Run** `go test ./internal/server/ -run AutoArchive -v` - FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** - PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(server): a finished project quiet for a day archives itself without closing its tabs`

### Task 4: A main agent joins a project that has one

**Files:**
- Modify: `internal/server/harnesscalls.go` (`moveTab` :476-526), `internal/mcp/server.go` (move_tab description)
- Test: `internal/server/harnesscalls_test.go` (extend `TestMoveTab` or add beside it)

**Interfaces:**
- Consumes: Task 1's `ArchiveAt`, Task 2's `restoreProject`.
- Produces: `moveTab` behaviour:
  - Target has a main agent: the moving main agent gets key `""` (via `setKey`), `Parent` = the target's main agent, `OpenedBy` = that main agent (as `projectGrow` does). Its own sessions keep their parent (it).
  - Target archived: restored before the move.
  - After the move, each project the tabs left that has no in-bar tabs other than its forum tab is archived with `ArchiveAt(id, s.clock())` (tabs not closed), then `resendTabs`.
  - More than one main agent among the moving tabs is still refused.
- [ ] **Step 1: Write failing tests**
  - `TestMoveMainIntoProjectWithMain`: project A with main `a` and its session `a1`; project B with main `b`. Move `a` into B: `a` has key "", parent `b`, project B; `a1` has parent `a`, project B; `mainOf(B) == b`; project A is archived.
  - `TestMoveIntoArchivedProjectRestoresIt`.
  - `TestMoveLeavesNonEmptyProjectAlone`: moving one ordinary session out of a project that still has its main → that project isn't archived.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'TestMove' -v` - the new tests FAIL, `TestMoveTab`'s old "already has a main agent" assertion fails too: update it to the new behaviour.
- [ ] **Step 3: Implement.** move_tab's description: say a main agent moved into a project that has one joins it as an ordinary session under that project's main agent.
- [ ] **Step 4: Run** - PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(server): a main agent moved into a project with one joins it under its main agent`

### Task 5: project_create carries on in an existing project

**Files:**
- Modify: `internal/server/harnesscalls.go` (`projectCreateArgs`, `makeProject` :348, `projectGrow` :406), `internal/mcp/server.go` (`projectCreateArgs` :115-122, tool description :200)
- Test: `internal/server/harnesscalls_test.go`

**Interfaces:**
- Consumes: Task 2's `restoreProject`.
- Produces:
  - `projectCreateArgs.Project string` (`json:"project"`). With it, `name` may be empty (the project's name is used for the main agent's title); the shape and role rules are unchanged.
  - `func (s *Server) putMainAbove(caller string, p work.Project, old store.TabRecord, role roles.Role, o Opening) (store.TabRecord, error)` - factored out of `projectGrow`: under `s.mainMu` (the caller holds it), old gets key `"0"` if no other tab in the project has key "0", else key `""`; opens the new main (`Key: "main", Root: true, Unowned: true`, `Project: p.ID`); old's parent and `OpenedBy` become the new main; `SetMain`. On open failure, old gets its key back. `projectGrow` uses it.
  - `makeProject` with `Project`: unknown id → error `no project "<id>"`; archived → `restoreProject` first; no main open → opens one as today (no `work.Create`); main open → `putMainAbove`. A planned shape opens the forum. Touches the project. Returns `projectCreated{Project, Tab}`.
- [ ] **Step 1: Write failing tests**
  - `TestProjectCreateCarriesOnInProject`: make a single project with a builder (designer stand-in), set its session done, archive the project; `project-create` with `{"project": id, "shape": "planned", "prompt": "Build it."}` → same project id, project not archived, a planner with key main is `mainOf`, the old session has key "0" and parent the planner, the forum tab exists, `srv.work.List()` has no new project.
  - `TestProjectCreateCarriesOnWithNoMain`: project whose main closed (no tabs) → new main, key main, no other tabs.
  - `TestProjectCreateCarryOnKeyZeroTaken` (Review Focus 5): the project already has a tab with key "0"; the old main ends up with key "".
  - `TestProjectCreateUnknownProject` → error naming the id.
  - `TestProjectGrowPutsPlannerAbove` still passes unchanged.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'ProjectCreate|ProjectGrow' -v` - new ones FAIL.
- [ ] **Step 3: Implement.** Tool description for `project`: "An existing project's id to carry on in instead of making a new one: its folder and forum carry over, it comes back if archived, and a main agent still open there goes under the new one."
- [ ] **Step 4: Run** - PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(server): project_create can carry on in an existing project`

### Task 6: project_create catches likely duplicates, and the harness role says to reuse

**Files:**
- Modify: `internal/server/harnesscalls.go` (`projectCreate` :333, args `New bool json:"new"`), `internal/mcp/server.go` (arg `new`), `internal/roles/builtin/harness.md` ("Starting work" :29-53), `README.md` if it lists project_create's arguments (check with grep)
- Create: `internal/server/samework.go`
- Test: `internal/server/samework_test.go`, `internal/server/harnesscalls_test.go`

**Interfaces:**
- Produces:
  - `func sameWork(name, ticket string, list []work.Project, now time.Time) (work.Project, bool)` - the first project in list that isn't archived, or was archived (`ArchivedAt`) within 30 days of now, and either has the same non-empty ticket (ignoring case) or the same name stem. Name stem: lower case, split on every run of characters that aren't letters or digits, first two words joined by a space (the one word when there is one). A project archived with `ArchivedAt == 0` counts as archived long ago.
  - In `projectCreate` only (not `makeProject`, so a window's new project and standing projects never hit it): when neither `Project` nor `New` is set and `sameWork` finds p, error: `<p.Name> (<p.ID>) looks like the same work: pass project "<p.ID>" to carry on in it, or new: true to make a separate project`.
- [ ] **Step 1: Write failing tests**
  - `TestSameWork` table: "InOut redesign implementation" vs live "InOut redesign: what's going on at a glance" → match; vs "InOut plugins" → none; ticket "sd-616" vs live "SD-616 Session policy" with ticket "SD-616" → match; vs one archived 10 days ago → match; archived 40 days ago → none; archived with no ArchivedAt → none; one-word "General" vs "General notes" → none.
  - `TestProjectCreateRefusesSameWork`: the refusal text exactly as above; the same call with `"new": true` makes a second project.
- [ ] **Step 2: Run** `go test ./internal/server/ -run 'SameWork' -v` - FAIL.
- [ ] **Step 3: Implement.** harness.md, in "Starting work" before "Make the project with project_create": a short step saying to read `projects_list` first and, when a project there is the same work (same ticket, or a name that starts the same, archived ones included), carry on in it with `project_create` `project` rather than making a new one; project_create refuses a likely duplicate and `new: true` is only for work that really is separate. Mention `project_restore` for bringing an archived project back, and that `move_tab` of a main agent into a project that has one makes it a session there. Keep A's voice: plain, short.
- [ ] **Step 4: Run** - PASS; `make build test lint`. Also run `go test ./internal/app/ -run TestLookHelp` - if README changed and the help golden differs, regenerate with that test's `-update` flag and check the diff is only the README change.
- [ ] **Step 5: Commit** `feat(harness): project_create catches likely duplicates and the harness reuses projects`

### Task 7: project_close, for a main agent or the harness

Added on 15 Dec at A's request ("you should be able to close projects"): today a main agent can't close its own tab, its forum tab or its project, and the harness has no archive tool.

**Files:**
- Modify: `internal/server/harnesscalls.go` (register `project-close`; `archiveProject` :530 gains the close order), `internal/mcp/server.go` (tool `project_close`, args `{project string}` optional), `internal/roles/builtin/planner.md` and `harness.md` (one line each on closing a finished project)
- Test: `internal/server/harnesscalls_test.go`

**Interfaces:**
- Consumes: Task 1's `ArchiveAt`.
- Produces:
  - Op `project-close` `{project}`. Callers: the harness (any project, `project` required), or a project's main agent (`mainOf(r.ProjectID) == caller`; `project` empty or its own id). Anyone else: error `only the harness or the project's main agent can close a project`.
  - Refuses while any tab in the project other than the caller has a Claude session `working` or `needs_you`: error `can't close <id> yet: <name> is working, <name> is waiting on A` (each such tab by its bar name, in bar order, joined with ", ").
  - Otherwise: `ArchiveAt(id, s.clock())`, then closes every in-bar tab in the project (forum tab and sessions) with the main agent's tab last. When the caller is one of the tabs, its close happens after the reply is sent (close it in a goroutine after the others, as `archiveProject` already closes asynchronously; a short delay so the MCP answer reaches it is fine). Answers `closed <id>: <n> tabs`. `resendTabs()`.
  - `archiveProject` (the window's archive) keeps its behaviour; share the close-in-order code between the two.
- [ ] **Step 1: Write failing tests**
  - `TestProjectCloseByMainAgent`: planned project with main `m`, forum tab, done session `s`; `project-close` from `m` → project archived, `s` and the forum tab closed, `m` closed last (assert order through whatever records closes, e.g. the closed-tab history order, or the tab list emptying with `m` the last gone).
  - `TestProjectCloseRefusesWhileWorking`: a working session and a needs_you session → error text exactly as above; nothing archived or closed.
  - `TestProjectCloseByHarness`: the harness closes another project by id.
  - `TestProjectCloseRefusesOthers`: an ordinary session in the project → refused with the text above.
- [ ] **Step 2: Run** `go test ./internal/server/ -run ProjectClose -v` - FAIL.
- [ ] **Step 3: Implement.** Tool description: "Closes a finished project: archives it and closes its forum and session tabs, your own last. Refuses while a session in it is working or waiting on A. The harness names the project; a main agent closes its own."
- [ ] **Step 4: Run** - PASS; `make build test lint`.
- [ ] **Step 5: Commit** `feat(server): a main agent or the harness can close a finished project`
