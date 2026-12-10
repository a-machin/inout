# Decisions revamp Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Answers sent from InOut's decisions pane show up as a visible turn in the tab's Claude straight away, "not sent" stops counting handed-over answers, ctrl+shift+d opens the pane from anywhere, and the old Claude Code mod stands down in InOut tabs.

**Architecture:** InOut's server gains a long-lived `deliveries-watch` connection per Claude session. A small Claude Code mod that InOut embeds and puts on every tab's `CLAUDE_CODE_PLUGIN_DIRS` holds that connection open through `inout deliveries watch`, submits each visible delivery with `$.prompt.submit`, and acks it. Deliveries not flagged visible, or for tabs with no watcher, keep using the hook route.

**Tech Stack:** Go (InOut, decisions plugin), TypeScript Claude Code mod API 2.1.339 (`claude plugin test`).

**Spec:** `docs/superpowers/specs/2026-12-09-decisions-revamp-design.md`

## Global Constraints

- Three repos, each on its own branch `decisions-revamp` in its own worktree. Never edit `/Users/aaronmachin/inout`, `/Users/aaronmachin/inout-term-plugin-agent-decisions` (the live installed plugin is a symlink to it; its `bin/decisions` must not be rebuilt) or `~/claude-decisions` in place:
  - InOut: `/Users/aaronmachin/inout-decisions-revamp`
  - Decisions plugin: `git -C /Users/aaronmachin/inout-term-plugin-agent-decisions worktree add ../inout-term-plugin-agent-decisions-revamp -b decisions-revamp`
  - Old mod: `git -C ~/claude-decisions worktree add ~/claude-decisions-revamp -b decisions-revamp`
- Nothing runs against A's live InOut: tests use `setup(t)` (temporary `INOUT_STATE_DIR`/`INOUT_CONFIG_DIR`). No `make install`, no `inout restart`.
- No push, PR, merge or mod release without A's yes.
- Never use bare `git stash`.
- Op names are hyphenated like the existing ones: `deliveries-watch`, `deliveries-ack` (the spec's `deliveries/watch` is the same thing).
- Copy: the plugin's prompt text names `mcp__inout__decisions_get`. Key `ctrl+shift+d`. UK English, no em-dashes in user-facing text.
- Run `make test` and `make lint` in InOut, `go test ./...` in the plugin, `claude plugin test .` in each mod before each commit that touches them.

## Review Focus

1. **`/clear` mid-flight**: the watcher is for the old session id, a delivery for the new one arrives. Expect: the mod re-watches with the new id from `session.load`, and text for the old session comes back as undelivered (answers back to ready). Test in Task 3 and Task 5.
2. **Watcher dies or InOut restarts**: the mod's child exits. Expect: the mod re-spawns after a short wait, and anything queued meanwhile goes by hooks. Test in Task 5 (re-spawn) and Task 2 (watcher gone means hook route).
3. **Submit dropped** (A pressed Esc so a Stop stands): expect `ack --back`, answers back to ready, strip says not sent again. Test in Task 5 and Task 2.
4. **Two Claude sessions' watchers for one tab** (a float over a tab, or a stale child after `/clear`): expect the newest watcher for the tab's current session wins and the old one is closed. Test in Task 2.
5. **Claude Code without the mod API, or the mod not loaded**: no watcher ever connects. Expect today's hook behaviour exactly. Covered by existing deliver tests staying green (Task 2).

---

### Task 0: Branches and baseline

- [ ] **Step 1:** In InOut: commit the spec and this plan (`docs: decisions revamp design and plan`), then `git rebase main` (main now has the projects-in-tab-list merge). Run `make test`: expected all ok.
- [ ] **Step 2:** Create the two worktrees in Global Constraints. In the plugin worktree run `go test ./...`: expected one failure, `TestCOpensClaudesCallsAndTellsServeALookWasHad`. In the old mod worktree run `claude plugin test .`: expected all pass.

### Task 1: Spike, when does `$.prompt.submit` settle (throwaway)

**Files:** Create `/private/tmp/claude-501/s/363987273793/scratchpad/submit-spike/` (`.claude-plugin/plugin.json`, `hooks/hooks.json`, `hooks/register.tsx`). Not committed.

- [ ] **Step 1:** The spike mod, on `session.start`, starts `$.clock.every(20000, ...)` that calls `$.prompt.submit({ text: 'spike <n>: reply with just ok' })` and appends to `<scratchpad>/submit-spike/log.txt` the time of the call, the time it settles, and the result (`JSON.stringify`) or the error. Also log `session.state` changes and `turn.start`/`turn.complete` times.
- [ ] **Step 2:** Open a shell tab of your own (`new_tab`, group "Decisions revamp") and run `claude --plugin-dir <spike folder>` there. Let it fire once while idle. Then send it a long task (`send_to_tab`: "count slowly to 30 using bash sleep 1 between each") so the next submit lands mid-turn. Then press Esc during a queued submit to try for a `drop`.
- [ ] **Step 3:** Write the findings at the top of the spike's `log.txt` and in the forum (`note`): idle settle time, mid-turn settle (at queue or at turn start or turn end), whether Esc gives `{ drop }` or a rejection. Close the tab.
- [ ] **Step 4:** Decide the ack moment for Task 5 from the findings: if it settles at queue or turn start, ack on settle; if only at turn end, ack on the first `turn.start` after the submit. Note the choice in Task 5's step 3 before starting it.

### Task 2: Server, visible deliveries go to a watcher

**Files:**
- Modify: `internal/server/deliver.go` (delivery struct :24, params :105-110, build :128, add routing after :129)
- Create: `internal/server/watch.go` (watcher registry and the two ops)
- Modify: `internal/server/server.go` (a `watchers` field beside `deliveries` :304; register ops), `internal/server/client.go:121-131` (keep a `deliveries-watch` connection open)
- Test: `internal/server/watch_test.go`

**Interfaces:**
- Produces:
  - Op `deliveries-watch`, args `{"session": string}`, caller = tab id. The connection stays open; the server writes one `protocol.Message{Type: "delivery", Data: {"id","plugin","text"}}` per visible delivery, after an initial `{Type:"watching"}`.
  - Op `deliveries-ack`, args `{"id": string, "plugin": string, "went": bool}`, caller = tab id, reply `{}`.
  - `went=true` sends `claude/delivered` `{tab, session, ids, event: "prompt"}`; `went=false` sends `claude/undelivered` `{tab, ids, reason: "dropped"}`.
  - `claude/deliver` params gain `Visible bool \`json:"visible"\``, and its reply becomes `{"watching": bool}`: true when the item went to a watcher.

- [ ] **Step 1: Write the failing tests** in `watch_test.go`, using `runServer`/`dial` for a real socket and `installFake`/`heard` for the plugin side:
  - `TestVisibleDeliveryGoesToTheWatcherAtOnce`: watcher on tab T for session S; `claude/deliver {tab:T, id:"a", text:"x", session:S, visible:true}` replies `{"watching":true}`; the watcher reads a `delivery` with id "a" within 1s; no hook has run. With no watcher the reply is `{"watching":false}`.
  - `TestAckWentSendsDelivered`: after that, `deliveries-ack {id:"a", plugin:"decisions", went:true}`; `heard(msgs,"claude/delivered")[0]` has `event:"prompt"`, `ids:["a"]`, `session:S`.
  - `TestAckBackSendsUndelivered`: `went:false` gives `claude/undelivered` with `reason:"dropped"`.
  - `TestHiddenDeliveryWaitsForAHook`: same with `visible:false`; the watcher gets nothing; `hookReply(PostToolUse)` hands it over as today.
  - `TestNoWatcherMeansHookRoute`: visible with no watcher; a hook hands it over.
  - `TestWatcherGoneFallsBackToHooks`: watcher connects then closes; a visible delivery afterwards goes by hook.
  - `TestDeliveryQueuedBeforeWatcherIsSentWhenItConnects`: queue visible, then connect the watcher; it receives it.
  - `TestWatcherForAnOldSessionGetsNothing`: watcher for S1, tab's current session S2 (via the record), delivery for S2 waits for a hook; the S1 watcher is closed by the server.
  - `TestNewWatcherReplacesTheOld`: two watchers for T/S; the first connection is closed, the second receives.
  - `TestUnackedDeliveryComesBackWhenTheWatcherGoes`: watcher receives "a", closes without ack; "a" goes back in the queue for the hook route (not lost, not delivered twice).
- [ ] **Step 2:** `go test ./internal/server -run 'Watch|Ack|Visible|Hidden|NoWatcher|Unacked' -race`: expected FAIL (ops unknown).
- [ ] **Step 3:** Implement. `watch.go`: `type watchers struct{ mu sync.Mutex; byTab map[string]*watcher }`, `type watcher struct{ session string; out chan delivery; done chan struct{} }`, and `sent map[tab][]delivery` for handed-to-watcher but unacked items. In `client.handle` special-case `m.Op == "deliveries-watch"` before the call path: register, write `watching`, then loop writing from `out` with the client's encoder (no 1s deadline per write beyond the existing writer's) until the connection or `done` closes; on exit, put unacked items back in `deliveries` for the tab. "Current session" uses the same order as `handOver` (`e.SessionID` is absent here, so `t.Record.Claude.ID`, then `t.Record.ClaudeSession`); a watcher whose session isn't current is refused with an error message and closed. In `claude/deliver`, after `add`, if `p.Visible` and a current watcher exists, move the item from `deliveries` to that watcher. Floats map to their owner tab as `add` does.
- [ ] **Step 4:** Run step 2's command: expected PASS. Then `make test` and `make lint`: expected ok.
- [ ] **Step 5:** Commit `feat(deliver): visible deliveries go straight to a watching Claude session`.

### Task 3: CLI, `inout deliveries watch|ack`

**Files:**
- Create: `internal/cli/deliveries.go`, `internal/cli/deliveries_test.go`
- Modify: `cmd/inout/main.go:38-99` (case "deliveries"), `internal/cli/help.go:150` (`internalCommands`), `internal/client/call.go` (add `Watch`)

**Interfaces:**
- Consumes: Task 2's ops.
- Produces:
  - `func Deliveries(args []string, stdout, stderr io.Writer, env func(string) string) int`
  - `inout deliveries watch --session <id>`: prints one JSON line per delivery, `{"id","plugin","text"}`, exits 0 when the server closes the connection, 1 on error. Tab from `callerTab(env)`.
  - `inout deliveries ack --plugin <p> --went|--back <id>`.
  - `func Watch(ctx context.Context, caller string, args any, each func(json.RawMessage) error) error` in `internal/client`.

- [ ] **Step 1: Write the failing tests:** `TestDeliveriesAckWent`/`Back` with `answering(...)` assert op `deliveries-ack`, caller "3", args `{"id":"a","plugin":"decisions","went":true|false}`; `TestDeliveriesNeedsATab` (no `INOUT_TAB_ID` gives exit 1 and a message); `TestDeliveriesWatchPrintsLines` against `runServer` with a queued visible delivery prints exactly one line `{"id":"a","plugin":"decisions","text":"x"}`; `TestHelpListsEveryCommand` stays green.
- [ ] **Step 2:** `go test ./internal/cli -run 'Deliveries|Help'`: expected FAIL.
- [ ] **Step 3:** Implement `Deliveries` like `Tab`'s sub-verb switch, using `failer` and `callerTab`; `client.Watch` dials like `Call`, sends the call, then loops `protocol.NewDecoder(nc).Next()`, passing each `delivery` message's `Data` to `each`.
- [ ] **Step 4:** Step 2's command: PASS. `make test`, `make lint`: ok.
- [ ] **Step 5:** Commit `feat(cli): inout deliveries watch and ack`.

### Task 4: The InOut Claude plugin, shipped and on every tab

**Files:**
- Create: `internal/claudeplugin/claudeplugin.go` (`//go:embed all:plugin`), `internal/claudeplugin/claudeplugin_test.go`
- Create: `internal/claudeplugin/plugin/.claude-plugin/plugin.json` (`{"name":"inout","version":"0.1.0","description":"Puts what InOut sends to this tab into the session as a prompt."}`), `plugin/hooks/hooks.json` (`{"modules":["./register.tsx"]}`), `plugin/hooks/register.tsx` (empty `register` for now; Task 5 fills it)
- Modify: `internal/server/server.go:60` (install at start, beside `roles.InstallBuiltins`), `internal/holder/holder.go:95-106`, `internal/holder/holder_test.go:236`

**Interfaces:**
- Produces: `func Install(dir string) error` (writes the embedded tree to `dir`, replacing files whose content differs, removing files the embed no longer has), `func Dir() string` = `filepath.Join(paths.StateDir(), "claude-plugin")`. `programEnv` adds `CLAUDE_CODE_PLUGIN_DIRS=<Dir()>`, appended with `:` to any value already in the base env (and not added twice).

- [ ] **Step 1: Failing tests:** `TestInstallWritesThePlugin` (files exist with embedded content), `TestInstallReplacesChangedFiles`, `TestInstallRemovesStaleFiles`; in holder, `TestProgramEnvironmentRules` updated to expect `CLAUDE_CODE_PLUGIN_DIRS=<dir>`, and `TestProgramEnvKeepsExistingPluginDirs` (`CLAUDE_CODE_PLUGIN_DIRS=/a` in base gives `/a:<dir>`; base already containing `<dir>` gives it once).
- [ ] **Step 2:** `go test ./internal/claudeplugin ./internal/holder`: FAIL.
- [ ] **Step 3:** Implement; call `claudeplugin.Install(claudeplugin.Dir())` in `run()` and log, not fail, on error.
- [ ] **Step 4:** Step 2's command PASS; `claude plugin validate internal/claudeplugin/plugin`: ok; `make test`, `make lint`: ok.
- [ ] **Step 5:** Commit `feat(claude): InOut ships a Claude plugin and puts it on every tab`.

### Task 5: The mod, watch and submit

**Files:**
- Modify: `internal/claudeplugin/plugin/hooks/register.tsx`
- Create: `internal/claudeplugin/plugin/hooks/watch.ts` (line buffer, submit, ack), `watch.test.ts`, `register.test.tsx`

**Interfaces:**
- Consumes: Task 3's CLI (`inout` from PATH; line shape `{"id","plugin","text"}`), Task 1's ack moment.
- Produces: `export function splitLines(buf: string, chunk: string): { lines: string[]; rest: string }`, `export async function deliver($, line: Delivery): Promise<'went' | 'back'>`, `export async function watchLoop($, session: string, signal: AbortSignal): Promise<void>`.

- [ ] **Step 1: Failing tests** (`claude-code/testing`, fakes as in `~/claude-decisions/hooks/register.test.tsx`):
  - `splitLines` joins pieces split mid-line and keeps the remainder.
  - `outside InOut it does nothing`: `env.get` gives undefined for `INOUT_TAB_ID`; no `process.spawn` call.
  - `in a tab it watches with the session id`: spawn argv is `["inout","deliveries","watch","--session","s1"]`.
  - `a delivery is submitted and acked went`: the fake spawn yields one line; `prompt.submit` sees its text; the next `process.run` argv is `["inout","deliveries","ack","--plugin","decisions","--went","a"]`.
  - `a dropped submit is acked back`: fake `prompt.submit` returns `{ drop: 'stop' }`; ack has `--back`.
  - `a failed submit is acked back`: fake rejects.
  - `after /clear it watches the new session`: fire `session.load` resolving `{ id: 's2' }`; a new spawn with `s2`, the old loop aborted.
  - `it re-spawns when the watcher exits`: fake spawn returns `{code:1}` once; with `mock.clock`, a second spawn after 2s.
- [ ] **Step 2:** `claude plugin test internal/claudeplugin/plugin`: FAIL.
- [ ] **Step 3:** Implement. `register` registers `session.start` and `session.load`; in each, `await $.env.get('INOUT_TAB_ID')` and return if empty; start `watchLoop` with `void`, never awaited in the hook. Submit with `void $.prompt.submit({ text }).then(...)`; treat `'drop' in result` as back. Ack moment per Task 1. One delivery at a time, in order. Re-spawn wait 2s, capped at 30s with doubling.
- [ ] **Step 4:** Step 2's command PASS; `tsc -p internal/claudeplugin/plugin` (if it has a tsconfig, else `claude plugin validate`): ok; `make test`: ok (embed picks up the files).
- [ ] **Step 5:** Commit `feat(claude): the InOut plugin submits what the pane sends as a prompt`.

### Task 6: Decisions plugin, visible flag and pointer text

Repo: plugin worktree.

**Files:** Modify `deliver/deliver.go:240`, `deliver/pointer.go:21-40`; Test `deliver/deliver_test.go` (`TestPointer` :18, new tests beside `TestNoteDeliversPlainText` :751).

- [ ] **Step 1: Failing tests:** `TestAnswersAreSentVisible` (`r.answered` then `Send`; `delivers()[0]["visible"] == true`); `TestNoteIsNotVisible` (no `visible` key); `TestPointer` strings now say `mcp__inout__decisions_get` everywhere they said `decisions_get`.
- [ ] **Step 2:** `go test ./deliver`: FAIL.
- [ ] **Step 3:** `params["visible"] = true` in `queue`; replace `decisions_get` with `mcp__inout__decisions_get` in `pointer`.
- [ ] **Step 4:** `go test ./...`: PASS except the known date test.
- [ ] **Step 5:** Commit `feat(deliver): answers go as visible prompts and name InOut's decisions_get`.

### Task 7: Decisions plugin, handed over counts as sent (d90)

**Files:** Modify `pane/send.go:10-15` (signature), every caller (`panes.go:57`, `around.go:432`, `paneact.go:95`, `panes.go:175`, `pane/decision.go:1016`, `pane/list.go:708`); Test: flip `paneact_test.go:300` and `:320`, `pane/calls_test.go:106`.

**Interfaces:** `func ReadyToSend(state string, held, told bool) bool { return state == "ready" && !held && !told }`, told = `ToldAt != nil`.

- [ ] **Step 1: Tests:** rename and flip: `TestSendSkipsAnswersClaudeWasHanded` (told answer not in the sent ids), `TestAToldAnswerIsNotCountedOrSentAgain` (strip ready count 0; `s` says "Nothing to send."), `TestAnAnswerClaudeWasHandedIsNotReadyToSendAgain`. Add `TestClearStillCarriesToldAnswersOver`: told to session S, the tab moves to S2, the answer goes back to ready (existing carry-over at `deliver.go:460-475`) and counts again.
- [ ] **Step 2:** `go test ./...`: FAIL on those.
- [ ] **Step 3:** Add the `told` argument at every caller; update the comment at `pane/send.go:10-14`.
- [ ] **Step 4:** `go test ./...`: PASS except the date test.
- [ ] **Step 5:** Commit `fix(pane): an answer handed to Claude no longer counts as not sent`.

### Task 8: Decisions plugin, ctrl+shift+d, no silent s, notices, date test

**Files:** `inout-plugin.toml` (`[[keys]]`), `around.go:42-53`, `deliver/deliver.go:169,206` (`Send` and `queue` return `watching bool` alongside `idle`), `paneact.go:217` (`sendNotice`), `pane/send.go:33-35`, `pane/model.go:314-318`, `pane/every.go:60-73`, `panes.go:168-177`, `pane/calls_test.go:25`; tests `manifest_test.go:70-72`, `around_test.go:39-41,421`, `pane/model_test.go:267`, `pane/every_test.go`.

- [ ] **Step 1: Failing tests:**
  - manifest: `len(m.Keys) == 2`, second key `ctrl+shift+d` to `decisions.pane`, `group = "Claude"`, `label = "decisions"`.
  - `Strip`: `"2 decisions waiting · ctrl+shift+d"`, `"1 answer not sent · ctrl+shift+d, then s"`.
  - `sendNotice`: `Send` returns whether `claude/deliver` replied `watching:true` (Task 2). Watching: `"Sent 2 answers to tab 3."` (the visible prompt in that tab is the confirmation). Not watching: today's wording ("Claude reads them now" when working, "with your next message in tab 3" when idle).
  - `TestSWithNoTabSaysSo`: status `"This pane isn't on a Claude tab, so there's nowhere to send."`
  - `TestEverySSendsAnOpenTab` (replaces the "no actions on an open tab" assert): `Action{Do:"send", Session: "<open session>"}`.
  - every view counts `Ready` for open tabs, and the row says `"· 2 ready, s sends"` for them.
  - Date test: `callsSnapshot` uses `now.Add(-2*time.Hour)`; header asserts `HH:MM` of that.
- [ ] **Step 2:** `go test ./...`: FAIL on those.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./...`: all PASS (date test included).
- [ ] **Step 5:** Commit `feat(pane): ctrl+shift+d, s always says what happened, every-session s sends open tabs`.

### Task 9: Old mod stands down in InOut tabs

Repo: `~/claude-decisions-revamp`.

**Files:** `hooks/register.tsx:45-276`, `hooks/register.test.tsx`, `.claude-plugin/plugin.json`, `.claude-plugin/marketplace.json` (version 0.6.0 to 0.7.0).

- [ ] **Step 1: Failing tests:** `in an InOut tab with InOut's decisions plugin it stands down` (`mock.env` with `INOUT_TAB_ID=3`, `HOME=/home/test`, `fs.exists('/home/test/.local/share/inout/plugins/decisions')` true): after start, no tools registered, no `/decisions` command, band render passes through to `next`. `in an InOut tab without the plugin it runs` (exists false): tools as today. Existing tests unchanged (they answer `env.get` for every name, so check they still pass: exists is false there).
- [ ] **Step 2:** `claude plugin test .`: FAIL.
- [ ] **Step 3:** In `session.start`, check `INOUT_TAB_ID` and the folder before anything else and set a module flag `isStoodDown`; when set, skip registering the command and tools, and every other hook and `ui.render` calls `next(e)` straight away. (`register` gets no `$`, so the check can't live there.)
- [ ] **Step 4:** `claude plugin test .`: PASS.
- [ ] **Step 5:** Commit `feat: stand down inside InOut tabs when InOut's decisions plugin is installed` and bump the version in both files.

### Task 10: End to end in an isolated InOut

- [ ] **Step 1:** Build InOut to `bin/inout` in the worktree and the plugin worktree's `bin/decisions`. In a shell tab of your own, start an isolated InOut server with `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` under the scratchpad, the plugin worktree installed into it (`inout plugin install <plugin worktree>`), inside tmux as the projects-in-tab-list session did.
- [ ] **Step 2:** In it, open a Claude tab; have that Claude add a test decision; open the pane with ctrl+shift+d; answer; press s. Expected: within a few seconds a "Prompt from the inout plugin" turn in that Claude naming `mcp__inout__decisions_get`; the strip no longer says "not sent"; the decision file ends `sent` after Claude reads it. Capture the tmux pane text as evidence.
- [ ] **Step 3:** Repeat with Claude mid-turn (expect the prompt after the turn) and after `/clear` (expect the new session to get it).
- [ ] **Step 4:** Press ctrl+shift+d again from the pane: it hides and the keys go back to the tab. From a shell tab: it opens.
- [ ] **Step 5:** Stop the isolated server, close your tabs. Post the evidence to the forum (`status`, affects main).
