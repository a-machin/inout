# Decisions plugin, phase 1: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Everything the decisions mod does today, running as an InOut plugin, with answers reaching Claude only through `inout hook`.

**Architecture:** Two halves. The InOut host (this repository, branch `decisions-plugin`) gains a per-tab delivery queue that `inout hook` empties into Claude Code's hook output, plugin instructions for Claude, `source` on `claude/sessionStart`, and panels that run once per window. The plugin is a Go program in its own repository with two modes: `serve` (store, tools, badges, delivery, discussion replies) and `pane` (a Bubble Tea panel), talking over a Unix socket, built on the same pattern as the tally example plugin.

**Tech Stack:** Go 1.26, the plugin host's JSON-RPC 2.0 over stdio, Bubble Tea v2 and Lip Gloss v2 (as tally uses), the mod's JSON store format.

**Spec:** `docs/superpowers/specs/2026-12-04-decisions-plugin-design.md` (and the plugin system it builds on, `docs/superpowers/specs/2026-12-04-plugins-design.md`). Read both before starting.

## Global Constraints

- Tests never touch A's live InOut: set `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blank `INOUT_SOCKET` and `INOUT_TAB_ID`. No `make install`, no `inout restart`.
- Host work happens in the worktree `~/inout-decisions` on branch `decisions-plugin`, rebased onto `plugins` as it moves and onto `main` once `plugins` lands. Never touch `~/inout-plugins` (another session builds there).
- The plugin lives at `~/inout-term-plugin-agent-decisions`, a new repository with remote `origin` = `git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git`. Module path `github.com/AaronMachin/inout-term-plugin-agent-decisions`. Never push; A pushes.
- Commit after every task. Commit messages end with the `Co-Authored-By` line from the session's attribution rule.
- `inout hook` must never hold Claude up: it keeps its one-second limit (`hookWait`), never waits on a plugin, and prints nothing but valid hook JSON.
- The plugin never types into a tab (`tab/send` is not used; its manifest doesn't ask for `tabs.input`).
- The store format is the mod's (`~/claude-decisions/hooks/store.ts`): fields may be added, none renamed, removed or retyped. A file the plugin writes must load in the mod unchanged, and the other way round.
- Plugin id `decisions`. Tools are named exactly as the mod's (`decisions_add` and so on) and reach Claude as `mcp__inout__decisions_add`.
- Text Claude or A reads follows A's writing rules: UK English, no em-dashes, plain words.

## Review Focus

- **Two Claude sessions in one repository at once.** Both add decisions at the same moment; numbers must not clash and neither file may be lost. Pinned by the store task's concurrent-add test.
- **A tab closes, or its Claude `/clear`s, with answers queued.** They must go back to ready, never vanish and never reach the next session. Pinned in Tasks 1 and 9.
- **InOut restarts on a new build while answers wait for A's next message.** The plugin must queue them again on start (`heldFor`). Pinned in Task 9.
- **A Claude in a floating terminal.** Its hooks arrive with the float's tab id; deliveries are kept against the bar tab, as plugins know a float by its tab. Pinned in Task 2.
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

The mod is the specification for behaviour and wording. Every string Claude or A sees is copied from the mod file named in the task, not rewritten. The mod's test files are the checklist: each task ports the cases of the test files it names, as Go table tests, adapted only where the mod's engine (`$.prompt.submit`, `$.model.*`, `$.state`, `$.ui.*`) has no stand-in. Where the mod's engine did something InOut has no equivalent for, this plan says what replaces it.

**Stand-ins for the mod's engine:**

| The mod used | The plugin uses |
| --- | --- |
| `$.prompt.submit` (sending answers, main-session questions, `r` on the Session page) | `claude/deliver` to the decision's tab, with `session` set |
| `turn.start` / `turn.complete` text (receipts, main-session replies, refresh turns) | `claude/delivered` says which ids went at which event; at the following `claude/stop` the plugin reads the last assistant message from the transcript (`transcriptPath`) |
| `$.model.complete` (quick model, triage, problem writer) | `claude -p --model haiku --output-format text` with the system prompt through `--append-system-prompt`, a 20 s limit, run with `exec.CommandContext` |
| `$.model.fork` | `claude -p --resume <session> --fork-session --output-format text`, run in the decision's folder, 120 s limit |
| `$.state` pane state, `$.store` seen times | Kept by `serve` in memory; seen times in `$INOUT_PLUGIN_DATA/seen.json` |
| The band and status line | Tab badge and strip (Task 12) |
| `session.start` NOTE and `prompt.compose` rules | The manifest's `instructions.md` (host Task 4), which reaches Claude at every SessionStart, compaction included |
| Current session id | `mcp/call`'s `session` for tools; for the pane, the Claude session of the tab its window is on (`tab/get`) |

**The mod's engine hooks that answer Claude directly** (turning `AskUserQuestion` into decisions, the nudge after a turn that asks questions in chat, the list at the start of a conversation) come back through the plugin's own Claude Code hooks (d49, host Task 5b, plugin Task 17b). Subagent refusal isn't enforced (design, "Claude's calls from the builder check").

### Task 6: The repository, the RPC loop and the manifest

**Files:**
- Create: `go.mod`, `main.go` (`decisions serve` / `decisions pane`), `rpc.go`, `inout-plugin.toml`, `instructions.md`, `schemas/*.json` (one per tool, Task 8), `Makefile` (`test`, `build`), `README.md` (install with `inout plugin install <folder>`), `.gitignore` (`bin/`)
- Test: `rpc_test.go`

**Interfaces:**
- Produces: `rpc.go` as tally's (`~/inout-tally/plugins/tally/rpc.go`, branch `plugins-tally`): `type message`, `type peer` with `call(method string, params, result any) error`, `reply`, `replyError`, `read(in io.Reader, handle func(message)) error`. Copy it and its tests.
- Produces the manifest:
  - `id = "decisions"`, `name = "Decisions"`, `api = 1`, `activation = ["startup"]`
  - `permissions = ["tabs.read", "tabs.write", "tabs.decorate", "claude.events", "claude.tools", "claude.deliver", "ui.notify"]`
  - `instructions = "instructions.md"`
  - `[run] command = ["bin/decisions", "serve"]`, `[build] command = ["go", "build", "-o", "bin/decisions", "."]`
  - command `decisions.panel`, title `Decisions: show pane`, `panel = "decisions"`, key `prefix D`
  - panel `id = "decisions"`, `title = "Decisions"`, `command = ["bin/decisions", "pane"]`, `perWindow = true`
  - decorations `tab.badge` and `strip`
  - one `[[mcpTools]]` per tool in Task 8
- `instructions.md` is the mod's `RULES_TEXT` (`~/claude-decisions/hooks/integrate.ts:181-198`) with `mcp__decisions__` read as `mcp__inout__`.

- [ ] **Step 1:** `git init`, set `origin`, copy `rpc.go` and `rpc_test.go` from tally, write `main.go` and the manifest.
- [ ] **Step 2:** Write `TestManifestLoads`: a Go test that decodes the TOML with `github.com/BurntSushi/toml` and checks every tool's schema file exists and is an object schema.
- [ ] **Step 3:** Run `make test`; expect pass.
- [ ] **Step 4:** Commit `Plugin skeleton: RPC loop, manifest, instructions`.

### Task 7: The store

**Files:**
- Create: `store/store.go`, `store/session.go`, `store/repokey.go`, `store/store_test.go`, `store/testdata/` (copies of real decision and session files: take three from `~/.claude/decisions/inout-9204fdfb/` with names and text replaced by made-up ones)

**Interfaces:**
- Produces, package `store`:
  - Types `Decision`, `Option`, `Answer`, `ThreadEntry`, `Revision`, `Recommendation`, `Source`, `ReopenedBy`, `SessionRecord`, `PlanItem`, `SessionLink`, with every field and JSON name from `hooks/store.ts:59` and `hooks/session.ts:25`, plus the new optional fields `stakes` (`small|medium|big`), `project` (string), `decidedBy` (`"claude"`), `heldFor` (`{"tab": string, "session": string, "at": string}`), `tab` (string, the InOut tab the decision came from). Unknown fields read from a file are kept and written back (`Extra map[string]json.RawMessage` with custom marshalling), so the mod's later fields survive.
  - `func RepoKey(commonDir string) string` and `func Dir(home, cwd string) (string, error)` as `repoKey`/`storeDir` (store.ts:133-152): git common dir, basename rules, first 4 bytes of SHA-256 in hex.
  - `type Store struct` with `Open(dir string) *Store`, `Add(d *Decision) error` (allocates the number), `Write(d *Decision) error` (stamps `updatedAt`), `Read(id string) (*Decision, error)`, `ForSession(session string) ([]*Decision, int /*unreadable*/, error)`, `Every() ([]*Decision, int, error)`, `Session(id string) (*SessionRecord, error)`, `WriteSession(r *SessionRecord) error`, and `Repos(home string) ([]string, error)` (skips `tmp-` and `replay-`).
  - Writes go to a temp file in the same folder, then rename (the mod's writes aren't atomic; the plugin's are, which the mod reads the same).
  - Number allocation: max existing + 1, created with `O_CREATE|O_EXCL`, trying the next number on `EEXIST`, giving up after 5 with `could not allocate a decision id after five tries`. This also stops the mod and the plugin clashing.
- [ ] **Step 1: Write the failing tests**, porting `hooks/store.test.ts`'s 21 cases, plus:
  - `TestRoundTripKeepsUnknownFields`: read each testdata file, write it, and the JSON is equal ignoring `updatedAt`.
  - `TestConcurrentAdd`: 20 goroutines and a second `Store` on the same folder add at once; 20 files, numbers 1 to 20, none lost.
  - `TestRepoKeyMatchesMod`: `RepoKey("/Users/x/inout/.git")` equals the value the mod gives (compute it once with `node -e` against `store.ts`'s function and paste the literal into the test).
- [ ] **Step 2:** `go test ./store` fails. **Step 3:** implement. **Step 4:** passes. **Step 5:** commit `Store: the mod's files, read and written the same way`.

### Task 8: The writing tools

**Files:**
- Create: `tools/add.go`, `tools/update.go`, `tools/answer.go`, `tools/list.go`, `tools/kinds.go` (fixed options from `hooks/kind-options.ts`), `tools/dependents.go` (reopening, from `hooks/dependents.ts`), `tools/tools.go` (dispatch on `mcp/call`), tests beside each; `schemas/decisions_add.json`, `decisions_update.json`, `decisions_answer.json`, `decisions_list.json`
- Modify: `serve.go` (route `mcp/call`)

**Interfaces:**
- Consumes: `store.Store` (Task 7).
- Produces: `func Call(st *store.Store, c Call) (text string, isError bool)` with `type Call struct { Tool string; Args json.RawMessage; Tab, Session, Project, Cwd string }`. A refusal is returned as the tool result text with `isError` true, exactly as the mod's deny text.
- Produces: `type Events interface { Added(d *store.Decision); Changed(d *store.Decision) }` that `serve` implements to redraw the pane, badges and strip, and start the problem writer (Task 11).
- Descriptions and schemas: the mod's (`hooks/tool.ts:14-166`), verbatim, with `stakes` added to `decisions_add` (`enum ["small","medium","big"]`, optional, described as "How much is at stake: small (easy to undo, affects nobody else), medium, or big (hard to undo, customer-facing, security or money)").
- `decisions_add` stores `tab`, `project` and `stakes` from the call.
- [ ] **Step 1: Write the failing tests**, porting `hooks/tool.test.ts` (42 cases) and `hooks/dependents.test.ts` (3), every refusal text compared exactly, plus `TestAddRecordsTabProjectStakes`.
- [ ] **Step 2–4:** fail, implement, pass.
- [ ] **Step 5:** commit `Tools: add, update, answer and list, as the mod's`.

### Task 9: Delivering answers

**Files:**
- Create: `deliver/prompt.go` (the pointer text below; the mod's `buildAnswerPrompt` from `hooks/send.ts` is kept only for the pane's preview of what Claude will read), `deliver/deliver.go`, `deliver/transcript.go`, tests beside each
- Modify: `serve.go`

**Interfaces:**
- Consumes: `claude/deliver`, `claude/delivered`, `claude/undelivered` (host Tasks 1–2).
- Produces:
  - `func Pointer(answered, asked []string) string` (d54): the hook hands Claude a line, not the answers. One answer: `The person answered d3 in the decisions pane. Read it with decisions_get and act on it; don't ask again. A condition is part of the answer. Do not write decision records or other files about the answers unless the person asks.` Several: `The person answered d3, d4 and d7 in the decisions pane. Read each with decisions_get and act on them; ...` (same tail). With questions: `... and asked about d5. Read it with decisions_get and reply to the question in chat.` Only questions: `The person asked about d5 in the decisions pane. Read it with decisions_get and reply to the question in chat.`
  - `func AnswerPrompt(ds []*store.Decision) string`: the mod's block format, verbatim, used for the single-decision preview and for `decisions_get`'s answer section (Task 10), so Claude reads the same wording the mod sent.
  - `type Sender struct` with `Send(tab, session string, ds []*store.Decision) error`: writes each decision `heldFor = {tab, session, at}` (state stays `ready`), then calls `claude/deliver` with `id = "answers-<unix nanos>"`, and remembers which decision ids that delivery carries.
  - On `claude/delivered`: each carried decision gets `toldAt` (new field) and `heldFor` cleared; state stays `ready`. It becomes `sent` with `sentAt` when that tab's session reads it with `decisions_get` after `toldAt` (Task 10 calls `Sender.Read(id, session)`). The pane shows a told-but-unread answer as "Claude has been told, not read yet".
  - `decisions_list` shows a ready decision as `d3 [G] answered, read it with decisions_get: Title.`, so only `decisions_get` counts as reading.
  - On `claude/undelivered`: `heldFor` cleared, state stays `ready`, notice `N not sent: <tab closed | the session changed>. They are back to ready.`
  - On start: every decision with `heldFor` whose tab still has that Claude session is queued again; any other is cleared back to ready.
  - Receipt: at the next `claude/stop` for that tab after it becomes sent, `LastAssistantText(transcriptPath)` (the last `"type":"assistant"` line's text content), first non-empty line cut to 200 characters, appended as `{who: "receipt", seenByMain: true}`.
  - Held-answer display (d33): `Send` returns whether the tab's Claude is idle (`claude/state` last seen as anything but working); the pane says "Going with your next message in tab N" when it is.
- [ ] **Step 1: Write the failing tests**, porting `hooks/send.test.ts` (14) with `$.prompt.submit` replaced by a fake host, plus: `TestPointerText` (each wording above), `TestDeliveredMarksTold`, `TestGetAfterToldMarksSent`, `TestGetByOtherSessionDoesNotMarkSent`, `TestUndeliveredBackToReady`, `TestRestartRequeuesHeld` (a decision with `heldFor` and a fake host saying the tab's session matches gets `claude/deliver` on start), `TestRestartClearsStaleHeld`, `TestReceiptFromTranscript` (a testdata `.jsonl`).
- [ ] **Step 2–4.** **Step 5:** commit `Sending: answers go through claude/deliver and are marked sent when Claude reads them`.

### Task 10: The reading tools and the session record

**Files:**
- Create: `tools/search.go` (search, get, related, from `hooks/search.ts`), `tools/session.go` (`decisions_session` and link capture, from `hooks/session.ts`), tests; `schemas/decisions_search.json`, `decisions_get.json`, `decisions_related.json`, `decisions_session.json`
- Modify: `serve.go` (link capture on `claude/postToolUse`)

**Interfaces:**
- Consumes: `Sender.Read(id, session string)` (Task 9): `decisions_get` calls it for each decision it returns, so a told answer becomes sent when Claude reads it (d54). `decisions_get`'s answer section uses `AnswerPrompt`'s block wording.
- Produces: `func CaptureLinks(st *store.Store, session, transcriptPath string) error`: on each `claude/postToolUse` whose `toolName` is `Bash` or names an artifact publish, read the transcript's newest tool use and result and apply the mod's rules (session.ts:282). Reads only the bytes added since the last read of that transcript (keep the offset per session).
- Produces: `func CarryOver(st *store.Store, from, to string) error` (session.ts carryOver), called on `claude/sessionStart` with `source` `clear` or `resume` when the tab's previous session differs.
- [ ] **Step 1:** port `hooks/search.test.ts` (6) and `hooks/session.test.ts` (12); add `TestCaptureLinksFromTranscript`.
- [ ] **Step 2–4.** **Step 5:** commit `Tools: search, get, related and the session record`.

### Task 11: Discussion replies and the problem writer

**Files:**
- Create: `discuss/discuss.go`, `discuss/triage.go`, `discuss/problem.go`, `discuss/claude.go` (runs `claude -p`), tests
- Modify: `serve.go`

**Interfaces:**
- Produces: `type Runner interface { Quick(ctx context.Context, system, prompt string) (string, error); Fork(ctx context.Context, session, cwd, prompt string) (string, error) }`, the real one running `claude` and a fake for tests.
- Produces: `func Ask(d *store.Decision, question string, mode Mode)` with `Mode` one of `auto`, `main`, `fork`, `quick`, read from `settings.discussionReplies` in the plugin's `initialize` params (InOut's `settings.json` under `plugins.decisions`), default `auto`.
- Prompts, `TRIAGE_SYSTEM`, `PROBLEM_SYSTEM`, `contextFor`, `decisionText` and the reply placement rules: verbatim from `hooks/discuss.ts`, `hooks/triage.ts`, `hooks/problem.ts`. The fork prompt drops "You can't read project files in this reply, so if the question needs code, say so and stop.", since this fork can.
- Main mode: `claude/deliver` with `Pointer` (Task 9) naming the decision as asked about; the reply is the last assistant text at the `claude/stop` after `claude/delivered` names that delivery. Pending status is `queued` until delivered, then `waiting`; when the tab's Claude is idle the thread says "Goes with your next message in this tab".
- [ ] **Step 1:** port `hooks/discuss.test.ts` (32), `hooks/triage.test.ts` (13), `hooks/problem.test.ts` (13) against the fake `Runner` and a fake host.
- [ ] **Step 2–4.** **Step 5:** commit `Discussion replies: quick model, fork, main session and auto`.

### Task 12: Badges and the strip

**Files:**
- Create: `badges.go`, `badges_test.go`

**Interfaces:**
- Produces: `func Badge(waiting, held int) (text, style string)`: `"◆ 3"` style `needs-you` when decisions wait (d32); `"↗"` style `muted` when only held answers remain; `""` otherwise.
- Produces: `func Strip(waiting, ready, held int) string`: `"2 decisions waiting · prefix D"`, `"2 answers not sent · prefix D, then s"`, `"2 answers go with your next message"` (d33's reminder), joined with ` · ` when several apply; `""` when none.
- Counts are per tab: decisions whose `tab` is that tab and whose session is that tab's current Claude session. `serve` calls `tab/decorate` for `tab.badge` and `strip` on every change, and on start for every bar tab (`tabs/list`).
- [ ] **Step 1:** table tests for both functions, and `TestDecoratesOnAdd` with a fake host.
- [ ] **Step 2–4.** **Step 5:** commit `Badges and strip text`.

### Task 13: The pane: plumbing and the list

**Files:**
- Create: `panelsock.go` (from tally's, carrying per-window snapshots), `pane/model.go`, `pane/list.go`, `pane/style.go` (colours from the theme env, as tally's `paneConfigFrom`), `pane/keys.go`, tests
- Modify: `serve.go`

**Interfaces:**
- Produces: the pane connects to `$INOUT_PLUGIN_DATA/pane.sock`, says `{"window": $INOUT_PANEL_WINDOW}`, and receives `{"tab": string, "session": string, "decisions": [...], "session_record": {...}, "notice": string}` whenever anything it shows changes; it sends actions `{"do": "choose"|"condition"|"text"|"park"|"unpark"|"unsend"|"send"|"ask"|"hide"|"refresh", "id"?: string, ...}` and `serve` applies them through the same code the tools use.
- `serve` tracks each window's tab from `panel/opened` and `window/focus` (d36): each pane shows the decisions of the tab its own window is on.
- The list follows d31 and d44: the mod's list (`hooks/pane/list.tsx`) without the session card at the top; `S` opens the Session page. Grouping, order, headings, rows, idle and empty states, compact below 14 rows: as the mod's.
- [ ] **Step 1:** port `hooks/pane/list.test.tsx` (55, less the session-card cases), `sections.test.tsx` (10), `seen.test.ts` (5), `width.test.ts` (4) through Bubble Tea's `teatest` or by calling `View()` on a sized model; add `TestPaneFollowsItsWindowsTab` (two windows on different tabs get different snapshots).
- [ ] **Step 2–4.** **Step 5:** commit `Pane: socket, per-window tab and the list`.

### Task 14: The pane: a decision

**Files:**
- Create: `pane/decision.go`, `pane/field.go` (text boxes), `pane/decision_test.go`

**Interfaces:**
- Consumes: the actions in Task 13.
- Everything in `hooks/pane/decision.tsx`: header, options with cases, Something else, a question's answer box, the conversation block and ask box, and every key in its `decisionHints` (digits and the held `1`, `enter`, `a`, `c`, `u`, `t`, `o`, `r`, `m`, `b`, `p`, `s`, `h`).
- [ ] **Step 1:** port `hooks/pane/decision.test.tsx` (108) and `field.test.ts` (7).
- [ ] **Step 2–4.** **Step 5:** commit `Pane: the decision screen`.

### Task 15: The pane: thread, assumptions batch and send screens

**Files:**
- Create: `pane/thread.go`, `pane/batch.go`, `pane/send.go`, tests

**Interfaces:**
- As `hooks/pane/thread.tsx`, `hooks/pane/kinds.tsx` and the review screen in `hooks/pane/list.tsx:822`. The single-decision preview shows "Exactly what Claude gets:" from `AnswerPrompt` (Task 9). After `c`, when the tab's Claude is idle, the notice is "Sent. Claude gets them with your next message in tab N." (d33).
- [ ] **Step 1:** port `thread.test.tsx` (18), `kinds.test.tsx` (11), and the review and last-one cases of `list.test.tsx`.
- [ ] **Step 2–4.** **Step 5:** commit `Pane: thread, assumptions batch and sending`.

### Task 16: The pane: Session page

**Files:**
- Create: `pane/session.go`, `prchecks.go`, tests

**Interfaces:**
- As `hooks/pane/session-tab.tsx`, opened with `S` from the list (d44). PR checks run `gh pr view <url> --json state,title` with a 10 s limit, at most every 5 minutes per link. `r` delivers the mod's refresh text through `claude/deliver`.
- [ ] **Step 1:** port `session-tab.test.tsx` (11) with a fake `gh`.
- [ ] **Step 2–4.** **Step 5:** commit `Pane: Session page`.

### Task 17: Other sessions and closed ones

**Files:**
- Create: `resume.go`, `resume_test.go`

**Interfaces:**
- Resume adoption from `hooks/resume.ts`, triggered by `claude/sessionStart` with `source: resume` and by `claude/userPromptSubmit` (the prompt text carries the ids), not `turn.start`.
- The empty list's "Carry on from another session" rows (resume.ts:166).
- Answering a decision whose session has no open tab (d34): `serve` opens a tab with `tab/open` running `claude --resume <session>` in the decision's folder, in the decision's project, then `claude/deliver`s the answers to it with that session; they reach Claude at its SessionStart.
- [ ] **Step 1:** port `hooks/resume.test.ts` (8); add `TestAnswerClosedSessionOpensTab` with a fake host.
- [ ] **Step 2–4.** **Step 5:** commit `Other sessions, and answering a closed one`.

### Task 18: End to end

**Files:**
- Create in this repository (InOut): `internal/server/decisions_e2e_test.go`, behind the build tag `e2e` and skipped unless `DECISIONS_PLUGIN_DIR` points at a built plugin

**Interfaces:**
- Starts a server with `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` in `t.TempDir()`, blank `INOUT_SOCKET` and `INOUT_TAB_ID`, installs the plugin, opens a tab with a fake Claude (the existing test process in `internal/testprocs`), calls `decisions_add` through `plugin-tool`, answers through the pane's socket, sends, and checks a `PostToolUse` hook answer carries the answer prompt and the file ends `sent`.
- [ ] **Step 1:** write it; **Step 2:** run `DECISIONS_PLUGIN_DIR=~/inout-term-plugin-agent-decisions go test -tags e2e ./internal/server -run Decisions`; expect pass. **Step 3:** commit `test: decisions plugin end to end`.

### Task 17b: The plugin's own hooks

**Files:**
- Create: `hook.go` (`decisions hook`), `hook_test.go`; `main.go` gains the `hook` mode; the manifest gains `claude.hooks` and three `[[claudeHooks]]`: `PreToolUse` matcher `AskUserQuestion` timeout 5, `Stop` timeout 5, `SessionStart` timeout 5, each `command = ["bin/decisions", "hook"]`

**Interfaces:**
- Consumes: `store` (Task 7), `tools.List` text (Task 8). Reads the store directly; never contacts `serve`.
- PreToolUse `AskUserQuestion`: the mod's conversion (`hooks/integrate.ts:144-178`), decisions stored with `tab` from `INOUT_TAB_ID`, then prints `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Added to the decisions pane as d5-d6. The person will answer there and the answers arrive with a hook; carry on with other work."}}`. If the store can't be written, prints nothing, so the dialog goes ahead.
- Stop: unless `stop_hook_active` is true, reads the last assistant message from `transcript_path`; when the mod's question detector (`integrate.ts:52`) finds questions and the last user prompt didn't start `On decision N ·`, prints `{"decision":"block","reason":<NUDGE from integrate.ts:18>}`. Remembers the transcript offset it nudged at in `$INOUT_PLUGIN_DATA/nudged.json`, so one message is nudged once.
- SessionStart: `additionalContext` = the mod's list block (`Decisions pane, as at the start of this conversation (call decisions_list for the current list):\n` + the list for that session).
- `serve` notices decisions written by the hook through its store reads on the next `claude/postToolUse` or `claude/stop` for that tab, and redraws.
- [ ] **Step 1:** port `hooks/integrate.test.ts` (19, less the cases about the engine's note and rules section) against stdin and stdout.
- [ ] **Step 2–4.** **Step 5:** commit `Own hooks: AskUserQuestion into the pane, the nudge, and the list at the start`.

## Part C: the mod stands down

### Task 19: The mod stays out of InOut tabs with the plugin installed

**Files (in `~/claude-decisions`):**
- Modify: `hooks/register.tsx` (at `session.start`, before registering anything), `README.md`
- Test: `hooks/register.test.tsx`

**Interfaces:**
- `standDown(env, exists)`: true when `INOUT_TAB_ID` is set and `<INOUT_STATE_DIR, else ~/.local/share/inout>/plugins/decisions` exists (InOut's `paths.PluginDir`). When true the mod registers no tools, hooks, command, pane, band or status line.
- [ ] **Step 1:** tests: stands down with both; works with either missing.
- [ ] **Step 2–4.** **Step 5:** commit in that repository `Stand down inside InOut when its decisions plugin is installed`.
