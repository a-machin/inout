# Decisions revamp, part 1: sending you can see - Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Refreshed on 9 Dec by workstream 1A (`1A1 Sending you can see`) after the project was split. It covers part 1 of the design only. Line numbers checked against main (InOut `cd6fe91`, plugin `ccee341`, old mod `main`).

**Goal:** Answers sent from InOut's decisions pane show up as a visible prompt in the tab's Claude straight away, whether Claude is idle or mid-turn; "not sent" stops counting answers already handed to Claude; `s` never does nothing silently; and the old Claude Code mod stands down in InOut tabs.

**Architecture:** InOut's server gains a long-lived `deliveries-watch` connection per Claude session. A small Claude Code mod (`inout`) that InOut embeds and puts on every tab's `CLAUDE_CODE_PLUGIN_DIRS` holds that connection open through `inout deliveries watch`, submits each visible delivery with `$.prompt.submit`, and acks it. Deliveries not flagged visible, or for tabs with no watcher, keep using the hook route.

**Tech Stack:** Go (InOut, decisions plugin), TypeScript Claude Code mod API (spiked on 2.1.340; `claude plugin test`).

**Spec:** `docs/superpowers/specs/2026-12-09-decisions-revamp-design.md`, "1. Sending you can see". The project brief is `~/.local/share/inout/projects/decisions-revamp/briefs/1A-sending.md`.

## Global Constraints

- Three repos, each on its own branch in its own worktree. Never edit the main checkouts in place (the plugin's is A's live install; its `bin/decisions` must not be rebuilt):
  - InOut: `/Users/aaronmachin/inout-dr-sending`, branch `dr-sending`
  - Decisions plugin: `/Users/aaronmachin/inout-term-plugin-agent-decisions-dr-sending`, branch `dr-sending`
  - Old mod: `/Users/aaronmachin/claude-decisions-dr-sending`, branch `ws/dr-sending` (off `main`, not the checked-out branch)
- Nothing runs against A's live InOut: tests use `setup(t)` (temporary `INOUT_STATE_DIR`/`INOUT_CONFIG_DIR`). No `make install`, no `inout restart`.
- No push, PR, mod release or merge into main without A's yes on the 1A tab.
- Never use bare `git stash`.
- Op names are hyphenated like the existing ones: `deliveries-watch`, `deliveries-ack` (the design's `deliveries/watch` is the same thing).
- Copy: the pointer text names `mcp__inout__decisions_get`. UK English, no em-dashes in user-facing text. No new key bindings: ctrl+shift+d and the strip text naming it belong to 2D (Overlay).
- Before each commit: `make test` and `make lint` in InOut; `go test ./...` and `go vet ./...` in the plugin; `claude plugin test .`, `claude plugin validate .` and `tsc -p .` in the old mod; `claude plugin test` and `claude plugin validate` on `internal/claudeplugin/plugin`.
- Commits: InOut `feat|fix|docs|test(area): plain sentence`; plugin a plain sentence; old mod small imperative commits.

## Spike findings (Task 1, done)

From `/private/tmp/claude-501/s/442293143410/scratchpad/submit-spike/log.txt` (Claude Code 2.1.340):

- `CLAUDE_CODE_PLUGIN_DIRS=<dir>` loads a mod.
- Idle: the row "Prompt from the <name> plugin" appears and the text runs as its own turn. `$.prompt.submit` settles 300-500ms after the call, before `turn.start`, with `{text, origin:{kind:"plugin", name}}`.
- Mid-turn: the row appears straight away; the promise settles when the running turn ends, before the next `turn.start`. Several queued submits run as one turn.
- A draft in the prompt box is left alone and not sent with the submit.
- `/clear` fires no `session.start`. `session.load` fires and its `next()` resolves to `{id: <new id>}`; `session.end` (reason `clear`) carries the old id.
- Not established: whether a real Esc drops a queued submit. `$.turn.abort` didn't. Task 10 tests a real Esc.

Decisions taken from it (in A's pane, recommendation built unless A overrules):
- d150: ack when the submit settles (mid-turn, at the end of the running turn). Until then the strip shows the answer as queued, which it already does for held answers. The ack still lands before the Stop of the turn that reads it, which question reply capture needs.
- d151: don't hold off while A has a draft.

## Review Focus

1. **`/clear` mid-flight**: the watcher is for the old session id, a delivery for the new one arrives. Expect: the mod re-watches with the id from `session.load`'s `next()`, and text for the old session comes back as undelivered (answers back to ready, then the plugin's `/clear` carry-over moves them). Test in Task 2 and Task 5.
2. **Watcher dies or InOut restarts**: the mod's child exits. Expect: the mod re-spawns after a short wait, and anything queued meanwhile goes by hooks. Test in Task 5 (re-spawn) and Task 2 (watcher gone means hook route).
3. **Submit dropped or rejected**: expect `ack --back`, answers back to ready, the strip says not sent again. Test in Task 5 and Task 2.
4. **Two watchers for one tab** (a float over a tab, or a stale child after `/clear`): the newest watcher for the tab's current session wins and the old one is closed. Test in Task 2.
5. **Claude Code without the mod API, or the mod not loaded**: no watcher ever connects. Expect today's hook behaviour exactly. Covered by the existing deliver tests staying green (Task 2).
6. **Told counts as sent everywhere A looks**: strip, pane list, decision page, every-session view, `s`, reopen. Test in Task 7.

## Which tasks can run at once

Three groups, one per repo, independent of each other: InOut (Tasks 2-5, in order; Task 4 doesn't need 2-3), plugin (Tasks 6-8, in order: they share files), old mod (Task 9). Task 10 needs all of them. Under d100 each task is one subagent with a review before the next task in the same group starts.

No task depends on another workstream. 1B may ask for a line in `deliver/pointer.go` asking Claude to call `decisions_outcome`; add it when asked.

---

### Task 0: Baseline

- [ ] **Step 1:** In each worktree, confirm the branch is off its main's tip.
- [ ] **Step 2:** Baseline: InOut `make test`, `make lint`: expected ok. Plugin `go test ./...`: expected one failure, `TestCOpensClaudesCallsAndTellsServeALookWasHad` (date-dependent, fixed in Task 8); `go vet ./...` ok. Old mod `claude plugin test .`, `validate`, `tsc -p .`: expected ok. Record anything else that fails as baseline, not breakage.

### Task 1: Spike (done)

See "Spike findings" above. Nothing committed.

### Task 2: Server, visible deliveries go to a watcher

Repo: InOut.

**Files:**
- Modify: `internal/server/deliver.go` (delivery struct :24, params :105-110, `add` :129-131, closed-tab recheck :134-143, reply :144; floats map to their owner at :121-124; `handOver` :155-209 picks the current session at :165-176)
- Create: `internal/server/watch.go` (watcher registry and the two ops)
- Modify: `internal/server/server.go` (a `watchers` field beside `deliveries` :304; `deliveries-ack` registered beside the deliver methods, `registerDeliverMethods` deliver.go:103), `internal/server/client.go` (`handle` :121; the call branch :125-132 answers once and drops the connection, so `deliveries-watch` is special-cased before it)
- Test: `internal/server/watch_test.go`

**Interfaces:**
- Produces:
  - Op `deliveries-watch`, args `{"session": string}`, caller = tab id. The connection stays open. The server writes `protocol.Message{Type: "watching"}` first, then one `protocol.Message{Type: "delivery", Data: {"id","plugin","text"}}` per visible delivery. On refusal (session not current) it writes one error message and closes.
  - Op `deliveries-ack`, args `{"id": string, "plugin": string, "went": bool}`, caller = tab id, reply `{}`.
  - `went=true` sends `claude/delivered` `{tab, session, ids, event: "prompt"}`; `went=false` sends `claude/undelivered` `{tab, ids, reason: "dropped"}` (both today's messages, :204 and :98).
  - `claude/deliver` params gain `Visible bool \`json:"visible"\``. Its reply becomes `{"queued": true, "watching": bool}` (design: `watching` added beside `queued`): true when the item went to a watcher.

- [ ] **Step 1: Write the failing tests** in `watch_test.go`, using `runServer` (server_test.go:43) and `dial` (:110) for a real socket, `installFake` (plugins_test.go:34) and `heard` (:112) for the plugin side, and `hookReply` (deliver_test.go:163) for the hook route:
  - `TestVisibleDeliveryGoesToTheWatcherAtOnce`: watcher on tab T for session S; `claude/deliver {tab:T, id:"a", text:"x", session:S, visible:true}` replies `{"queued":true,"watching":true}`; the watcher reads `watching` then a `delivery` with id "a" within 1s; no hook has run. With no watcher the reply is `{"queued":true,"watching":false}`.
  - `TestAckWentSendsDelivered`: after that, `deliveries-ack {id:"a", plugin:"decisions", went:true}`; `heard(msgs,"claude/delivered")[0]` has `event:"prompt"`, `ids:["a"]`, `session:S`.
  - `TestAckBackSendsUndelivered`: `went:false` gives `claude/undelivered` with `reason:"dropped"`.
  - `TestHiddenDeliveryWaitsForAHook`: same with `visible:false`; the watcher gets nothing; `hookReply(PostToolUse)` hands it over as today.
  - `TestNoWatcherMeansHookRoute`: visible with no watcher; a hook hands it over.
  - `TestWatcherGoneFallsBackToHooks`: watcher connects then closes; a visible delivery afterwards goes by hook.
  - `TestDeliveryQueuedBeforeWatcherIsSentWhenItConnects`: queue visible, then connect the watcher; it receives it.
  - `TestWatcherForAnOldSessionGetsNothing`: watcher for S1, tab's current session S2 (via the record); the S1 watcher is refused and closed; a delivery for S2 waits for a hook.
  - `TestNewWatcherReplacesTheOld`: two watchers for T/S; the first connection is closed, the second receives.
  - `TestUnackedDeliveryComesBackWhenTheWatcherGoes`: watcher receives "a", closes without ack; "a" goes back in the queue for the hook route (not lost, not delivered twice).
  - `TestDeliveryToAFloatGoesToItsOwnersWatcher`: `claude/deliver` with a float's tab id reaches the owner tab's watcher.
- [ ] **Step 2:** `go test ./internal/server -run 'Watch|Ack|Visible|Hidden|NoWatcher|Unacked|Float' -race`: expected FAIL (ops unknown).
- [ ] **Step 3:** Implement. `watch.go`: `type watchers struct{ mu sync.Mutex; byTab map[string]*watcher; sent map[string][]delivery }`, `type watcher struct{ session string; out chan delivery; done chan struct{} }`. In `client.handle` special-case `m.Op == "deliveries-watch"` before the call path: check the session is current, register, write `watching`, then loop writing from `out` until the connection or `done` closes (copy the window client's writer pattern, `c.write` client.go:880 and `c.send` :831, rather than `answer`'s 1s deadline); on exit, put unacked items back in `deliveries` for the tab. "Current session" uses `handOver`'s order without `e.SessionID`: `t.Record.Claude.ID`, then `t.Record.ClaudeSession`. In `claude/deliver`, after the closed-tab recheck and before the reply, if `p.Visible` and a current watcher exists, move the item from `deliveries` to that watcher. A new watcher for a tab closes the old one.
- [ ] **Step 4:** Run step 2's command: expected PASS. Then `make test` and `make lint`: expected ok.
- [ ] **Step 5:** Commit `feat(deliver): visible deliveries go straight to a watching Claude session`.

### Task 3: CLI, `inout deliveries watch|ack`

Repo: InOut. Needs Task 2.

**Files:**
- Create: `internal/cli/deliveries.go`, `internal/cli/deliveries_test.go`
- Modify: `cmd/inout/main.go` (switch :38, add `case "deliveries"` before `default` :98), `internal/cli/help.go` (`internalCommands` :151-159), `internal/client/call.go` (add `Watch` beside `Call` :36-81)

**Interfaces:**
- Consumes: Task 2's ops.
- Produces:
  - `func Deliveries(args []string, stdout, stderr io.Writer, env func(string) string) int`
  - `inout deliveries watch --session <id>`: prints one JSON line per delivery, `{"id","plugin","text"}`, exits 0 when the server closes the connection, 1 on error or refusal (message on stderr). Tab from `callerTab(env)` (tab.go:281).
  - `inout deliveries ack --plugin <p> --went|--back <id>`.
  - `func Watch(ctx context.Context, caller string, op string, args any, each func(protocol.Message) error) error` in `internal/client`.

- [ ] **Step 1: Write the failing tests:**
  - `TestDeliveriesAckWent` / `TestDeliveriesAckBack` with `answering(...)` (look_test.go:18): op `deliveries-ack`, caller "3", args `{"id":"a","plugin":"decisions","went":true|false}`.
  - `TestDeliveriesNeedsATab`: no `INOUT_TAB_ID` gives exit 1 and a message.
  - `TestDeliveriesWatchPrintsLines`: internal/cli has no `runServer`, so swap a package var `watch` (as `answering` swaps `call`, hook.go:70) for a fake that yields one `delivery` message; stdout is exactly `{"id":"a","plugin":"decisions","text":"x"}\n`.
  - `TestWatchReadsUntilClosed` in `internal/client` against a fake socket server like `fakeServer` (call_test.go:39): sends `watching`, two `delivery` messages, closes; `each` sees both deliveries and `Watch` returns nil.
  - `TestHelpListsEveryCommand` (help_test.go:31) stays green.
- [ ] **Step 2:** `go test ./internal/cli ./internal/client -run 'Deliveries|Watch|Help'`: expected FAIL.
- [ ] **Step 3:** Implement `Deliveries` like `Tab`'s sub-verb switch (tab.go:79), using `failer` (tab.go:272) and `callerTab`; `client.Watch` dials like `Call`, sends the call, then loops `protocol.NewDecoder(nc).Next()`, passing each message to `each`, returning on EOF.
- [ ] **Step 4:** Step 2's command: PASS. `make test`, `make lint`: ok.
- [ ] **Step 5:** Commit `feat(cli): inout deliveries watch and ack`.

### Task 4: The `inout` Claude mod, shipped and on every tab

Repo: InOut. Independent of Tasks 2-3.

**Files:**
- Create: `internal/claudeplugin/claudeplugin.go` (`//go:embed all:plugin`), `internal/claudeplugin/claudeplugin_test.go`
- Create: `internal/claudeplugin/plugin/.claude-plugin/plugin.json` (`{"name":"inout","version":"0.1.0","description":"Puts what InOut sends to this tab into the session as a prompt."}`), `plugin/hooks/hooks.json` (`{"modules":["./register.tsx"]}`), `plugin/hooks/register.tsx` (empty `register` for now; Task 5 fills it)
- Modify: `internal/server/server.go` (install in `run()` beside `roles.InstallBuiltins` :60-62), `internal/holder/holder.go` (`programEnv` :95-106), `internal/holder/holder_test.go` (`TestProgramEnvironmentRules` :236-243)

**Interfaces:**
- Produces: `func Install(dir string) error` (writes the embedded tree to `dir`, replacing files whose content differs, removing files the embed no longer has), `func Dir() string` = `filepath.Join(paths.StateDir(), "claude-plugin")`. `programEnv` adds `CLAUDE_CODE_PLUGIN_DIRS=<Dir()>`, appended with `:` to any value already in the base env, and not added twice. (holder then imports `internal/paths` through `claudeplugin`; that's fine.)

- [ ] **Step 1: Failing tests:** `TestInstallWritesThePlugin` (files exist with embedded content), `TestInstallReplacesChangedFiles`, `TestInstallRemovesStaleFiles`; in holder, `TestProgramEnvironmentRules` updated to expect `CLAUDE_CODE_PLUGIN_DIRS=<dir>` with `INOUT_STATE_DIR` set to a temp folder, and `TestProgramEnvKeepsExistingPluginDirs` (`CLAUDE_CODE_PLUGIN_DIRS=/a` in base gives `/a:<dir>`; base already containing `<dir>` gives it once).
- [ ] **Step 2:** `go test ./internal/claudeplugin ./internal/holder`: FAIL.
- [ ] **Step 3:** Implement; call `claudeplugin.Install(claudeplugin.Dir())` in `run()` and log, not fail, on error.
- [ ] **Step 4:** Step 2's command PASS; `claude plugin validate internal/claudeplugin/plugin`: ok; `make test`, `make lint`: ok.
- [ ] **Step 5:** Commit `feat(claude): InOut ships a Claude mod and puts it on every tab`.

### Task 5: The mod, watch and submit

Repo: InOut. Needs Tasks 3 and 4.

**Files:**
- Modify: `internal/claudeplugin/plugin/hooks/register.tsx` (wiring only)
- Create: `internal/claudeplugin/plugin/hooks/watch.ts` (line buffer, submit, ack, loop), `watch.test.ts`, `register.test.tsx`, and a `tsconfig.json` if `tsc` needs one (copy the old mod's)

**Interfaces:**
- Consumes: Task 3's CLI (`inout` from PATH; line shape `{"id","plugin","text"}`), the spike findings, d150 and d151.
- Produces: `export function splitLines(buf: string, chunk: string): { lines: string[]; rest: string }`, `export async function deliver($, d: Delivery): Promise<'went' | 'back'>`, `export async function watchLoop($, session: string, signal: AbortSignal): Promise<void>`.

- [ ] **Step 1: Failing tests** (`claude-code/testing`, engine fakes as in the old mod's `hooks/register.test.tsx:28-80`; answer `env.get` by name, not one value for every name):
  - `splitLines` joins pieces split mid-line and keeps the remainder.
  - `outside InOut it does nothing`: `env.get` gives undefined for `INOUT_TAB_ID`; no `process.spawn` call.
  - `in a tab it watches with the session id`: spawn argv is `["inout","deliveries","watch","--session","s1"]`.
  - `a delivery is submitted and acked went once the submit settles`: the fake spawn yields one line; `prompt.submit` sees its text; the ack (`["inout","deliveries","ack","--plugin","decisions","--went","a"]`) runs only after the submit promise resolves, not before (d150).
  - `the ack uses the line's plugin`: a line with `plugin:"other"` acks `--plugin other`.
  - `a dropped submit is acked back`: fake `prompt.submit` resolves `{ drop: 'stop' }`; ack has `--back`.
  - `a failed submit is acked back`: fake rejects.
  - `two lines are both submitted without waiting for the first to settle`: the second `prompt.submit` call happens before the first resolves (mid-turn they run as one turn, per the spike).
  - `after /clear it watches the new session`: fire `session.load` whose `next()` resolves `{ id: 's2' }`; a new spawn with `s2`, the old loop aborted.
  - `it re-spawns when the watcher exits`: fake spawn returns `{code:1}` once; with `mock.clock`, a second spawn after 2s; waits double to a 30s cap.
- [ ] **Step 2:** `claude plugin test internal/claudeplugin/plugin`: FAIL.
- [ ] **Step 3:** Implement. `register` registers `session.start` and `session.load` (take the id from `await next()`); in each, `await $.env.get('INOUT_TAB_ID')` and return if empty; start `watchLoop` with `void`, never awaited in the hook. For each line, `void $.prompt.submit({ text }).then(...)`: `'drop' in result` or a rejection acks `--back`, otherwise `--went`. No holding off for drafts (d151).
- [ ] **Step 4:** Step 2's command PASS; `claude plugin validate internal/claudeplugin/plugin` and `tsc` if there's a tsconfig: ok; `make test`: ok (the embed picks up the files).
- [ ] **Step 5:** Commit `feat(claude): the inout mod submits what the pane sends as a prompt`.

### Task 6: Decisions plugin, visible flag and pointer text

Repo: plugin.

**Files:** Modify `deliver/deliver.go` (`queue` :206, params built :238-241, call :242), `deliver/pointer.go` (`pointer` :21, `decisions_get` at :24, :26, :29, :31, :34, :36, :39 and comments :5, :20); Test `deliver/deliver_test.go` (`TestPointer` :18, new tests beside `TestNoteDeliversPlainText` :751).

The visible flag goes on `queue` only, which carries answers, overrules and questions (`paneact.go:278`, `:312`, `:434`, `reopen.go:331`, and the start-up re-queue `deliver.go:649`). `Note` (:266, the impact check's notes) stays hidden. "Not needed" is a park today and queues nothing; 3G adds its delivery and sets the flag then.

- [ ] **Step 1: Failing tests:** `TestAnswersAreSentVisible` (`r.answered` then `Send`; `delivers()[0]["visible"] == true`); `TestQuestionsAreSentVisible`; `TestNoteIsNotVisible` (no `visible` key); `TestPointer` strings now say `mcp__inout__decisions_get` wherever they said `decisions_get`.
- [ ] **Step 2:** `go test ./deliver`: FAIL.
- [ ] **Step 3:** `params["visible"] = true` in `queue`; replace `decisions_get` with `mcp__inout__decisions_get` in `pointer`.
- [ ] **Step 4:** `go test ./...`: PASS except the known date test. `go vet ./...` ok.
- [ ] **Step 5:** Commit `Answers go to Claude as visible prompts and name InOut's decisions_get`.

### Task 7: Decisions plugin, handed over counts as sent (d90)

Repo: plugin. After Task 6.

**Files:**
- Modify: `pane/send.go` (`ReadyToSend` :15 and its comment :10-14, `readyOf` :18), `panes.go` (`readyToSend` :57, every-session count :175), `around.go:432` (strip count), `paneact.go:95` (`sessionReady`), `reopen.go:314` (its own check, add `d.ToldAt != ""` by hand), `pane/list.go` (`readyOf` user :708; `rowMeta` :297-301 shows a told row as sent, not "not sent yet"), `pane/decision.go:1016`.
- Test: `pane/calls_test.go` (flip `TestAnAnswerClaudeWasHandedIsReadyToSendAgain` :104-110; add a told column to `TestReadyToSend` :112), `paneact_test.go` (flip :300 and :320; `TestAnAnswerToldToASessionClearedSinceGoesToTheNewOne` :354 stays as is), `around_test.go`.

**Interfaces:** `func ReadyToSend(state string, held, told bool) bool { return state == "ready" && !held && !told }`, told = `ToldAt != ""`. `pane.Decision` already carries `ToldAt` (`pane/snapshot.go:200-202`); nothing new in the snapshot.

- [ ] **Step 1: Tests:** rename and flip: `TestAnAnswerClaudeWasHandedIsNotReadyToSendAgain` (`readyOf` gives 1 of the 3); `TestSendSkipsAnswersClaudeWasHanded` (told d2 not in the pointer, "Sent 3 answers."); `TestAToldAnswerIsNotCountedOrSentAgain` (strip has no "not sent"; `s` says "Nothing to send."); `TestAToldRowSaysSent` (pane row for a told answer doesn't say "not sent"); `TestReopenSkipsToldAnswers`; `TestEveryViewDoesNotCountToldAnswers`. Add `TestClearStillCarriesToldAnswersOver`: told to session S, the tab moves to S2, the answer goes back to ready (`deliver.go:466-476`) and counts again.
- [ ] **Step 2:** `go test ./...`: FAIL on those.
- [ ] **Step 3:** Add the `told` argument at every caller; update the comment at `pane/send.go:10-14`.
- [ ] **Step 4:** `go test ./...`: PASS except the date test. `go vet ./...` ok.
- [ ] **Step 5:** Commit `An answer handed to Claude no longer counts as not sent`.

Out of this workstream's files: `tools/list.go:91-92, :111` (1B's) tells Claude "N answered but not sent" and still counts told ones. Raised with 1B in the forum.

### Task 8: Decisions plugin, no silent `s`, notices, date test

Repo: plugin. After Task 7.

The `ctrl+shift+d` key and the strip text naming it are not in this workstream: 2D (Overlay) adds both. The strip keeps "prefix D, then s".

**Files:** `deliver/deliver.go` (`Send` :169 and `queue` :206 return `watching bool` alongside `idle`; `queue` reads the `claude/deliver` reply into `struct{ Queued, Watching bool }` instead of `nil`), the `Sender` interface copy at `paneact.go:28`, `paneact.go` (`sendNotice` :217-234, callers :283, `reopen.go:331`/`:340`), `pane/send.go:32-34` (the silent `return` when there's no tab), `pane/model.go:314-318` (every view's `s`), `pane/every.go:59-76`, `panes.go:168-178`, `pane/calls_test.go:26`; tests `pane/model_test.go:267-271`, `pane/every_test.go`, `paneact_test.go`.

- [ ] **Step 1: Failing tests:**
  - `sendNotice`: `Send` returns whether `claude/deliver` replied `watching:true`. Watching: `"Sent 2 answers to tab 3."` (the prompt in that tab is the confirmation). Not watching: today's wording ("Claude reads them now" when working, "with your next message in tab 3" when idle).
  - `TestSWithNoTabSaysSo`: status `"This pane isn't on a Claude tab, so there's nowhere to send."`
  - `TestEverySSendsAnOpenTab` (replaces the "no actions on an open tab" assert at model_test.go:271): `Action{Do:"send", Session: "<open session>"}`.
  - The every view counts `Ready` for open tabs too, and their row says `"· 2 ready, s sends"`.
  - Date test: `callsSnapshot` sets `CallsSince` from `now.Add(-2*time.Hour)` instead of 4 Dec (calls_test.go:26); the header asserts that time's `HH:MM` (:65).
- [ ] **Step 2:** `go test ./...`: FAIL on those.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./...`: all PASS, date test included. `go vet ./...` ok.
- [ ] **Step 5:** Commit `s always says what happened, and the every-session view sends open tabs`.

### Task 9: Old mod stands down in InOut tabs

Repo: old mod. Independent.

**Files:** Create `hooks/standdown.ts` and `hooks/standdown.test.ts`. Modify `hooks/register.tsx` (wiring only, CONTRIBUTING:46), `hooks/register.test.tsx`, the test helpers that answer every `env.get` with one value (`register.test.tsx:30`, `band.test.tsx:16`, `pane/decision.test.tsx:533`, `pane/thread.test.tsx:26`, `problem.test.ts:170`, `tests/sizes/sizes.test.tsx:37`; answer only `HOME`), `.claude-plugin/plugin.json` and `.claude-plugin/marketplace.json` (0.6.0 to 0.7.0), `docs/decisions.md` (entry 314 under a new dated heading), `docs/design.md` (a line to match).

What `register` sets up (`hooks/register.tsx` on main): `session.start` :49 registers the `/decisions` command, the eight tools, the status, the start note and the adoption timer. Every other hook is registered at load, before any `$`: `command.run` :62, the tool `tool.call`s :64-110, `Artifact`/`Bash`/`AskUserQuestion` :124-142, `prompt.compose` :155, `prompt.context` :157, `prompt.submit` :163, `session.compact` :169, `session.end` :174, `turn.start` :193, `turn.complete` :201, `ui.scroll`/`ui.focus`/`ui.close` :209-265, the pane render :273 and the band render :275. So the flag is set first thing in `session.start`, which returns before registering anything when it's set, and every other handler calls `next` straight away when it's set. The flag lives in module state, so it survives `/clear` (no `session.start` then).

- [ ] **Step 1: Failing tests:** `standdown.test.ts`: `INOUT_TAB_ID=3`, `HOME=/home/test` and `fs.exists('/home/test/.local/share/inout/plugins/decisions')` true gives stood down; either missing gives not. `register.test.tsx`: `in an InOut tab with InOut's decisions plugin it stands down`: after start, no tools registered, no `/decisions` command, `prompt.compose`, `prompt.context` and the band pass through to `next`, `AskUserQuestion` goes through untouched. `in an InOut tab without the plugin it runs`: tools as today. Existing tests pass once their helpers answer only `HOME`.
- [ ] **Step 2:** `claude plugin test .`: FAIL.
- [ ] **Step 3:** Implement `standDown($)` in `standdown.ts`; `register.tsx` sets the module flag at the top of `session.start` and gates each handler with one check.
- [ ] **Step 4:** `claude plugin test .`, `claude plugin validate .`, `tsc -p .`: PASS. Try it in a real session (`claude --plugin-dir .` with and without `INOUT_TAB_ID` and the folder) as CONTRIBUTING:29-39 asks, and note what you saw for the commit message.
- [ ] **Step 5:** Commits: the stand-down with its tests; then `docs/decisions.md` 314 and `docs/design.md`; then the version bump to 0.7.0 in both manifests.

### Task 10: End to end in a throwaway InOut

- [ ] **Step 1:** Check with a subagent how InOut finds plugins under a temporary `INOUT_STATE_DIR` (`inout plugin install <path>` or a link under `<state>/plugins/decisions`). Build InOut from the worktree to a temp `bin/inout` and the plugin worktree's `decisions` binary into a temp folder (never the main checkout's `bin/`).
- [ ] **Step 2:** In a shell tab of your own, run the throwaway InOut inside tmux with fresh `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR`, `INOUT_SOCKET` and `INOUT_TAB_ID` unset, the temp `inout` first on `PATH`, and the plugin build installed into it. Use made-up decisions only.
- [ ] **Step 3:** Open a Claude tab in it; have that Claude add a test decision; open the pane with prefix D; answer; press `s`. Expected: within 5 seconds a "Prompt from the inout plugin" row naming `mcp__inout__decisions_get`; `s` said "Sent 1 answer to tab N."; the strip no longer says "not sent"; the decision ends `sent` once Claude reads it. Capture the tmux pane text.
- [ ] **Step 4:** Mid-turn (Claude running a 30-second bash loop): the row appears at once, Claude acts on it when the turn ends, the strip says queued until then. After `/clear`: the new session gets the next answer. A real Esc during a queued submit (tmux `send-keys Escape`): record whether the answer comes back as not sent.
- [ ] **Step 5:** `s` from a pane with no Claude tab says why it did nothing. The old mod, installed from its worktree with `--plugin-dir`, shows no band or `/decisions` in that tab.
- [ ] **Step 6:** Stop the throwaway server and close your tabs. Paste what you saw into the forum `status`.

### Task 11: Review, release ask, merge

- [ ] **Step 1:** A fresh subagent reviews the three diffs against this plan for gaps. Fix what it finds.
- [ ] **Step 2:** Ask A on the 1A tab for the old mod's 0.7.0 release (tag, publish to its marketplace, push), saying what changes for A and why it's safe. This has to be asked before 2D merges.
- [ ] **Step 3:** On A's yes to merge: rebase each branch onto its main if something merged first, run the tests again, then `git -C <main checkout> merge --no-ff <branch> -m "Merge branch '<branch>': <what it does>"` for InOut and the plugin. The old mod branch waits for the release decision.
- [ ] **Step 4:** Forum `status` to `main`: merge commits, the mod branch, whether the release was asked for, and that 2D and 3G are unblocked.
