# Projects and the harness, first version: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Projects you launch that hold their sessions as a tree, roles, the harness, the forum with wakes, and the screens for them, so A can run a piece of work like AB-616 without the planning-workstreams skill.

**Architecture:** Everything is in InOut's core (d42). The server gains a projects store, project and role fields on tab records, a forum store and a wake rule beside `mayTouch`. Roles are Claude Code agent files that InOut turns into a `claude` command line. The harness, main agents and workstreams are ordinary Claude tabs with extra `inout mcp` tools that the server checks against the caller's role. The app draws the tree: a scoped, nested tab bar, the home page, the harness drop-down and the top bar's left side.

**Tech Stack:** Go, Bubble Tea v2, Lip Gloss, `charmbracelet/x/vt`, the MCP Go SDK InOut already uses, `github.com/BurntSushi/toml` is not needed (role files are YAML frontmatter: use `gopkg.in/yaml.v3`, or parse the small frontmatter by hand if adding a dependency isn't wanted).

**Spec:** `docs/superpowers/specs/2026-12-04-projects-and-harness-design.md`. Read it first; this plan argues from it and doesn't repeat its reasons.

## Before starting

This builds on main **after** the plugins branches (`plugins`, `plugins-topbar`, `decisions-plugin`) and `linux` have merged. Check with `git log main --oneline | grep -c "top bar"` (at least 1) and `git branch --merged main | grep -E "plugins-topbar|linux"` (both listed). If they haven't merged, stop and tell A; don't build on a branch. Work in a worktree (`superpowers:using-git-worktrees`), branch `projects-harness`.

File and function names below are from `plugins-topbar` as of 4 December. If a merge has moved one, find it by name.

## Global Constraints

- Nothing runs against A's live InOut: every test and any trying by hand sets `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to a temporary folder.
- No test starts a real `claude`. Starting a role is tested through the command line InOut builds, with a fake `claude` in `internal/testprocs`.
- The JSON key `project` on saved tab records keeps meaning the git root, so a `tabs.json` from before this change loads unchanged.
- `mayTouch`'s typing rules (`send-tab`, `close-tab`, `update-tab`) don't change. Reading gains the same-project case (d43). The wake rule is a separate function beside it.
- The server never types into a tab that is `needs you`, that any window is showing, or more than once per post per session.
- Nothing in this work pushes, posts, deploys or sends anything off the machine.
- Keys: prefix then `h` home, `space` harness, `o` project picker, `f` forum; `m` in the tab bar moves a tab. All rebindable through the `keys` setting like every action.
- Writing in docs, role files and UI text: plain UK English, no em-dashes, A is "A", never a name.
- `make test` (`go test -race ./...`) and `make lint` pass after every task.

## Review Focus

1. **A `tabs.json` from before projects.** Every tab loads, groups become projects, nothing else moves, and `project` still means the repo. Test in Task 3.
2. **A tab whose parent closed or moved project.** It sits at its project's root rather than vanishing from the bar or crashing the tree. Test in Task 3 and Task 13.
3. **Two sessions posting at once.** Neither post is lost and ids stay unique. Test in Task 6.
4. **A wake into a tab A is looking at or about to type in.** Never happens; the post waits for the hook. Test in Task 7.
5. **The harness restarting while A is mid-conversation.** Freshness only applies when A opens it after the idle time, never while its drop-down is showing. Test in Task 11.

---

### Task 0: Spike: how far a role can limit a session

Not code. Answers what the spec's Roles section leaves to the spike.

**Files:**
- Create: `docs/superpowers/research/2026-12-XX-role-limits.md` (the day it's run)

- [ ] **Step 1:** In a scratch folder, write an agent file `scout.md` (tools `Read, Grep, Glob`, model `haiku`, a one-line prompt) and a `--settings` file turning off every plugin but one in `enabledPlugins`.
- [ ] **Step 2:** For each of these, start `claude` interactively, run `/context` and `/skills`, and record exactly what's listed: `--agents '<json>' --agent scout`; that plus `--settings <file>`; that plus `--disable-slash-commands`; the agent file with a `skills:` field naming two skills; `--mcp-config <file> --strict-mcp-config` (do claude.ai connectors still load?).
- [ ] **Step 3:** Quit one of them and `claude --resume <id>` without flags: is it still the agent, are the tools still limited? Then with the flags passed again.
- [ ] **Step 4:** Write the findings: each command, what `/context` showed, and the conclusion as the exact flags `internal/roles` should build, and what `inout.plugins` in a role file becomes (kept, renamed, or dropped). Commit.

```bash
git add docs/superpowers/research/
git commit -m "Research: how far a Claude Code start-up limits skills, plugins and MCP servers"
```

Task 5 builds the command line from this document. If no option limits skills, Task 5 drops `inout.plugins` and the tab popup's role line says "all skills".

---

### Task 1: The git root becomes "repo"

**Files:**
- Modify: `internal/store/store.go` (`TabRecord.Project` → `Repo`, JSON tag stays `project`)
- Modify: every use of `.Project` on tab records in `internal/server`, `internal/app`, `internal/protocol`, `internal/mcp` (rename only)
- Move: `internal/projects` → `internal/repos` (package rename; `Root`, colours)
- Modify: `internal/paths`: `ProjectsFile()` → `ReposFile()` returning `repos.json`; on start, rename an existing `projects.json` to `repos.json` if `repos.json` doesn't exist
- Test: `internal/store/store_test.go`, `internal/paths/paths_test.go`

**Interfaces:**
- Produces: `store.TabRecord.Repo string`, package `repos` with today's `projects` API, `paths.ReposFile() string`.

- [ ] **Step 1: Failing tests.** `TestLoadOldTabsKeepsRepo`: a `tabs.json` with `"project": "/x/repo"` loads with `Repo == "/x/repo"`, and saving writes `"project"` again. `TestReposFileMovesOldProjectsFile`: an existing `projects.json` with a colour is read back through `ReposFile()` and the old file is gone.
- [ ] **Step 2:** Run `go test ./internal/store/ ./internal/paths/`; expect compile failures.
- [ ] **Step 3:** Rename. UI strings that said "project" for the git root say "repo" (the tab popup, `list_tabs` and `whoami` field names stay `project` in JSON until Task 9 replaces them).
- [ ] **Step 4:** `make test && make lint` pass.
- [ ] **Step 5:** Commit: `refactor: Call a tab's git root its repo, so project can mean a piece of work`.

---

### Task 2: The projects store

**Files:**
- Create: `internal/work/projects.go`, `internal/work/projects_test.go`
- Modify: `internal/paths`: `Projects()` (the folder, `<state>/projects`), `ProjectsFile()` (`<state>/projects.json`, the new meaning), `ProjectDir(id string) string`

**Interfaces:**
- Produces:
  ```go
  type Project struct {
      ID       string `json:"id"`       // slug of Name
      Name     string `json:"name"`
      Created  int64  `json:"created"`  // unix seconds
      Main     string `json:"main,omitempty"`   // main agent's tab id
      Ticket   string `json:"ticket,omitempty"`
      Archived bool   `json:"archived,omitempty"`
  }
  type Store struct{ /* path, mutex, list */ }
  func Open(path string) (*Store, error)
  func (s *Store) Create(name, ticket string, now time.Time) (Project, error) // makes ProjectDir(id) and briefs/
  func (s *Store) Get(id string) (Project, bool)
  func (s *Store) List() []Project          // creation order, archived last
  func (s *Store) SetMain(id, tab string) error
  func (s *Store) Archive(id string) error
  func Slug(name string) string
  ```

- [ ] **Step 1: Failing tests.** `TestSlug`: `"AB-616"` → `"ab-616"`, `"Dev Env"` → `"dev-env"`, `"  Fix: the bar!  "` → `"fix-the-bar"`. `TestCreateMakesFolder`: `Create("AB-616","AB-616",t)` makes `projects/ab-616/briefs/` and lists it. `TestCreateSameNameGetsSuffix`: a second `"AB-616"` gets id `ab-616-2`. `TestStoreSurvivesReopen`: create, `SetMain`, `Archive`, reopen, same values. `TestListArchivedLast`.
- [ ] **Step 2:** Run `go test ./internal/work/`; expect FAIL.
- [ ] **Step 3:** Implement. Save with `store.WriteFile` (write, flush, rename).
- [ ] **Step 4:** Tests pass.
- [ ] **Step 5:** Commit: `feat(work): A store of projects, each with its own folder`.

---

### Task 3: Membership, the tree and the upgrade from groups

**Files:**
- Modify: `internal/store/store.go`: `ProjectID string json:"projectId,omitempty"`, `Role string json:"role,omitempty"`, `Key string json:"key,omitempty"`, `Title string json:"title,omitempty"`
- Modify: `internal/server/tabs.go`: new tabs inherit `ProjectID` from the tab they're opened from (or opened under); `MoveToProject`
- Create: `internal/server/upgrade.go`: groups to projects, run once at server start
- Modify: `internal/server/server.go`: open the `work.Store`, run the upgrade
- Test: `internal/server/tabs_test.go`, `internal/server/upgrade_test.go`

**Interfaces:**
- Consumes: `work.Store` (Task 2).
- Produces:
  ```go
  func (t *Tabs) MoveToProject(id, project string) []string // moves id and every tab under it; returns the ids moved
  func treeOrder(list []store.TabRecord, project string) []store.TabRecord // the project's bar tabs in tree order: main agent first, then children depth-first in Order; orphans at the root
  func upgradeGroups(tabs []store.TabRecord, ws *work.Store, now time.Time) ([]store.TabRecord, error)
  ```
  A marker file `<state>/projects.upgraded` stops the upgrade running twice.

- [ ] **Step 1: Failing tests.**
  - `TestNewTabJoinsOpenersProject`: a tab opened from a tab in `ab-616` has `ProjectID "ab-616"`; one opened from a top-level tab has `""`.
  - `TestMoveToProjectTakesSubtree`: moving a session with two children and a grandchild moves all four; a sibling stays.
  - `TestTreeOrder`: main agent, then `1B1` with its shell under it, then `1C1`, by `Order`.
  - `TestTreeOrderOrphanAtRoot` (Review Focus 2): a tab whose `Parent` is closed or in another project sits at the root after the main agent.
  - `TestUpgradeGroupsToProjects` (Review Focus 1): a `tabs.json` with two tabs in group `"InOut"` and three without becomes a project `inout` holding those two (group cleared), the rest at the top level, `Repo` untouched; running it again changes nothing.
- [ ] **Step 2:** Run `go test ./internal/server/ -run 'Project|Tree|Upgrade'`; expect FAIL.
- [ ] **Step 3:** Implement. `Group` stays on the record as a label inside a project.
- [ ] **Step 4:** Tests pass; `make test`.
- [ ] **Step 5:** Commit: `feat(server): Tabs belong to a project, and groups become projects once`.

---

### Task 4: Reading follows the project as well as the repo

**Files:**
- Modify: `internal/server/scope.go`: `mayTouch`'s `read-tab` case; new `canRead(caller, target store.TabRecord, mainOf func(project string) string) error`
- Test: `internal/server/scope_test.go`

**Interfaces:**
- Produces: `read-tab` allows: same repo (as today); same project (d43); caller's role is `harness` (any tab); caller is its project's main agent (any tab in that project). Refusal reasons unchanged, plus `errOtherProjectAndRepo = "is in another project and repo"`.

- [ ] **Step 1: Failing table test** `TestMayTouchReadByProject` with rows: same repo other project → ok; same project other repo → ok; neither → `is in another project and repo`; harness → ok for anything; main agent of `ab-616` reading a `ab-616` tab in another repo → ok; top-level tab, other repo → refused. Existing `send-tab`/`close-tab`/`update-tab` rows unchanged and still passing.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(server): A session can read tabs in its project as well as its repo`.

---

### Task 5: Roles

**Files:**
- Create: `internal/roles/roles.go`, `internal/roles/roles_test.go`, `internal/roles/builtin/*.md` (embedded; content is Task 20)
- Modify: `internal/paths`: `Roles()` → `<config>/roles`
- Modify: `internal/server/restore.go` and `internal/server/reload.go`: a tab with `Role` set is resumed with the role's flags passed again
- Modify: `internal/testprocs`: a fake `claude` that writes its argv to a file named in its environment

**Interfaces:**
- Consumes: Task 0's findings for the exact flags.
- Produces:
  ```go
  type Role struct {
      Name, Description, Model string
      Tools, DisallowedTools  []string
      MCP     []string // inout.mcp
      Plugins []string // inout.plugins, if Task 0 keeps it
      Label   string   // inout.label
      Prompt  string   // the body
      Path    string
  }
  func Load(dir, name string) (Role, error)
  func List(dir string) ([]Role, error)
  func Write(dir, name, content string) (Role, error) // validates by parsing before saving; refuses a name that exists
  func InstallBuiltins(dir string) error               // copies any builtin not already there; never overwrites
  func (r Role) Argv(resume string) []string           // ["claude", "--agents", json, "--agent", name, ...] plus "--resume", id when resume != ""
  func (r Role) Describe() string                      // "Writer: Opus, tools Read Grep Glob WebFetch Write, MCP: Slack, Jira"
  ```

- [ ] **Step 1: Failing tests.** `TestLoadRole` on a fixture writer role checks every field. `TestArgvForAgent`: `Argv("")` starts `claude --agents` with JSON whose `writer.prompt` is the body and `writer.tools` the list, then `--agent writer`, then the MCP flags from Task 0. `TestArgvResume` appends `--resume abc`. `TestWriteRefusesBadFrontmatter`, `TestWriteRefusesExisting`. `TestInstallBuiltinsNeverOverwrites`: an edited `planner.md` stays edited. `TestRestoreRepassesRole` in `internal/server/restore_test.go`: a saved Claude tab with `Role: "builder"` and a session id comes back with `Role.Argv(id)` (checked through the fake `claude`'s recorded argv).
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement. `InstallBuiltins` runs at server start.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(roles): Start a Claude as a role, and keep the role through restore and reload`.

---

### Task 6: The forum store

**Files:**
- Create: `internal/work/forum.go`, `internal/work/forum_test.go`

**Interfaces:**
- Produces:
  ```go
  type From struct{ Tab, Key, Title string } // A's own posts: Key "A"
  type Post struct {
      ID      string   `json:"id"`      // "p1", "p2", ... per project
      At      int64    `json:"at"`
      From    From     `json:"from"`
      Kind    string   `json:"kind"`    // decision contract status question challenge note
      Text    string   `json:"text"`
      Affects []string `json:"affects,omitempty"` // "1B", "1B1", "main", "all"
      ReplyTo string   `json:"replyTo,omitempty"`
  }
  type Forum struct{ /* path, mutex, next id */ }
  func OpenForum(projectDir string) (*Forum, error)
  func (f *Forum) Post(p Post, now time.Time) (Post, error) // assigns ID and At; refuses unknown kind
  func (f *Forum) Read(since string, affecting string) ([]Post, error)
  func Names(affects []string, key string, newestOnWorkstream bool) bool
  ```
  `Names`: `"1B"` names `"1B2"` only when it's the newest open session on `1B` (the caller passes that); `"1B1"` names only `"1B1"`; `"main"` names the main agent (key `main`); `"all"` returns false (it wakes nobody; the hook delivers it).

- [ ] **Step 1: Failing tests.** `TestPostAssignsIDs`; `TestPostRefusesUnknownKind`; `TestReadSinceAndAffecting`; `TestConcurrentPostsKeepEveryPost` (Review Focus 3): 50 goroutines post, `Read("", "")` has 50 posts with 50 distinct ids, and the file has 50 lines; `TestForumSurvivesReopen` continues ids from the file; `TestNames` with the cases above.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement: append one line with `O_APPEND` under the mutex, flush.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(work): A forum per project, appended a post per line`.

---

### Task 7: Waking a stopped session

**Files:**
- Modify: `internal/server/scope.go`: `mayWake`
- Create: `internal/server/forum.go`: posting through the server, waking, the delivered-posts record
- Test: `internal/server/scope_test.go`, `internal/server/forum_test.go`

**Interfaces:**
- Consumes: `work.Forum`, `work.Names` (Task 6); `typeInto` (exists, `calls.go`).
- Produces:
  ```go
  func mayWake(target store.TabRecord, post work.Post, project string, shown bool, woken bool) error
  func (s *Server) postToForum(project string, p work.Post) (work.Post, error) // appends, then wakes
  func (s *Server) pendingPosts(tab string) []work.Post // posts naming this tab (or "all") not yet delivered to it; marks them delivered
  func wakeText(p work.Post) string // "New forum post for you from 1C1 Session policy, contract: <first line>. Read it with forum_read p17 and carry on."
  ```
  Delivered and woken marks are kept per tab in memory and in `<project dir>/delivered.json`, so a restart doesn't deliver twice.

- [ ] **Step 1: Failing tests.** `TestMayWake` table: done, named, same project, not shown, not woken → ok; `needs_you` → refused; working → refused; shown in a window → refused (Review Focus 4); already woken for this post → refused; other project → refused; a shell tab → refused. `TestPostWakesDoneSession`: posting `affects ["1B"]` types `wakeText` into the done `1B1` tab once and appends a `note` post "woke 1B1" from InOut. `TestPostWaitsForShownTab`: with a window showing `1B1`, nothing is typed and `pendingPosts("1B1")` returns the post. `TestAllWakesNobody`. `TestStatusToMainWakesMainAgent`.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement. Which tabs a window is showing comes from the clients the server already tracks.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(server): A forum post wakes a stopped session it names, never one A is looking at`.

---

### Task 8: `inout hook` delivers forum posts

**Files:**
- Modify: `internal/cli/hook.go`: on `UserPromptSubmit` and `PostToolUse`, ask the server for `forum-pending` and print it as `additionalContext`
- Modify: `internal/server/calls.go`: `forum-pending` call
- Test: `internal/cli/hook_test.go`

**Interfaces:**
- Consumes: `pendingPosts` (Task 7).
- Produces: hook output `{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"New in the AB-616 forum:\n- 1C1 Session policy, contract (p17): ..."}}`. A post over 40 lines is cut to its first 40 with "(cut: forum_read p17 for the rest)". The call waits at most 300 ms; past that, or with no server, the hook prints nothing and exits 0.

- [ ] **Step 1: Failing tests.** `TestHookDeliversPendingPosts`; `TestHookCutsLongPost`; `TestHookSilentWhenServerSlow` (a fake server that doesn't answer: the hook returns within 500 ms with no output); `TestHookNothingOutsideProject`.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(hook): New forum posts reach a working Claude at its next prompt or tool call`.

---

### Task 9: Everyone's new tools in `inout mcp`

**Files:**
- Modify: `internal/mcp/server.go`, `internal/mcp/instructions.go`
- Modify: `internal/server/calls.go`: `start-session`, `forum-post`, `forum-read`, `project-path`; `whoami` and `list` gain fields
- Test: `internal/mcp/server_test.go`, `internal/server/calls_test.go`

**Interfaces:**
- Consumes: Tasks 2-7.
- Produces (MCP tool → server call):
  - `start_session` → `start-session` `{role, prompt, key, title, cwd, worktree}` → `{id}`. Opens a Claude tab with `Role.Argv("")` and `prompt` as its first prompt, `Parent` = caller, `ProjectID` = caller's, `OpenedBy` = caller (so `send_to_tab` and `close_tab` work on it), name `<key> <title>` (or the role's label if no key). `worktree: "<branch>"` runs `git worktree add <repo>-<branch> -b <branch>` from the caller's repo and uses that folder; git's error is the call's error.
  - `forum_post` → `forum-post` `{kind, text, affects, replyTo}`; `forum_read` → `forum-read` `{since, affecting}`; both refused at the top level ("this tab isn't in a project").
  - `project_path` → `project-path` → the folder.
  - `whoami` gains `project`, `projectName`, `role`, `key`, `title`, `main` (the main agent's id), and `repo` (what `project` meant before).
  - `list_tabs` lists the caller's project, or the top level, with the same new fields.
- Instructions gain a short section: you're in a project (or the top level); start sessions under you with `start_session`; post decisions, contracts, status, questions and challenges to the forum as they happen; when your workstream is done post `status` with `affects ["main"]`.

- [ ] **Step 1: Failing tests.** `TestStartSessionUnderCaller` (fake `claude` argv has the role's flags; record has Parent, ProjectID, Role, Key, Title, OpenedBy); `TestStartSessionWorktree` (a temp repo gets the worktree); `TestForumToolsRefusedAtTopLevel`; `TestWhoamiHasProjectAndRole`; `TestListTabsScopedToProject`.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(mcp): Start sessions under you in a role, and post and read the project's forum`.

---

### Task 10: The harness's and main agents' tools

**Files:**
- Modify: `internal/mcp/server.go`; `internal/server/calls.go` (or a new `internal/server/harnesscalls.go` if `calls.go` passes ~400 lines)
- Test: `internal/server/harnesscalls_test.go`

**Interfaces:**
- Consumes: Tasks 2, 3, 5, 9.
- Produces (refused with "only the harness can ..." / "only this project's main agent can ..." for anyone else):
  - `projects_list` (harness): each project's id, name, ticket, main agent, session count, waiting count, archived.
  - `project_status` (harness; main agent for its own): the tree in `treeOrder`, each with key, title, role, state, idle seconds, and the decisions session record's now line when `~/.claude/decisions/<repo dir>/sessions/<session id>.json` (or wherever the decisions plugin keeps it after its redesign; read through one function, `sessionNow(sessionID string) string`, so it's one place to change) has one.
  - `project_create` (harness) `{name, ticket, shape, role, prompt, cwd}`: `shape "planned"` starts a main agent in `planner` with key `main`; `shape "single"` starts one session in `role` with key `main`. Sets `Project.Main`. Returns the project id and tab id.
  - `move_tab` (harness) `{id, project}`, `""` for the top level.
  - `roles_list`, `role_write` `{name, content}` (harness).
  - `project_grow` (the session of a one-session project, after A said yes on its tab) `{brief}`: starts a main agent in `planner` with key `main` above it, makes the caller its child with key `0`, sets `Project.Main`, and returns the new tab id.
  - `harness_history` (harness) `{query}`: plain text search of the harness folder's earlier transcripts under `~/.claude/projects/<encoded harness folder>/`, returning matching lines with the date of the conversation, at most 30.

- [ ] **Step 1: Failing tests.** One test per tool's happy path, and `TestHarnessToolsRefusedForOthers` (a builder calling `project_create`, a main agent calling `project_status` on another project), and `TestProjectGrowPutsPlannerAbove`.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(mcp): The harness makes projects, moves tabs, writes roles and reads every project's tree`.

---

### Task 11: The harness tab and its freshness

**Files:**
- Create: `internal/server/harness.go`, `internal/server/harness_test.go`
- Modify: `internal/settings`: `harness.freshAfterMinutes` (default 30)
- Modify: `internal/paths`: `Harness()` → `<state>/harness`

**Interfaces:**
- Produces:
  ```go
  func (s *Server) ensureHarness() string // the harness tab's id, opening it at the top of the top level in role "harness" in Harness() if it isn't open
  func (s *Server) openHarness(window string, now time.Time) string // called when A opens the drop-down; starts a fresh Claude in the tab if idle past the setting or not running; returns the tab id
  ```
  Fresh means: end the tab's program (as reload does) and start `Role.Argv("")` again in the same tab, with first prompt "Read memory.md in this folder, then wait for A." Idle is measured from the tab's last Claude activity or the last time a window showed it, whichever is later.

- [ ] **Step 1: Failing tests.** `TestEnsureHarnessOnce`; `TestOpenHarnessFreshAfterIdle` (31 minutes idle → new program, argv from the role); `TestOpenHarnessKeepsRecent` (10 minutes → same program); `TestNoFreshWhileShown` (Review Focus 5: a window showing the drop-down at 31 minutes since Claude's last activity → not restarted, because showing counts as activity).
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Pass.
- [ ] **Step 5:** Commit: `feat(server): The harness tab, started fresh when A comes back to it`.

---

### Task 12: The tree on the wire

**Files:**
- Modify: `internal/protocol`: `TabInfo` gains `ProjectID`, `Role`, `RoleLabel`, `Key`, `Title`, `Depth`; a `Projects []ProjectInfo` field on the tabs message; window messages `project` (A switched project), `move-tab`, `new-project`, `archive-project`, `harness` (open the drop-down)
- Modify: `internal/server/client.go`: each window has a current project (`""` top level); the tab list it gets is the full tree, and its next/previous/go-to-number act within its current project in `treeOrder`; going to a tab in another project switches the window's project
- Test: `internal/server/server_test.go`, `internal/protocol` tests

**Interfaces:**
- Produces: `type ProjectInfo struct{ ID, Name, Ticket, Main string; Archived bool; Waiting int }`.

- [ ] **Step 1: Failing tests.** `TestNextTabStaysInProject`; `TestGotoOtherProjectSwitchesWindow`; `TestGoToNeedsYouCrossesProjects`; `TestTabsMessageHasProjectsAndDepth`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat(server): Each window is in a project, and next and previous stay in it`.

---

### Task 13: The tab bar shows the tree of where A is

**Files:**
- Modify: `internal/app/tabbar.go`, `internal/app/rail.go`, `internal/app/appstate.go` (folds per window, saved in `app.json`)
- Test: `internal/app/tabbar_test.go` with golden files in `internal/app/testdata/`

**Interfaces:**
- Consumes: `TabInfo.Depth`, `ProjectInfo` (Task 12).
- Produces: the bar draws a heading row with the project's name (or "Top level"), then its tabs indented two columns per depth, the forum tab pinned first under the heading once it exists, the role label muted at the right of a session's first row, and the role's `Describe()` line in the tab popup where the stage 3 popup exists. `za` (vim) or `-`/`+` fold the highlighted node; a click on the fold arrow does too.

- [ ] **Step 1: Failing golden tests.** `TestTabBarProjectTree` (AB-616 with main, 1B1 and its shell, 1C1), `TestTabBarTopLevel` (harness first), `TestTabBarFolded`, `TestTabBarOrphanAtRoot` (Review Focus 2), `TestRailShowsTree`. Compare against the mockup's tab bar board option C.
- [ ] **Step 2-4:** Run, implement, pass (`go test ./internal/app/ -update` only after checking the picture by eye).
- [ ] **Step 5:** Commit: `feat(app): The tab bar is the tree of the project you're in`.

---

### Task 14: The top bar says where A is

**Files:**
- Modify: `internal/app/topbar.go`, `internal/app/strip.go`
- Test: `internal/app/topbar_test.go`

- [ ] **Step 1: Failing tests.** `TestTopBarBreadcrumb`: in AB-616 on `1B1 Expired sign-in` the left reads `◆ AB-616 › 1B1 Expired sign-in` and the right keeps its counts then `␣ ask the harness` (shown as the real prefix, e.g. `^b ␣ harness`). `TestTopBarNarrowCutsBreadcrumbFirst`. `TestBreadcrumbInStripWhenTopBarOff`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat(app): The top bar shows the project and tab you're in, and the harness's key`.

---

### Task 15: The harness drop-down

**Files:**
- Create: `internal/app/harness.go`, `internal/app/harness_test.go`
- Modify: `internal/keys/keys.go`: `Harness` action, prefix `space`, in a new "Projects" group of the key popup with `Home`, `ProjectPicker`, `Forum`

**Interfaces:**
- Consumes: the `harness` window message (Task 12), `openHarness` (Task 11).
- Produces: prefix then `space` sends `harness`, shows the harness tab centred from the top, 80% wide and 60% high, nothing dimmed, keys to the harness while it shows. Prefix then `space` again, or `esc` `esc` within 400 ms, hides it. Like the floating terminal, prefix then any direct key still works while it shows.

- [ ] **Step 1: Failing tests.** `TestHarnessDropsDown`, `TestHarnessKeysGoToHarness`, `TestDoubleEscHides`, `TestSingleEscGoesToClaude`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat(app): Prefix then space drops the harness down over any tab`.

---

### Task 16: The home page

**Files:**
- Create: `internal/app/home.go`, `internal/app/home_test.go` (goldens)
- Modify: `internal/keys/keys.go`: `Home`, prefix `h`; `internal/app/model.go`: a new window shows home when nothing needs A

**Interfaces:**
- Consumes: Task 12's messages.
- Produces: one tree of the top level, then every project, archived folded at the bottom; the right side shows the highlighted row's details (a project: ticket, main agent's now line, waiting count, last three forum posts; a session: role description, state, last action, idle time). Keys: arrows and `j`/`k`, `enter` go, `l`/`h` unfold/fold, `n` new project (asks a name, sends `new-project`, which the server makes with a planner main agent), `m` move (project picker), `a` archive (asks y/n in the usual popup; the server closes the project's tabs, asking about running programs as closing does today, and sets `Archived`), `/` search, `esc` back to the tab A came from.

- [ ] **Step 1: Failing tests.** `TestHomeTreeGolden`, `TestHomeEnterSwitchesProject`, `TestHomeNewProjectSendsMessage`, `TestHomeArchiveAsksFirst`, `TestNewWindowOpensHomeUnlessNeeded`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat(app): A home page with every project and session as one tree`.

---

### Task 17: Switching project and moving tabs

**Files:**
- Create: `internal/app/projectpicker.go`, test beside it
- Modify: `internal/keys/keys.go`: `ProjectPicker` (prefix `o`), `MoveTab` (`m` in the tab bar and home page)

- [ ] **Step 1: Failing tests.** `TestPickerListsProjectsAndTopLevel`, `TestPickerSwitches`, `TestMoveTabSendsMoveMessage` (with its subtree, per Task 3), `TestDragTabOntoProjectOnHome`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat(app): Switch project with prefix then o, and move a tab with m`.

---

### Task 18: The forum tab

**Files:**
- Create: `internal/forumview/` (a Bubble Tea program), `cmd/inout` gains `inout forum <project id>`
- Modify: `internal/server`: the forum tab is a holder-backed tab running `inout forum <id>`, kind `forum`, pinned, opened on the first post or with the main agent, never more than one per project; `internal/keys`: `Forum` (prefix `f`)

**Interfaces:**
- Consumes: `forum-read` and `forum-post` through `INOUT_SOCKET`, as the A side (`From.Key "A"`).
- Produces: posts newest last, each `kind · from · affects` on its first line then the text; a line at the bottom to write in (`i` or just typing, `enter` posts as a `note`, `tab` cycles the kind, `@1B` in the text adds to `affects`). It follows new posts while at the bottom. Theme colours from the environment, as plugin panels get them.

- [ ] **Step 1: Failing tests.** `TestForumViewGolden`, `TestForumViewPostsAsA`, `TestForumMentionAddsAffects`, `TestOneForumTabPerProject`, `TestPrefixFFromAnywhereInProject`.
- [ ] **Step 2-4:** Run, implement, pass.
- [ ] **Step 5:** Commit: `feat: A forum tab per project, where A reads and posts too`.

---

### Task 19: Plugins see the project

**Files:**
- Modify: the plugin host's tab record (`internal/plugin`, `listedTab` in `internal/server/calls.go`), `docs/plugins.md`
- Test: the plugin host's tab record test

- [ ] **Step 1: Failing test.** `TestPluginTabRecordHasProject`: `tabs/list` gives `project` (the InOut project id), `repo`, `role`, `key`.
- [ ] **Step 2-4:** Run, implement, pass. Note in `docs/plugins.md` that `project` now means the InOut project and `repo` the git root, as an addition at API level 1. Append a line to `.superpowers/coordination/projects-harness-to-decisions-plugin.md` under Replies saying it's there.
- [ ] **Step 5:** Commit: `feat(plugin): Plugins see each tab's project, repo and role`.

---

### Task 20: The built-in roles

**Files:**
- Create: `internal/roles/builtin/harness.md`, `planner.md`, `builder.md`, `reviewer.md`, `scout.md`, `writer.md`
- Test: `internal/roles/builtin_test.go`

Content, not code. Each in the agent-file format from Task 5 with the flags Task 0 settled.

- `harness`: reads `memory.md` first; adds to it after each turn (what A asked, what it did, what to keep an eye on), keeping it under ~200 lines by folding old days; answers from tools, never from memory alone; sizes work and starts it with `project_create` (d30), saying what it did in one line; records each such choice with `decisions_add` `section: claudes-call`; writes a role when none fits (d35); never pushes, posts or sends anything itself.
- `planner`: the planning-workstreams skill's rules (0.7.1, `~/.claude/plugins/cache/claude-skills/workstream-planning/0.7.1/skills/planning-workstreams/SKILL.md`), rewritten for InOut: the project folder replaces `.superpowers/<slug>/` (file names from the spec), briefs replace prompts, the forum replaces `log.md` with the same kinds and `affects`, `start_session` replaces `claude -n`, and a workstream's last step is posting `status` to `main`. Keeps the skill's questions, sizing, dependency grid, phases, merge order and review passes. Drops the shared-folder `.gitignore` advice.
- `builder`, `reviewer`, `scout`, `writer`: short. Builder uses superpowers' brainstorming, writing-plans, TDD and verification; reviewer is read-only (`disallowedTools` edits and `git push`); scout is read-only and quick (`haiku`); writer follows A's voice and has no code tools.

- [ ] **Step 1: Failing test.** `TestBuiltinRolesLoad`: every file parses, names match filenames, `reviewer` and `scout` can't edit, `writer` has no `Bash`.
- [ ] **Step 2-4:** Write them; pass.
- [ ] **Step 5:** Have a fresh subagent read `planner.md` cold beside the skill and list anything the skill does that the role lost; fix what it finds. Commit: `feat(roles): The harness, planner, builder, reviewer, scout and writer roles`.

---

### Task 21: README and roadmap

**Files:**
- Modify: `README.md` (projects, the harness, roles, the forum, the new keys and settings, `repos.json`), `docs/roadmap.md` (as the spec's "Changes to the roadmap" says, with the second version and later items listed under "Projects and the harness" in d40's order)

- [ ] **Step 1:** Write them.
- [ ] **Step 2:** `go test ./... -run Readme` (the help golden reads the README) passes after updating goldens by eye.
- [ ] **Step 3:** Commit: `docs: Projects, the harness, roles and the forum`.

---

### Task 22: SD-style run end to end

**Files:**
- Create: `internal/server/projects_e2e_test.go`

- [ ] **Step 1: Test** `TestPlannedProjectEndToEnd` with the fake `claude`: the harness calls `project_create` (planned) → a main agent tab with the planner's argv; the main agent calls `start_session` twice (`1B`, `1C`) → two tabs under it; `1C1` posts a contract affecting `1B` while `1B1` is done and not shown → `1B1` gets the wake text once; `1B1` posts `status` to `main` → the main agent (done) is woken; `project_status` shows the tree with states. Then a top-level zsh opened by A stays at the top level.
- [ ] **Step 2:** Run; pass.
- [ ] **Step 3:** By hand, in a sandbox (`INOUT_CONFIG_DIR`/`INOUT_STATE_DIR` set to a temp folder, `make build`, `bin/inout`): open the harness, ask it to make a one-session project and a planned one, check the bar, home page, top bar and forum against the mockups. Write what you saw in the PR description, with anything that didn't match.
- [ ] **Step 4:** Commit: `test: A planned project from the harness to woken workstreams`.

Then a fresh subagent reviews the whole branch against the spec (gaps, not style), and the branch goes to A. Don't push: A pushes.

## Order and what can run at the same time

| Group | Tasks | Needs |
| --- | --- | --- |
| 1 | 0, 1, 2 | Nothing (0 is research, can run beside 1 and 2) |
| 2 | 3, 4, 6 | 1, 2 |
| 3 | 5, 7 | 0 (for 5), 6 (for 7) |
| 4 | 8, 9, 11 | 5, 7 |
| 5 | 10, 12, 19, 20 | 9 (10), 3 (12), 3 (19), 5 (20) |
| 6 | 13, 14, 15, 16, 17, 18 | 12 (all), 11 (15), 9 (18) |
| 7 | 21, 22 | everything |

## After this plan

The second version (the threshold with d38's steps, Claude's calls since you last looked, decisions as notification rows, the pane on every session's decisions) gets its own spec with the decisions plugin's session once its redesign has landed, then improve prompt, then catch me up after stage 4 (d40's condition: these keep getting built).
