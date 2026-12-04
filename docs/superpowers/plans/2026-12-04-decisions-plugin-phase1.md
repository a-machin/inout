# Decisions plugin, first build: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The InOut-wide decisions plugin (design approved as d55): every session's decisions in one place, notification rows and the top bar, A's four-step threshold, Claude's calls with agree or overrule, and `decisions_calls`, with answers reaching Claude only through `inout hook`.

**Architecture:** Two halves. The InOut host (this repository, branch `decisions-plugin`) gains a per-tab delivery queue that `inout hook` empties into Claude Code's hook output, plugin instructions for Claude, `source` on `claude/sessionStart`, and panels that run once per window. The plugin is a Go program in its own repository with three modes: `serve` (store, tools, threshold, delivery, badges, toasts, top bar), `pane` (a Bubble Tea panel, one per window) and `hook` (its own Claude Code hooks), talking over a Unix socket, built on the same pattern as the tally example plugin.

**Tech Stack:** Go 1.26, the plugin host's JSON-RPC 2.0 over stdio, Bubble Tea v2 and Lip Gloss v2 (as tally uses), the mod's JSON store format.

**Spec:** `docs/superpowers/specs/2026-12-04-decisions-plugin-design.md` (and the plugin system it builds on, `docs/plugins.md` on main). Read both before starting.

## Global Constraints

- Tests never touch A's live InOut: set `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blank `INOUT_SOCKET` and `INOUT_TAB_ID`. No `make install`, no `inout restart`.
- Host work happens in the worktree `~/inout-decisions` on branch `decisions-plugin`, rebased onto `plugins` as it moves and onto `main` once `plugins` lands. Never touch `~/inout-plugins` (another session builds there).
- The plugin lives at `~/inout-term-plugin-agent-decisions`, a new repository with remote `origin` = `git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`. Module path `github.com/AaronMachin/inout-term-plugin-agent-decisions`. Never push; A pushes.
- Commit after every task. Commit messages end with the `Co-Authored-By` line from the session's attribution rule.
- `inout hook` must never hold Claude up: it keeps its one-second limit (`hookWait`), never waits on a plugin, and prints nothing but valid hook JSON.
- The plugin never types into a tab (`tab/send` is not used; its manifest doesn't ask for `tabs.input`).
- The store format is the mod's (`~/claude-decisions/hooks/store.ts`): fields may be added, none renamed, removed or retyped. A file the plugin writes must load in the mod unchanged, and the other way round.
- Plugin direct keys need ctrl, alt or cmd and can't be `ctrl+c` (d561). Toasts, flags and popups share 10 at once then 5 a second per plugin.
- Plugin id `decisions`. Tools are named exactly as the mod's (`decisions_add` and so on) and reach Claude as `mcp__inout__decisions_add`.
- Text Claude or A reads follows A's writing rules: UK English, no em-dashes, plain words.

## Review Focus

- **Two Claude sessions in one repository at once.** Both add decisions at the same moment; numbers must not clash and neither file may be lost. Pinned by the store task's concurrent-add test.
- **A tab closes, or its Claude `/clear`s, with answers queued.** They must go back to ready, never vanish and never reach the next session. Pinned in Tasks 1 and 9.
- **InOut restarts on a new build while answers wait for A's next message.** The plugin must queue them again on start (`heldFor`). Pinned in Task 9.
- **A Claude in a floating terminal.** Its hooks arrive with the float's tab id; deliveries are kept against the bar tab, as plugins know a float by its tab. Pinned in Task 2.
- **Two projects on different steps.** A decision is judged against its own tab's project, never another's; a decision from a tab with no project uses the default step. Pinned in Tasks 8 and 9.
- **Very long answers or a stuck plugin.** A queue past its cap refuses with an error rather than growing without end; a hook still answers within its second when the plugin is stopped. Pinned in Tasks 1 and 2.

---

## Part A: the host (this repository)

### Task 1: The delivery queue and `claude/deliver`

**Files:**
- Create: `internal/server/deliver.go`, `internal/server/deliver_test.go`
- Modify: `internal/plugin/permissions.go` (add `"claude/deliver": "claude.deliver"`), `internal/plugin/manifest.go:127` (add `"claude.deliver"` to `Permissions`), `internal/cli/plugin.go:39` (describe it: `"claude.deliver": "leave text for a tab's Claude, given to it through its hooks"`), `internal/server/plugins.go` (register the method), `docs/superpowers/specs/2026-12-04-plugins-design.md` (permission table and methods table)

**Interfaces:**
- Produces, in package `server`:
  - `type delivery struct { Plugin, ID, Text, Session string; At time.Time }`
  - `type deliveries struct { mu sync.Mutex; byTab map[string][]delivery }` with
    - `func (d *deliveries) add(tab string, x delivery) error`
    - `func (d *deliveries) take(tab, session string) (now []delivery, back []delivery)`: everything queued for `tab`; entries whose `Session` is set and differs from `session` come back in `back` instead of `now`
    - `func (d *deliveries) drop(tab string) []delivery`: everything for a tab that has closed
  - `const deliverMax = 64` (entries per tab) and `const deliverBytes = 64 << 10` (text per tab)
  - Host method `claude/deliver`, params `{"tab": string, "id": string, "text": string, "session"?: string}`, result `{"queued": true}`. Errors: `"no tab <tab>"` for a tab not in the bar, `"give some text"` for empty text, `"give an id"`, `"<tab>'s queue is full"` past either cap. The same plugin queuing the same `id` twice for one tab replaces the first.
  - Notification to the plugin `claude/undelivered`, params `{"tab", "ids": [string], "reason": "closed" | "session"}`.

- [ ] **Step 1: Write the failing tests** in `deliver_test.go`:
  - `TestDeliveriesTakeInOrder`: add `a` then `b` to tab `t1`; `take("t1", "s1")` gives `[a b]` and an empty `back`; a second `take` gives nothing.
  - `TestDeliveriesOtherSessionComesBack`: add `a` with `Session: "s1"` and `b` with no session; `take("t1", "s2")` gives `now = [b]`, `back = [a]`.
  - `TestDeliveriesSameIDReplaces`: add `{Plugin: "decisions", ID: "d3", Text: "one"}` then the same with `"two"`; `take` gives one entry with text `"two"`.
  - `TestDeliveriesCaps`: the 65th add errors with `"t1's queue is full"`; so does an add taking the tab past 64 KiB.
  - `TestDeliverMethod` (server level, using the existing plugin test harness in `plugins_test.go`): a plugin with `claude.deliver` calls `claude/deliver` on a bar tab and gets `{"queued":true}`; without the permission it's refused the way other unpermitted methods are; an unknown tab gives `"no tab x"`.
  - `TestDeliverHandedBackOnClose`: queue for a tab, close the tab, and the plugin receives `claude/undelivered` with `reason: "closed"` and the id.
- [ ] **Step 2: Run** `go test ./internal/server -run 'Deliver' ./internal/plugin` and see them fail.
- [ ] **Step 3: Implement** `deliveries` in `deliver.go`, keep one on `Server` (`s.deliveries`), register `claude/deliver` beside the other plugin methods (permission check comes from `MethodPermission`), and on a tab's `EventRemoved` in `tabEvent` call `drop` and send each owning plugin `claude/undelivered` with `reason: "closed"`. A float's id is never a key: `claude/deliver` resolves a float to its bar tab with the same rule as `plugin-tool` (`rec.FloatOf`).
- [ ] **Step 4: Run** `make test` and see everything pass.
- [ ] **Step 5: Commit** `feat(plugins): claude/deliver, a queue of text for a tab's Claude`.

### Task 2: The hook op hands the queue over

**Files:**
- Modify: `internal/server/claude.go:46-57` (the `hook` call), `internal/server/deliver.go`, `internal/server/plugins.go:146` (`claudeHookParams` gains `Source string \`json:"source,omitempty"\``, filled from `e.Source`)
- Test: `internal/server/deliver_test.go`, `internal/server/claude_test.go`

**Interfaces:**
- Consumes: `deliveries.take` (Task 1).
- Produces: the `hook` op answers `hookAnswer{Taken bool \`json:"taken"\`; Context string \`json:"context,omitempty"\`; Block string \`json:"block,omitempty"\`}`.
  - For `PostToolUse`, `UserPromptSubmit` and `SessionStart`: queued text goes in `Context`.
  - For `Stop`: queued text goes in `Block`.
  - Any other event, or a hook the tab didn't take: nothing is taken from the queue.
  - Texts are joined with `"\n\n"` in queue order.
- Produces: notification `claude/delivered`, params `{"tab", "session", "ids": [string], "event": "postToolUse" | "userPromptSubmit" | "sessionStart" | "stop"}`, sent to each plugin whose entries were handed over, after the answer is built (sending never delays the answer: `Host.Send` already queues).
- Produces: `claude/undelivered` with `reason: "session"` for entries `take` put in `back`.
- Produces: `claude/sessionStart` params carry `source`.

- [ ] **Step 1: Write the failing tests**:
  - `TestHookHandsOverOnPostToolUse`: queue `"On decision 3: yes"` for a Claude tab; a `PostToolUse` hook for it answers `Context == "On decision 3: yes"`, the plugin gets `claude/delivered` with that id and `event: "postToolUse"`, and a second hook answers nothing.
  - `TestHookStopBlocks`: same with `Stop`; the answer has `Block` set and `Context` empty.
  - `TestHookNothingQueuedStopDoesNotBlock`: a `Stop` with an empty queue answers `Block == ""`.
  - `TestHookNotificationLeavesQueue`: a `Notification` hook takes nothing.
  - `TestHookFloatUsesBarTab`: queue against bar tab `t1`; a `PostToolUse` from `t1`'s float hands it over.
  - `TestHookOtherSessionHandsBack`: queue with `session: "s1"`; a `SessionStart` with session `s2` and source `clear` answers nothing and the plugin gets `claude/undelivered` with `reason: "session"`.
  - `TestSessionStartEventHasSource`: a plugin subscribed to `claude/sessionStart` sees `"source": "resume"`.
- [ ] **Step 2: Run** `go test ./internal/server -run 'Hook|SessionStartEvent'` and see them fail.
- [ ] **Step 3: Implement.** In the `hook` call, after `s.tabs.Hook` returns true, look up the record to get the bar tab (`FloatOf` when set) and session (`e.SessionID`, else the record's), and for the four events call `take`. Build the answer, then send the notifications.
- [ ] **Step 4: Run** `make test`.
- [ ] **Step 5: Commit** `feat(plugins): inout hook's server call hands queued text to Claude`.

### Task 3: `inout hook` prints what it's given

**Files:**
- Modify: `internal/cli/hook.go`
- Test: `internal/cli/hook_test.go`

**Interfaces:**
- Consumes: `hookAnswer` (Task 2), mirrored in package `cli` as `hookAnswer` with the same JSON.
- Produces, on stdout (one JSON object, `SetEscapeHTML(false)`, nothing else):
  - SessionStart: `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext": note + "\n\n" + context}}` (just the note when context is empty; the note is printed even when the server call fails, as now)
  - PostToolUse / UserPromptSubmit with context: `{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"<context>"}}`
  - Stop with block: `{"decision":"block","reason":"<block>"}`
  - Anything else, or nothing queued: no output at all.

- [ ] **Step 1: Write the failing tests** (the existing `call` swap point in `hook.go` fakes the server):
  - `TestHookPrintsPostToolUseContext`: fake answer `{taken: true, context: "On decision 3: yes"}` for a PostToolUse event; stdout decodes to the shape above.
  - `TestHookPrintsStopBlock`: fake `{block: "x"}` for Stop; stdout is `{"decision":"block","reason":"x"}`.
  - `TestHookSessionStartAppendsContext`: the note, a blank line, then the context.
  - `TestHookSessionStartNoteWhenServerFails`: the fake returns an error; the note alone is printed.
  - `TestHookPrintsNothingWhenEmpty`: PostToolUse with an empty answer prints zero bytes.
- [ ] **Step 2: Run** `go test ./internal/cli -run Hook` and see them fail.
- [ ] **Step 3: Implement.** Call the server first (passing `&answer`), then print. Rename `writeNote` to `writeOutput(w io.Writer, event string, restarted string, a hookAnswer)`.
- [ ] **Step 4: Run** `make test`.
- [ ] **Step 5: Commit** `feat(cli): inout hook prints queued text as Claude Code hook output`.

### Task 4: Plugin instructions for Claude

**Files:**
- Modify: `internal/plugin/manifest.go` (field `Instructions string \`toml:"instructions"\``, a path inside the plugin's folder read at load into `InstructionsText string \`toml:"-"\``, at most 8 KiB, error `instructions %s must be a path inside the plugin's folder` / `instructions %s is over 8 KiB`, same path rule as `inputSchema`), `internal/plugin/catalogue.go` (carry the text), `internal/server/plugins.go` (new op `plugin-instructions`), `internal/server/claude.go` (SessionStart's `Context` starts with the instructions), `internal/mcp/server.go` (`NewServer` asks `plugin-instructions` within `toolsWait` before building the SDK server and appends it to `Instructions`), `docs/superpowers/specs/2026-12-04-plugins-design.md` (manifest table)
- Test: `internal/plugin/manifest_test.go`, `internal/server/plugins_test.go`, `internal/mcp/server_test.go`

**Interfaces:**
- Produces: op `plugin-instructions` answering `{"text": string}`: each running plugin's text, in catalogue order, each headed `"\n\n## <plugin name>\n\n"`, or `""`.
- Produces: SessionStart `Context` = instructions, then `"\n\n"`, then any delivered text.

- [ ] **Step 1: Write the failing tests**: manifest loads `instructions = "instructions.md"`; rejects `../x.md` and a 9 KiB file with the messages above; `plugin-instructions` returns a plugin's text under its heading; `NewServer` with a fake server answering `plugin-instructions` exposes `Instructions + text` (read through the SDK's initialize result, as `server_test.go` already does for the tool list); a SessionStart hook's answer starts with the text.
- [ ] **Step 2: Run** `go test ./internal/plugin ./internal/server ./internal/mcp -run 'Instructions'` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `make test`.
- [ ] **Step 5: Commit** `feat(plugins): a plugin can tell Claude its rules through inout mcp and SessionStart`.

### Task 5: A panel per window

**Files:**
- Modify: `internal/plugin/manifest.go:79` (`Panel` gains `PerWindow bool \`toml:"perWindow"\``), `internal/server/plugins.go` (`panelTab`, `startPanel`, `closeStrayPanels`, `panelGone`, `windowGone`), `internal/server/tabs.go:340` (`findPanel` matches the full `of`), `docs/superpowers/specs/2026-12-04-plugins-design.md` (panels section)
- Test: `internal/server/plugins_test.go`

**Interfaces:**
- Produces: `func panelOf(plugin, panel, window string) string`: `"<plugin>/<panel>"`, or `"<plugin>/<panel>@<window>"` for a per-window panel; `func splitPanelOf(of string) (plugin, panel, window string)`. Every place that did `strings.Cut(of, "/")` uses `splitPanelOf`.
- Produces: a per-window panel's program starts with `INOUT_PANEL_WINDOW=<window name>` beside the existing env.
- Behaviour: two windows docking a per-window panel get two different tabs; a window closing (`windowGone`) or undocking a per-window panel closes that window's tab with `closePanelTab`; a panel without `perWindow` is unchanged (one tab shared).

- [ ] **Step 1: Write the failing tests**: `TestPerWindowPanelTwoWindows` (two clients dock it; two panel tabs with `PanelOf` ending `@client-1` and `@client-2`, and each tab's env has its window); `TestPerWindowPanelClosesWithWindow`; `TestSharedPanelUnchanged` (the existing tally-like panel still gives one tab); `TestSplitPanelOf` table: `"a/b"` → `a, b, ""`; `"a/b@client-3"` → `a, b, client-3`.
- [ ] **Step 2: Run** `go test ./internal/server -run 'Panel'` and see them fail.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `make test`.
- [ ] **Step 5: Commit** `feat(plugins): panels that run once per window`.

### Task 5b: Plugin hooks (`inout plugin-hook`)

**Files:**
- Create: `internal/cli/pluginhook.go`, `internal/cli/pluginhook_test.go`
- Modify: `internal/plugin/manifest.go` (`ClaudeHooks []ClaudeHook \`toml:"claudeHooks"\``; `type ClaudeHook struct { Event, Matcher string; Command []string; Timeout int }`; event one of `PreToolUse`, `Stop`, `SessionStart`; timeout 1 to 30, default 10; command checked like `run.command`; needs permission `claude.hooks`, added to `Permissions`, `internal/cli/plugin.go`'s descriptions as "run its own Claude Code hooks, which can stop a tool or send Claude back to work"), `internal/cli/install.go` (`pluginHookEvents = []string{"PreToolUse", "Stop", "SessionStart"}`, each given `"<inout>" plugin-hook`, recognised and removed by `--uninstall` like `inout hook`), `cmd/inout/main.go` (`case "plugin-hook"`), `docs/superpowers/specs/2026-12-04-plugins-design.md`
- Test: `internal/plugin/manifest_test.go`, `internal/cli/install_test.go`

**Interfaces:**
- Produces: `func PluginHook(stdin io.Reader, stdout io.Writer, env func(string) string) int`. Outside an InOut tab (`INOUT_TAB_ID` empty, or `FLOATTERM_TAB_ID` set), it exits 0 printing nothing. Otherwise it reads the installed plugins from `plugins.json` and their manifests (no server call), picks the turned-on ones with a hook for the event whose `matcher` is empty or equals `tool_name`, and runs each command in the plugin's folder with the event JSON on stdin and `INOUT_PLUGIN_ID`, `INOUT_PLUGIN_DIR`, `INOUT_PLUGIN_DATA`, `INOUT_TAB_ID` set, in parallel, each killed at its timeout. Output that isn't one JSON object is dropped.
- Merging: `additionalContext` strings joined with `"\n\n"` in install order; the first `permissionDecision: "deny"` wins with its reason; the first `decision: "block"` wins with its reason. Always exits 0.
- [ ] **Step 1: Write the failing tests**: no plugin wants the event (prints nothing, runs nothing); matcher `AskUserQuestion` runs for that tool and not for `Bash`; two plugins' contexts merged; a plugin over its timeout is killed and the other's output still printed; garbage output dropped; manifest rejects `timeout = 31` and `event = "Notification"`; `install-claude` adds and `--uninstall` removes `plugin-hook` entries without touching the floatterm's.
- [ ] **Step 2–4:** fail, implement, pass (`make test`).
- [ ] **Step 5:** commit `feat(plugins): plugins can run their own Claude Code hooks`.

## Part B: the plugin (`~/inout-term-plugin-agent-decisions`)

The design (d560, approved as d55) builds the InOut-wide version first. From the mod it carries only the store, `decisions_add`, `_update`, `_list`, `_answer` and `_get`, and the pane's list and decision screens. Where a task names a mod file, the wording Claude or A sees is copied from it, and the mod's test cases for that piece are the checklist, ported as Go table tests. Everything the design puts on the later list stays out, even where the mod's code for it sits beside what's carried.

**Stand-ins for the mod's engine:**

| The mod used | The plugin uses |
| --- | --- |
| `$.prompt.submit` (answers, main-session questions) | `claude/deliver` to the decision's tab, with `session` set, carrying a pointer (d54) |
| `turn.complete` text (main-session replies) | at the `claude/stop` after `claude/delivered` names that delivery, the last assistant message in the transcript (`transcriptPath`) |
| `$.state` pane state, `$.store` seen times | Kept by `serve`; seen times and "calls last looked" in `$INOUT_PLUGIN_DATA/seen.json` |
| The band and status line | Tab badge, strip and top bar (Task 12) |
| The NOTE and rules text | `instructions.md` (host Task 4) |
| Current session id | `mcp/call`'s `session` for tools; for the pane, the Claude session of the tab its window is on |

### Task 6: The repository, the RPC loop and the manifest

**Files:**
- Create: `go.mod` (module `github.com/AaronMachin/inout-term-plugin-agent-decisions`), `main.go` (`decisions serve | pane | hook`), `rpc.go` and `rpc_test.go` (copied from tally: `git -C ~/inout show main:plugins/tally/rpc.go`, or the `plugins-tally` branch if it isn't on main), `inout-plugin.toml`, `instructions.md`, `Makefile` (`test`, `build`), `README.md`, `.gitignore` (`bin/`), `manifest_test.go`

**Interfaces:**
- Manifest: `id = "decisions"`, `name = "Decisions"`, `api = 1`, `activation = ["startup"]`; `permissions = ["tabs.read", "tabs.write", "tabs.decorate", "claude.events", "claude.tools", "claude.deliver", "ui.notify"]`; `instructions = "instructions.md"`; `[run] command = ["bin/decisions", "serve"]`; `[build] command = ["go", "build", "-o", "bin/decisions", "."]`; command `decisions.pane` titled `Decisions: show pane` with `panel = "decisions"`, key `prefix D`; panel `decisions`, title `Decisions`, `command = ["bin/decisions", "pane"]`, `perWindow = true`; decorations `tab.badge`, `strip`, `topbar`. No `[[mcpTools]]` yet: each tool's task adds its entry and schema.
- `instructions.md`: the mod's `RULES_TEXT` (`~/claude-decisions/hooks/integrate.ts:181-198`) with `mcp__decisions__` read as `mcp__inout__`, without the parts naming tools on the later list, plus the design's threshold sentence ("Give every decision an honest impact. Under your project's step it's taken as your call and recorded; A can overrule it.").
- [ ] **Step 1:** `git init` in `~/inout-term-plugin-agent-decisions`, `git remote add origin git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`, copy the RPC code and its tests.
- [ ] **Step 2:** `TestManifest`: decode `inout-plugin.toml` with `github.com/BurntSushi/toml` and check the values above; every `[[mcpTools]]` schema file exists and is an object schema.
- [ ] **Step 3:** `make test` passes. **Step 4:** commit `Plugin skeleton: RPC loop, manifest, instructions`.

### Task 7: The store

**Files:**
- Create: `store/store.go`, `store/repokey.go`, `store/store_test.go`, `store/testdata/` (three decision files copied from `~/.claude/decisions/inout-9204fdfb/` with their text replaced by made-up text)

**Interfaces:**
- Types `Decision`, `Option`, `Answer`, `ThreadEntry`, `Revision`, `Recommendation`, `Source`, `ReopenedBy` with every field and JSON name from `~/claude-decisions/hooks/store.ts:59`, plus optional new fields: `impact` (`easy-to-undo|changes-outcome|hard-to-undo|leaves-machine`), `project`, `tab`, `decidedBy` (`"claude"`), `step` (int, the step it was taken under), `overruled` (bool), `agreedAt`, `heldFor` (`{tab, session, at}`), `toldAt`. Fields the plugin doesn't know are kept and written back (`Extra map[string]json.RawMessage`), so the mod's own fields survive.
- `func RepoKey(commonDir string) string`, `func Dir(home, cwd string) (string, error)` as `repoKey`/`storeDir` (store.ts:133-152).
- `type Store` with `Open(dir string) *Store`, `Add(d *Decision) error` (allocates the number), `Write(d *Decision) error` (stamps `updatedAt`), `Read(id string) (*Decision, error)`, `ForSession(session string) ([]*Decision, int, error)`, and package-level `Every(home string) ([]Located, int, error)` (every decision in every repository folder, skipping `tmp-` and `replay-`; `Located` is a decision with its repository key).
- Writes go to a temp file then rename. Numbers: max existing + 1, created with `O_CREATE|O_EXCL`, the next number on `EEXIST`, giving up after 5 with `could not allocate a decision id after five tries`.
- `func CarryOver(st *Store, from, to string) (moved []string, err error)`: moves a session's open, live and ready decisions to a new session id, with `movedFrom`, for `/clear` and resume (as `~/claude-decisions/hooks/resume.ts` adoption does).
- [ ] **Step 1: failing tests**, the cases of `hooks/store.test.ts`, plus `TestRoundTripKeepsUnknownFields`, `TestConcurrentAdd` (20 goroutines and a second `Store` on one folder: 20 files numbered 1 to 20), `TestRepoKeyMatchesMod` (compare with the value `store.ts`'s `repoKey` gives for `/Users/x/inout/.git`, computed once with node and pasted in), `TestEverySkipsScratchFolders`, `TestCarryOver`.
- [ ] **Step 2–4:** fail, implement, pass. **Step 5:** commit `Store: the mod's files, read and written the same way`.

### Task 8: The threshold

**Files:**
- Create: `threshold/threshold.go`, `threshold/threshold_test.go`

**Interfaces:**
- `type Step int` (1 to 4), `const DefaultStep Step = 2`.
- `func Takes(step Step, d *store.Decision) bool`: false for a task (`isTask`), a `question`, or a decision with no recommendation; otherwise by impact: step 1 nothing; step 2 `easy-to-undo`; step 3 `easy-to-undo` and `changes-outcome`; step 4 everything except `leaves-machine`.
- `type Steps struct` kept in `$INOUT_PLUGIN_DATA/steps.json` (`{"<project>": 3}`): `Get(project string) Step` (DefaultStep when unset, and for an empty project), `Set(project string, s Step) error`, `Cycle(project string) (Step, error)` (1→2→3→4→1).
- `func StepName(s Step) string`: `1 Ask me everything`, `2 Ask about what changes the outcome`, `3 Ask only about what's hard to undo`, `4 Auto`.
- [ ] **Step 1:** `TestTakes`: the whole table, every step against every impact, plus task, question and no-recommendation never taken at step 4. `TestStepsPersist`, `TestCycle`.
- [ ] **Step 2–4.** **Step 5:** commit `Threshold: A's four steps`.

### Task 9: The tools

**Files:**
- Create: `tools/tools.go` (dispatch of `mcp/call`), `tools/add.go`, `tools/update.go`, `tools/answer.go`, `tools/list.go`, `tools/get.go`, `tools/kinds.go` (`hooks/kind-options.ts`), `tools/dependents.go` (`hooks/dependents.ts`), tests beside each; `schemas/decisions_{add,update,answer,list,get}.json`; manifest `[[mcpTools]]` entries
- Modify: `serve.go`

**Interfaces:**
- Consumes: `store` (Task 7), `threshold` (Task 8).
- `func Call(env Env, c Call) (text string, isError bool)`; `type Call struct { Tool string; Args json.RawMessage; Tab, Session, Project, Cwd string }`; `type Env struct { Store func(cwd string) (*store.Store, error); Steps *threshold.Steps; Read func(id, session string); Changed func(d *store.Decision) }`. A refusal is the tool's text with `isError` true, worded exactly as the mod's.
- Descriptions, schemas, refusals and answers from `~/claude-decisions/hooks/tool.ts` (add, update, answer, list) and `hooks/search.ts` (get), with:
  - `decisions_add` takes `impact` (required, the four values, described with the design's table in one sentence each) and stores `tab`, `project` and `impact`. A missing or unknown impact is refused: `decisions_add refused: impact must be one of easy-to-undo, changes-outcome, hard-to-undo, leaves-machine. Say what it would take to undo and call again.`
  - When `threshold.Takes(steps.Get(project), d)`: stored answered with the recommended option, state `sent`, section `claudes-call`, `decidedBy: "claude"`, `step`, and the answer `Taken as your call under step 2: option 1, <label>. Carry on; A can overrule it.`
  - `decisions_list` starts with `This project is on step 2 (Ask about what changes the outcome).` and shows a ready decision as `d3 [G] answered, read it with decisions_get: Title.`
  - `decisions_get` calls `env.Read(id, session)` for each decision it returns (Task 10 marks told answers sent) and shows the answer with the mod's block wording (`hooks/send.ts`).
- [ ] **Step 1:** port the add, update, answer and list cases of `hooks/tool.test.ts`, `hooks/dependents.test.ts`, and the get cases of `hooks/search.test.ts`, every text compared exactly; plus `TestAddRefusesMissingImpact`, `TestAddTakenUnderStep`, `TestAddNotTakenAboveStep`, `TestListShowsStep`, `TestGetCallsRead`.
- [ ] **Step 2–4.** **Step 5:** commit `Tools: add, update, answer, list and get, with the threshold`.

### Task 10: Delivering answers and questions

**Files:**
- Create: `deliver/pointer.go`, `deliver/deliver.go`, `deliver/transcript.go`, tests
- Modify: `serve.go`

**Interfaces:**
- Consumes: `claude/deliver`, `claude/delivered`, `claude/undelivered` (host); `store`.
- `func Pointer(answered, asked, overruled []string) string`. Answers: `The person answered d3 in the decisions pane. Read it with decisions_get and act on it; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.` (several: `answered d3, d4 and d7 ... Read each with decisions_get and act on them; ...`). Questions: `The person asked about d5 in the decisions pane. Read it with decisions_get and reply to the question in chat.` Overrules: `A overruled your call on d7. Read it with decisions_get and change course.` Parts present are joined into one message, answers first.
- `type Sender` with `Send(tab, session string, answered, asked, overruled []*store.Decision) (idle bool, err error)`: writes `heldFor`, calls `claude/deliver` (`id = "decisions-<unix nanos>"`), remembers which ids each delivery carries; `idle` is whether the tab's Claude was last seen idle (for d33's "goes with your next message in tab N").
- On `claude/delivered`: `toldAt` set, `heldFor` cleared. `Read(id, session)`: a decision with `toldAt` read by that session becomes `sent` with `sentAt`.
- On `claude/undelivered`: `heldFor` cleared, back to ready; notice `N not sent: the tab closed|the session changed. They are back to ready.`
- On start: decisions with `heldFor` whose tab still has that session are queued again; others are cleared.
- Main-session replies: at the next `claude/stop` for a tab after a delivery carrying a question, `LastAssistantText(transcriptPath)` (the last `"type":"assistant"` entry's text) is stored as a `{who: "claude", seenByMain: true}` thread entry on each asked decision.
- On `claude/sessionStart` with source `clear`, or `resume` with a new session id: `store.CarryOver` from the tab's previous session.
- [ ] **Step 1:** `TestPointer` (each wording), `TestDeliveredMarksTold`, `TestReadAfterToldMarksSent`, `TestReadByOtherSessionDoesNotMarkSent`, `TestUndeliveredBackToReady`, `TestRestartRequeuesHeld`, `TestRestartClearsStaleHeld`, `TestReplyFromTranscript` (testdata `.jsonl`), `TestClearCarriesOver`.
- [ ] **Step 2–4.** **Step 5:** commit `Delivery: a pointer through the hook; sent means read`.

### Task 11: Claude's calls

**Files:**
- Create: `calls/calls.go`, `calls/calls_test.go`, `tools/calls.go` (`decisions_calls`), `schemas/decisions_calls.json`, manifest entry

**Interfaces:**
- `func Since(every []store.Located, t time.Time, project string) []store.Located`: decisions with `decidedBy: "claude"`, `createdAt` after `t`, optionally one project, newest first.
- `func Agree(st *store.Store, id string) error` (sets `agreedAt`), `func Overrule(st *store.Store, id string, option int, text string) (*store.Decision, error)` (answer replaced, `overruled: true`, `decidedBy` removed, a `{who: "person", text: "Overruled Claude's call (was option N, <label>)."}` thread entry; the caller delivers it with `Pointer`'s overrule part).
- `LastLooked() time.Time` / `Looked(t time.Time)` in `seen.json`.
- `decisions_calls` args: `since` (ISO time, default 24 hours ago), `project` (optional), `limit` (default 50, 1 to 200). One line each: `d7 [project · tab 3] option 1, <label> · because <reason> · impact easy-to-undo · step 2 · agreed|overruled|not looked at · 4 Dec 14:02`. Empty: `No calls since <time>.`
- [ ] **Step 1:** `TestSince`, `TestAgree`, `TestOverrule`, `TestCallsTool` (format, defaults, limit clamp).
- [ ] **Step 2–4.** **Step 5:** commit `Claude's calls: the list, agree, overrule and decisions_calls`.

### Task 12: Badges, strip, toasts and the top bar

**Files:**
- Create: `around.go`, `around_test.go`
- Modify: `serve.go`

**Interfaces:**
- `func Badge(waiting, held int) (text, style string)`: `◆ 3` / `needs-you` when decisions wait (d32); `↗` / `muted` when only held answers remain; `""`.
- `func Strip(waiting, ready, held int) string`: `2 decisions waiting · prefix D`, `2 answers not sent · prefix D, then s`, `2 answers go with your next message`, joined with ` · `.
- `func TopBar(waiting, calls int) string`: `◆7 ◇3`, `◆7`, `◇3` or `""`; style `needs-you` when anything waits, else `muted`; `command = "decisions.pane"`.
- Toasts: each new decision that waits for A (not taken) is held for one second per tab; then one `toast/show` with that tab: one decision `Tab 3 asks: <title>`, several `Tab 3 added 4 decisions`. A `-32003` answer is logged and dropped.
- `serve` recomputes on every store change, tab change and `claude/state`, and on start for every bar tab.
- [ ] **Step 1:** table tests for the three functions; `TestToastsBatchPerTab` and `TestTopBarCountsEverything` with a fake host and clock.
- [ ] **Step 2–4.** **Step 5:** commit `Badges, strip, toasts and the top bar`.

### Task 13: The pane: plumbing, this tab's list and every session

**Files:**
- Create: `panelsock.go` (tally's pattern), `pane/model.go`, `pane/list.go`, `pane/every.go`, `pane/style.go`, tests
- Modify: `serve.go`

**Interfaces:**
- The pane connects to `$INOUT_PLUGIN_DATA/pane.sock`, says `{"window": $INOUT_PANEL_WINDOW}`, and gets a snapshot `{"tab", "session", "project", "step", "decisions", "every", "calls", "notice"}` on every change. It sends actions `{"do": "choose"|"condition"|"text"|"ask"|"send"|"agree"|"overrule"|"step"|"goto"|"hide", ...}`, which `serve` applies with the same code as the tools.
- `serve` tracks each window's tab from `panel/opened` and `window/focus` (d36).
- This tab: the mod's list (`hooks/pane/list.tsx`) without the session card (d31), the Session page and the later-list pieces; header `Decisions · this tab · N waiting · step 2`.
- `tab` switches to every session (mockup "Everything"): open decisions grouped by project, then by tab (`2 🗳 Decisions plugin · 3 waiting`), sessions with no tab under `closed`; `t` cycles the highlighted project's step; `enter` opens, `g` goes to the tab (`tab/focus` if the host has it, else `goto` through the existing method the tally pane uses).
- [ ] **Step 1:** port the grouping, order, heading, row, idle and empty cases of `hooks/pane/list.test.tsx` (less the session card, adoption and later-list ones), `sections.test.tsx`, `width.test.ts`; add `TestEveryGroupsByProjectThenTab`, `TestStepCycles`, `TestPaneFollowsItsWindowsTab`.
- [ ] **Step 2–4.** **Step 5:** commit `Pane: this tab's list and every session`.

### Task 14: The pane: a decision, sending, and the calls list

**Files:**
- Create: `pane/decision.go`, `pane/field.go`, `pane/send.go`, `pane/calls.go`, tests

**Interfaces:**
- The decision screen from `hooks/pane/decision.tsx`: header, options with their cases, Something else, a question's answer box, the ask box (main session only, through Task 10), and the keys digits/held `1`, `enter`, `a`, `c`, `t`, `b`, `s`, `h`, `m`. Not `u`, `p`, `o`, `r`, `f` (later list).
- Sending: `s` sends every ready answer for this tab's session (no review screen; the later list has it). The notice after sending: `Sent 2 answers. Claude reads them now.` or, when idle, `Sent 2 answers. They go with your next message in tab 3.` (d33).
- The calls list (`C`, mockup "Calls"): since last looked, each row `d7 Title · option 1, <label> · tab 3 · 2m ago`; `a` agree, digits overrule with that option, `e` overrule with typed text; opening it calls `Looked(now)`.
- [ ] **Step 1:** port `hooks/pane/decision.test.tsx` cases for the kept keys, `field.test.ts`; add `TestSendIdleNotice`, `TestCallsAgree`, `TestCallsOverruleDelivers`.
- [ ] **Step 2–4.** **Step 5:** commit `Pane: a decision, sending, and Claude's calls`.

### Task 15: Answering a closed session

**Files:**
- Create: `reopen.go`, `reopen_test.go`

**Interfaces:**
- When answers or an overrule are sent for a session with no open tab (d34): `tab/open` a Claude tab running `claude --resume <session>` in the decision's folder and project, then `claude/deliver` to it with that session; they reach it at SessionStart. One tab per session, even with several decisions.
- [ ] **Step 1:** `TestAnswerClosedSessionOpensTab`, `TestOneTabPerSession` with a fake host.
- [ ] **Step 2–4.** **Step 5:** commit `Answering a closed session reopens it`.

### Task 16: The plugin's own hooks

As Task 17b of the previous version, unchanged except: SessionStart's list is `decisions_list`'s text (Task 9) for that session, and the manifest gains `claude.hooks` and the three `[[claudeHooks]]`. Depends on host Task 5b.

**Files:**
- Create: `hook.go`, `hook_test.go`; manifest: `claude.hooks` and `[[claudeHooks]]` `PreToolUse` matcher `AskUserQuestion`, `Stop` and `SessionStart`, each `command = ["bin/decisions", "hook"]`, `timeout = 5`

**Interfaces:**
- PreToolUse `AskUserQuestion`: the mod's conversion (`hooks/integrate.ts:144-178`), decisions stored with `tab` from `INOUT_TAB_ID`, `impact: changes-outcome`; prints `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Added to the decisions pane as d5-d6. The person will answer there and the answers arrive with a hook; carry on with other work."}}`. If the store can't be written, prints nothing.
- Stop: unless `stop_hook_active`, when the mod's detector (`integrate.ts:52`) finds questions in the last assistant message and the last prompt didn't start `On decision N ·`, prints `{"decision":"block","reason":<NUDGE, integrate.ts:18>}`, once per message (offset kept in `$INOUT_PLUGIN_DATA/nudged.json`).
- SessionStart: `additionalContext` = `Decisions pane, as at the start of this conversation (call decisions_list for the current list):\n` + the list.
- [ ] **Step 1:** port the detector, nudge and AskUserQuestion cases of `hooks/integrate.test.ts`. **Step 2–4.** **Step 5:** commit `Own hooks: AskUserQuestion into the pane, the nudge, and the list at the start`.

### Task 17: End to end

In this repository (InOut): `internal/server/decisions_e2e_test.go`, build tag `e2e`, skipped unless `DECISIONS_PLUGIN_DIR` is set. A server with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` in `t.TempDir()`, blank `INOUT_SOCKET` and `INOUT_TAB_ID`; install the plugin; a fake Claude tab; `decisions_add` with `impact: changes-outcome` through `plugin-tool` (waits for A on step 2) and one with `easy-to-undo` (taken as Claude's call); answer the first through the pane socket and send; a `PostToolUse` hook's answer carries the pointer; `decisions_get` from that session marks it sent; `decisions_calls` lists the second.
- [ ] **Step 1:** write it. **Step 2:** `DECISIONS_PLUGIN_DIR=~/inout-term-plugin-agent-decisions go test -tags e2e ./internal/server -run Decisions` passes. **Step 3:** commit `test: decisions plugin end to end`.

## Part C: the mod stands down

### Task 18: The mod stays out of InOut tabs with the plugin installed

**Files (in `~/claude-decisions`):** `hooks/register.tsx`, `README.md`, `hooks/register.test.tsx`

**Interfaces:**
- `standDown(env, exists)`: true when `INOUT_TAB_ID` is set and `<INOUT_STATE_DIR, else ~/.local/share/inout>/plugins/decisions` exists (InOut's `paths.PluginDir`). Then the mod registers no tools, hooks, command, pane, band or status line. Outside InOut it works as now.
- [ ] **Step 1:** tests: stands down with both; works with either missing. **Step 2–4.** **Step 5:** commit in that repository `Stand down inside InOut when its decisions plugin is installed`.
