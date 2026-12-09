# Standing projects implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every time InOut launches, it makes sure each project listed in the `standingProjects` setting exists and has a main agent.

**Architecture:** A new settings field lists the standing projects. A launch step in `run`, after `ensureHarness`, does three things for each entry:
- finds the project by name with a new `work.Store.FindByName`
- skips it if it's archived
- otherwise creates it if needed and opens a main agent if it has none, with a new `ensureMain`

"Has a main agent" counts tabs still being restored or held aside, through a new `Tabs.mainID`. A new built-in role, `standing`, is the default role for these main agents.

**Tech stack:** Go 1.26. The tests are `go test -race`, the `internal/server` test harness (`setup`, `runServer`, `harnessTabServer`) and the fake claude from `testprocs`.

**Spec:** `docs/superpowers/specs/2026-12-09-standing-projects-design.md`

## Global constraints

- **Run tests from the worktree.** That's `/Users/aaronmachin/inout/.claude/worktrees/standing-projects`.
- **Don't touch A's live InOut.** Never run `make install` or `inout restart`, and never write to `~/.config/inout` or `~/.local/share/inout`.
- **Matching.** A project is matched by name, ignoring case and surrounding spaces, archived projects included. If two match, the oldest `Created` wins.
- **Archived.** An archived standing project is skipped and nothing is recreated.
- **Bad entries.** An entry that can't be used (empty name, unknown role, the `harness` role, or a `cwd` that isn't a folder) is logged with `log.Printf("server: standing project %q: %v", name, err)` and skipped. The other entries still run.
- **Defaults.** The default `role` is `standing`. The default `cwd` is `paths.ProjectDir(id)`. A leading `~` or `~/` in `cwd` is expanded to the home folder.
- **No forum tab.** No forum tab is opened for a standing project.
- **Launch only.** The check runs at launch, not on settings-changed.
- **Writing.** Comments and docs are in plain UK English with no em-dashes, in the repo's comment style: full sentences saying what a thing is.
- **Commits.** Commit messages use `feat(standing): ...`, `test(standing): ...` or `docs: ...`.

## Review focus

1. **A restart while tabs are still coming back.** A main agent in `pending` or `heldAside` counts as there, so there's no second main. Test: `TestEnsureMainCountsAPendingMain` (Task 3) and `TestRunStandingNoDuplicateAfterRestart` (Task 5).
2. **The General the harness made by hand, named "general"** (different case). It's reused, not duplicated. Test: `TestFindByNameIgnoresCase` (Task 1) and `TestEnsureStandingReusesExistingByName` (Task 4).
3. **A main agent tab closed by A.** It comes back on the next launch. Test: `TestRunStandingReopensClosedMain` (Task 5).
4. **A project whose `Main` field points at a tab that no longer exists.** The tabs decide, not the field. Test: `TestEnsureStandingStaleMainField` (Task 4).
5. **A typo in A's settings,** for example role "standng". It's skipped, and the next entry still runs. Test: `TestEnsureStandingSkipsBadEntry` (Task 4).

---

### Task 1: The setting and finding a project by name

**Files:**
- Modify: `internal/settings/settings.go`. Add the type and the field, and nil-default the field in `Load`.
- Modify: `internal/work/projects.go`. Add `FindByName`.
- Test: `internal/settings/settings_test.go`, `internal/work/projects_test.go`
- Modify: `README.md`, the settings table at :356-376. Add a row: `` | `standingProjects` | none (see Standing projects) | ``

**Interfaces:**
- Produces:
  ```go
  // settings
  type StandingProject struct {
      Name   string `json:"name"`
      Role   string `json:"role,omitempty"`
      Cwd    string `json:"cwd,omitempty"`
      Prompt string `json:"prompt,omitempty"`
  }
  // Settings gains: StandingProjects []StandingProject `json:"standingProjects"`
  // work
  func (s *Store) FindByName(name string) (Project, bool)
  ```

- [ ] **Step 1: Write the failing tests**
  - `TestLoadStandingProjects`: a file `{"standingProjects":[{"name":"InOut","cwd":"~/inout","prompt":"p"},{"name":"General"}]}` loads into two entries with those exact fields, with `Role` empty.
  - `TestLoadStandingProjectsDefault`: a missing file and a file `{"standingProjects":null}` both give a non-nil, empty slice.
  - `TestFindByNameIgnoresCase`:
    - Create "General" at t1, then "general" at t2. Both have the same slug, so the second gets id `general-2`.
    - `FindByName("  GENERAL ")` gives the t1 one.
    - `FindByName("nope")` gives false.
  - `TestFindByNameIncludesArchived`: create "InOut" and archive it. `FindByName("inout")` gives it, with `Archived == true`.

- [ ] **Step 2: Run them and check they fail**
  - Run: `go test -race ./internal/settings/ ./internal/work/ -run 'Standing|FindByName'`
  - Expected: they don't compile, because `StandingProjects` and `FindByName` are undefined.

- [ ] **Step 3: Implement**
  - Add the type and the field.
  - In `Load`: if `s.StandingProjects == nil`, set it to `[]StandingProject{}`. Do the same in `defaults()`.
  - Write `FindByName`. It compares with `strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(name))` over `s.list` under `s.mu`, and keeps the lowest `Created`. When two have the same `Created`, the earlier one in the list wins.

- [ ] **Step 4: Run them and check they pass**
  - Run the same command. Expected: PASS.

- [ ] **Step 5: Commit**
  - `feat(standing): standingProjects setting and finding a project by name`

### Task 2: The `standing` role

**Files:**
- Create: `internal/roles/builtin/standing.md`
- Modify: `internal/roles/builtin_test.go:29` and `internal/roles/roles_test.go:355`. Add `"standing"` to both lists of built-in role names.

**Interfaces:**
- Produces: a built-in role named `standing`, label `Standing`, installed by `roles.InstallBuiltins`.

- [ ] **Step 1: Write the failing test**
  - Add `"standing"` to both `want` lists, keeping each list's existing order style.

- [ ] **Step 2: Run it and check it fails**
  - Run: `go test -race ./internal/roles/`
  - Expected: FAIL, with `standing` missing.

- [ ] **Step 3: Write `standing.md`**
  - The frontmatter follows `builder.md`:
    ```
    ---
    name: standing
    description: The main agent of a standing project, one InOut keeps on every launch. Takes whatever A brings that belongs here, does small things itself and starts sessions under it for bigger ones.
    disallowedTools: Bash(git push:*)
    inout:
      label: Standing
    ---
    ```
  - The body covers each bullet in the spec's "The standing role" section, including the forum hand-off bullet:
    - Call the user A.
    - Plain UK English, no em-dashes.
    - Run `whoami` first.
    - `project_path` holds `notes.md`. Read it at the start, and keep it current with what's in flight.
    - Do small things yourself.
    - Start bigger ones with `start_session` (builder, writer or scout), so they land in this project.
    - Read forum posts to `main` from sessions whose work has outgrown their brief, and decide with A how to set the work up.
    - If one piece of work needs a plan, tell A it should be its own project.
    - Pushing, pull requests, deploys, tickets and messages wait for A's yes.
    - Questions go in the decisions pane when it's on.
  - Keep it under about 40 lines.

- [ ] **Step 4: Run it and check it passes**
  - Run: `go test -race ./internal/roles/`. Expected: PASS.

- [ ] **Step 5: Commit**
  - `feat(standing): built-in standing role`

### Task 3: Counting a project's main agent, restored or not

**Files:**
- Modify: `internal/server/harness.go`. Put `mainID` beside `harnessID` (:216), with the same shape.
- Test: `internal/server/standing_test.go` (new)

**Interfaces:**
- Produces: `func (ts *Tabs) mainID(project string) string`. This is the id of a tab with `ProjectID == project && Key == "main" && InBar()`, whether it's listed, in `pending` or in `heldAside`. It's `""` when there's none.

- [ ] **Step 1: Write the failing tests**
  - `TestMainIDListedTab`: open a tab with `Opening{Kind:"claude", Key:"main", Project:"p", Root:true}` using `harnessTabServer`. `ts.mainID("p")` is its id, and `ts.mainID("q")` is `""`.
  - `TestEnsureMainCountsAPendingMain`: put a `store.TabRecord{ID:"x", ProjectID:"p", Key:"main", Kind:"claude"}` straight into `ts.pending` under `ts.mu`. `ts.mainID("p") == "x"`. Do the same for `ts.heldAside`.

- [ ] **Step 2: Run them and check they fail**
  - Run: `go test -race ./internal/server/ -run 'MainID|PendingMain'`
  - Expected: they don't compile, because `mainID` is undefined.

- [ ] **Step 3: Implement `mainID`, mirroring `harnessID`**

- [ ] **Step 4: Run them and check they pass**

- [ ] **Step 5: Commit**
  - `feat(standing): count a project's main agent while tabs are restored`

### Task 4: Making sure each standing project exists with a main agent

**Files:**
- Create: `internal/server/standing.go`
- Test: `internal/server/standing_test.go`

**Interfaces:**
- Consumes:
  - `settings.StandingProject` and `work.Store.FindByName` (Task 1)
  - `ts.mainID` (Task 3)
  - `s.openSession`, `startableRole`, `s.work.Create`, `s.work.SetMain` and `s.mainMu` (existing)
- Produces:
  ```go
  // ensureStanding makes sure each of list exists with a main agent (see the spec's "What happens at launch").
  func (s *Server) ensureStanding(list []settings.StandingProject)
  // ensureMain opens p's main agent from e when p has none, and gives its tab id ("" when it already had one).
  func (s *Server) ensureMain(p work.Project, e settings.StandingProject) (string, error)
  // expandHome turns a leading "~" or "~/" into the home folder.
  func expandHome(path string) string
  ```

**What it does:**
- **`ensureStanding`:**
  - Returns at once when `s.work == nil`.
  - For each entry:
    - Trim the name. If it's empty, log it as a bad entry and go on to the next.
    - Check the role with `startableRole(roleOr(e.Role))` before creating anything, so a bad role never leaves an empty project behind.
    - Expand `cwd`. If it's set but isn't a folder, log it and go on.
    - Call `FindByName`. If the project is archived, go on to the next entry.
    - If there's no project, `s.work.Create(name, "", time.Now())`.
    - Then `ensureMain`.
- **`ensureMain`:**
  - Holds `s.mainMu`.
  - Returns `""` if `s.tabs.mainID(p.ID) != ""`.
  - Otherwise `s.openSession("", role, Opening{Cwd: cwd, Prompt: e.Prompt, Key: "main", Title: p.Name, Project: p.ID, Root: true, Unowned: true})`, then `s.work.SetMain(p.ID, id)`.

**Test setup:** each test uses `harnessTabServer`, then sets `srv.work` from `work.Open(paths.ProjectsFile())`.

- [ ] **Step 1: Write the failing tests**
  - `TestEnsureStandingCreatesMissing`:
    - The list is `{Name:"General", Prompt:"hello"}`.
    - Afterwards there's one project "General", and one tab with `ProjectID` = its id, `Key` "main" and `Role` "standing".
    - Its `Cwd` is `paths.ProjectDir(id)`.
    - The fake claude's argv file holds "hello".
    - The project's `Main` field is that tab's id.
  - `TestEnsureStandingGivesExistingProjectAMain`:
    - Pre-create "InOut" with `s.work.Create`.
    - The list is `{Name:"InOut", Cwd: tmpdir}`.
    - Afterwards there's still one project, and one main tab with `Cwd == tmpdir`.
  - `TestEnsureStandingReusesExistingByName`: pre-create "general". The list is `{Name:"General"}`. Afterwards `len(s.work.List()) == 1`, and its main tab is in the project with id "general".
  - `TestEnsureStandingLeavesArchived`: pre-create "General" and archive it. Afterwards there are no tabs and still one project, still archived.
  - `TestEnsureStandingTwiceOneMain`: call `ensureStanding` twice with the same list. There's exactly one main tab.
  - `TestEnsureStandingStaleMainField`: pre-create "InOut" and `SetMain` it to "gone". Afterwards a main tab exists, and `Main` is its id.
  - `TestEnsureStandingSkipsBadEntry`:
    - The list is `{Name:"A", Role:"nosuchrole"}`, `{Name:"B", Cwd:"/no/such/dir"}`, `{Name:" "}`, `{Name:"C", Role:"harness"}`, `{Name:"D"}`.
    - Afterwards only "D" exists as a project, with a main tab.
  - `TestExpandHome`: `expandHome("~")` is home. `"~/x"` is `home+"/x"`. `"/a"` stays `"/a"`. `"~x"` stays `"~x"`.

- [ ] **Step 2: Run them and check they fail**
  - Run: `go test -race ./internal/server/ -run 'EnsureStanding|ExpandHome'`
  - Expected: they don't compile.

- [ ] **Step 3: Implement `standing.go`** as described above. Write a short file comment saying what standing projects are.

- [ ] **Step 4: Run them and check they pass**

- [ ] **Step 5: Commit**
  - `feat(standing): make sure each standing project exists with a main agent`

### Task 5: Running it at launch

**Files:**
- Modify: `internal/server/server.go`. In `run` (:93-95), the harness goroutine becomes one goroutine that opens the harness, then the standing projects:
  ```go
  go func() {
      if harnessAtStart { srv.ensureHarness() }
      if standingAtStart { srv.ensureStanding(tabs.cfg().StandingProjects) }
  }()
  ```
  Add `var standingAtStart = true` beside `harnessAtStart`, with a comment.
- Modify: `internal/server/tabs_test.go` `TestMain`. Set `standingAtStart = false` beside `harnessAtStart = false`.
- Test: `internal/server/standing_test.go`

The goroutine runs after `srv.work = ws`, because it's placed where the harness goroutine is today.

- [ ] **Step 1: Write the failing tests.** Both follow `TestRunOpensTheHarness`: `setup`, `harnessAtStart = true`, `standingAtStart = true` (reset both in cleanup), `InstallBuiltins`, the fake claude on PATH.
  - They write `paths.Settings()`, but `runServer` passes `testSettings`, so add a test-only `runServerWith(t, dir, settings.Settings)`. Use it with `testSettings` plus `StandingProjects: [{Name:"General"}]`.
  - `TestRunStandingNoDuplicateAfterRestart`:
    - Run. Wait (`c.next`) for a tab list that holds the harness and a General main.
    - Restart (`TypeRestart`, `waitRun`, `runServerWith` again, `helloRestored`).
    - After 1s, there's exactly one General main tab, and `work.json` holds one General project.
  - `TestRunStandingReopensClosedMain`:
    - Run and wait for the General main.
    - Close it with `TypeClose`, the same way existing close tests do. Wait until it's gone from the list.
    - Restart. Wait for a General main tab again, with a different id.

- [ ] **Step 2: Run them and check they fail**
  - Run: `go test -race ./internal/server/ -run 'RunStanding'`
  - Expected: FAIL, waiting for the General main.

- [ ] **Step 3: Wire it in `run`** as above.

- [ ] **Step 4: Run them and check they pass.** Then run the whole package: `go test -race ./internal/server/`. Expected: PASS. Other tests are unaffected because `standingAtStart` is false in `TestMain`.

- [ ] **Step 5: Commit**
  - `feat(standing): open standing projects at launch`

### Task 6: The README and a check on a real launch

**Files:**
- Modify: `README.md`. Under `## Projects`, add `### Standing projects`, after `### The harness`. It's a short paragraph:
  - what the setting does
  - an example of A's two entries
  - the field table from the spec
  - closed comes back, archived stays
  - matching by name, ignoring case

- [ ] **Step 1: Write the section.** Then run `make test` and `make lint`. Expected: `ok` for every package, and no vet output.
- [ ] **Step 2: Real launch, isolated**
  - Build with `make build`.
  - Run a separate InOut in tmux with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to fresh folders under `/tmp`, `INOUT_SOCKET=` and `INOUT_TAB_ID=` cleared, `INOUT_BIN=$PWD/bin/inout`, and a fake `claude` first on PATH.
  - The settings file there has both entries. The InOut one has `cwd` set to the worktree.
  - Check, with `bin/inout tab list` (or the window captured with `tmux capture-pane`), that both projects have a main agent.
  - Shut it down and relaunch. Check there are no duplicates.
  - Archive General in that state's `work.json` with the server stopped, then relaunch. Check that General has no main.
  - Keep the captures as evidence.
- [ ] **Step 3: Commit**
  - `docs: standing projects in the README`
