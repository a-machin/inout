# Setup, updates and Linux, part 2: Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Finish the stage: fix tabs being lost on a new build, wire part 1's pieces into the server, app and commands, and add the updater, `inout setup`, `inout update`, `"symbols"`, OSC 52 copying, the Makefile targets and the docs.

**Architecture:** Part 1 (already on `main`) built the pieces as functions: `internal/update`, `internal/desktop`, `internal/clipboard`, `internal/cli/setup.go`, `scripts/{build,setup,release,test-linux.sh}`. Part 2 calls them from the server (`internal/server`), the app (`internal/app`) and `cmd/inout/main.go`, now that the plugin system has merged.

**Tech Stack:** Go, Bubble Tea v2 (`tea.SetClipboard` for OSC 52), godbus/dbus/v5, POSIX sh, Docker for the Linux tests.

**Spec:** `docs/superpowers/specs/2026-12-04-setup-updates-linux-design.md`. Its "Part 1 status" section says what part 2 must know. The research doc `docs/superpowers/research/2026-12-04-setup-updates-linux.md` has the tab-loss fix steps under "Fix (part 2)".

## Global Constraints

- Work in `~/inout-linux` on branch `linux` (rebased on `main` after the plugin merge). Never touch `~/inout-plugins` or the `plugins` branch.
- **Nothing touches A's live InOut.** No `make install`, no `inout restart` against the real socket, nothing read or written under `~/.config/inout`, `~/.local/share/inout`, `~/.local/bin` or `~/.claude`. Every test sets `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blanks `INOUT_SOCKET` and `INOUT_TAB_ID`; anything that could write to the home folder sets `HOME` to a temp folder too. Scripts run only with `HOME`, `INOUT_BIN_DIR`, `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` at temp folders, or in the Linux container. `scripts/release` and `make release` only ever run in a mktemp repo whose remotes are local bare repos.
- Every task ends with `go vet ./...` and `go test -race ./...` passing on the Mac (plus `make test`'s extra lines once Task 3 lands), and `scripts/test-linux.sh` showing no failures other than those this plan hasn't fixed yet. After Task 2, there are none.
- Values from the spec, used as written: the clone at `<state dir>/source`; `~/.local/bin/inout` with `inout.old` beside it; checks a minute after server start and every 6 hours; the swap after a minute with no key, paste or wheel from any window and no plugin popup open; toasts "InOut updated to v0.4.1", "InOut v0.4.1 didn't build, see update.log", "InOut v0.5.0 installed - close and reopen InOut to finish", "Moved Claude Code's InOut hooks to ~/.local/bin/inout"; scope `inout-server-<pid>.scope`; symbols ● ■ ▲ ◆ ★ ♥ ♠ ♣ in 8 colours.
- User-facing text in UK English and plain words, no em-dashes (use " - "). Call the user "A" (they/them) in docs and comments.
- Commit messages say what changed in plain words and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Never push.

## Review Focus

- A restart or update arriving while a tab is still starting: the tab must come back on the next server (Task 1's test, `-count=10` on Linux).
- An update found while A is typing: nothing swaps until a minute of no input, and a plugin popup waiting on A holds it off (Task 9 test with a fake clock).
- Two updates at once (the timer and `inout update` by hand): only one builds, the other says one is running (Task 8's lock test).
- A server swap with no window open: the old server must start its successor, or the next app start does (Task 9 test that the successor runs with no client).
- The repair check on server start must never touch real Claude settings in tests: with `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` set it does nothing (Task 7 test).

---

### Task 1: A tab still starting when a restart comes survives it

**Files:** Modify `internal/server/tabs.go` (`add` :396-413, `DetachAll` :665, `beginClosing` :724), `internal/server/reload.go` (`restartAfterExit` :290-296). Test: `internal/server/tabs_test.go` (or the nearest existing file for `add`).

Follow the research doc's "Fix (part 2)" with its preferred option, **parking early**: `add` gives the record its `Order` (`nextOrderLocked`) and emoji and puts it in `ts.pending` before `launch`, and moves it into `ts.tabs` only if the tabs aren't closed once `launch` returns. When closed and `ts.detaching` (set by `DetachAll` under `ts.mu` before `beginClosing`): leave the record in `pending`, `tm.Detach()`, return `errStopping`. When closing for good (`CloseAll`): drop it from `pending` and `tm.Close()` as now. Do the same in `restartAfterExit`'s closed branch when detaching: detach the new Term and keep its record.

- [ ] Step 1: Write `TestDetachWhileAddingKeepsTab`: a test hook holds `add` between `launch` and its closed check (like holder's `beforeAttach`); call `DetachAll`; release; check `tabs.json` has the tab and its holder's program still runs. Run it: FAIL (on the Mac too).
- [ ] Step 2: Implement. Run the new test and `go test -race ./internal/server/ ./internal/client/`: PASS.
- [ ] Step 3: `scripts/test-linux.sh ./internal/client/ -run TestSwapRightAfterANewTabKeepsIt -count=10`: all pass. (Pass go test args through if the script doesn't; add that if needed.)
- [ ] Step 4: Commit "Keep a tab that's still starting when a restart comes, so a new build doesn't lose it".

### Task 2: The Linux test fixes, and updates on Linux turned on

**Files:** Modify `internal/server/claude_test.go` (`typeInShell` :192-200, `TestKeyAnswersNeedsYou` :243-278), `internal/update/update.go` (`LinuxSafe`, `Eligible`'s sentences).

- `typeInShell`: paste `line` without the newline, then `SendKey(uv.Key{Code: uv.KeyEnter})` (or whatever the Term's key send is).
- `TestKeyAnswersNeedsYou`: check `NeedsYou == "Approve?"`, `Since != 0` and `State == "needs_you"` on the tabs `c.hello()` returned (or the client's latest tabs) instead of waiting for another tabs message at :267-269; keep the later "working" wait only if it doesn't depend on the same timing (else check state the same way).
- `LinuxSafe = true`, and delete the "Updates on Linux are off" branch's test or flip it. Lower-case the start of `Eligible`'s off-sentences so setup's "Updates: off, " prefix reads as one sentence.

- [ ] Step 1: Make the changes. `scripts/test-linux.sh` (whole suite): no failures. Run `./internal/server/ -run 'TestKeyAnswersNeedsYou|TestCtrlZ' -count=5` there too: all pass.
- [ ] Step 2: Mac `go test -race ./...`: PASS.
- [ ] Step 3: Commit "Fix the two Linux-only test failures and turn updates on for Linux".

### Task 3: Makefile targets

**Files:** Modify `Makefile`.

- `build`: `scripts/build`, then the tally build as now. Drop `VERSION` and `LDFLAGS` (they live in `scripts/build`).
- `install`: unchanged apart from depending on the new `build`.
- `test-linux`: `scripts/test-linux.sh`.
- `release`: `scripts/release` (passes `BUMP` and `DRY_RUN` through as the script reads them; check what it reads).
- `.PHONY` updated.

- [ ] Step 1: `make build` then `bin/inout version` prints `git describe`'s output; `go version -m bin/inout | grep Source` or a tiny check that `version.Source` is the repo path (e.g. `bin/inout version --source` if Task 10 adds it, else `strings bin/inout | grep inout-linux`).
- [ ] Step 2: `make release` in a mktemp clone with local bare remotes and `SKIP_TESTS=1 DRY_RUN=1` (or `--dry-run` as the script takes it): prints the plan, makes no tag.
- [ ] Step 3: Commit "make build goes through scripts/build, and make test-linux and make release run their scripts".

### Task 4: Notifications and the systemd scope on Linux

**Files:** Modify `internal/server/server.go` (`Run` after the "listening" log :50, `newServer` :260), `internal/server/notify.go`, `internal/desktop/bus.go` (`SessionBus` :31). Tests beside them.

- `desktop.SessionBus()` gets a 2 s limit on connecting (run the connect in a goroutine; on timeout return an error and close the late connection when it arrives).
- On Linux only (`runtime.GOOS == "linux"`), `Run` connects once, before serving. On success: `desktop.StartScope(bus, os.Getpid())`, logging the unit name or the error, and the server's `notify` becomes `func(t, b string) { go func() { if err := desktop.Notify(bus, t, b); err != nil { log... } }() }`. No bus: log once, keep `notify` as a logger that does nothing visible, carry on.
- Pass the chosen notify into `newServer` (a parameter or an option field) rather than switching inside it, so tests keep setting their own.
- Close the bus when `Run` returns.

- [ ] Step 1: Tests with a fake `desktop.Bus`: the Linux path calls `StartTransientUnit` with `inout-server-<pid>.scope` and sends `Notify` for a needs-you news; a bus error at start leaves the server running. A test of `SessionBus`'s limit isn't practical; skip it and say so in the report.
- [ ] Step 2: Mac and Linux tests pass. Commit "On Linux the server puts itself in its own systemd scope and shows notifications over D-Bus".

### Task 5: OSC 52 when no clipboard tool is found

**Files:** Modify `internal/app/selection.go` (`writeClipboard` :229, `copyRegion`, `finishCopy`), `internal/app/offer.go:143`, `internal/app/model.go` (the `clipboard` field :132 and its default :213-215). Test: `internal/app/selection_test.go`.

- `writeClipboard` returns a `tea.Cmd`. When `m.clipboard(text)` returns `clipboard.ErrNoTool` (or any error on Linux), it returns `tea.SetClipboard(text)` and the notice still says "Copied N lines"; on macOS an error stays an error notice as today. Callers return the cmd up through `update`.
- `offer.go` does the same.

- [ ] Step 1: Test: with a clipboard func returning `ErrNoTool`, copying returns a non-nil cmd whose message is Bubble Tea's set-clipboard message (compare by running the cmd and checking its type) and the notice says copied.
- [ ] Step 2: Tests pass. Commit "Copy through the terminal (OSC 52) when no clipboard tool is installed".

### Task 6: `"tabIcons": "symbols"`

**Files:** Modify `internal/settings/settings.go:49` (allowed values), `internal/theme/theme.go` (8 symbol colours), `internal/app/tabbar.go:119-120`, `internal/app/toast.go:260-261`, `internal/app/notifications.go:220-221`, `internal/server/tabs.go:414` (a new tab still gets an emoji under `"symbols"`: the emoji is what the symbol is worked out from), README's settings row. Create `internal/app/symbols.go` and its test.

- `symbols.go`: `func tabSymbols(tabs []protocol.TabInfo) map[string]string` (tab id -> a styled symbol). Each tab's preferred slot is a hash (FNV-1a) of its emoji mod 64, shape = slot%8 from ● ■ ▲ ◆ ★ ♥ ♠ ♣, colour = slot/8 from the theme's 8 symbol colours. Tabs are taken in bar order; a slot already taken goes to the next free one, so up to 64 tabs never share a symbol, and a tab keeps its symbol as long as tabs before it don't change.
- Theme: add `Symbols [8]string` to the theme struct with 8 distinct readable colours on the default background (reuse Accent, Running, NeedsYou, Working, Done and add three, e.g. a red, a cyan and a pink, in the theme's style). Also in `named()` only if plugins should see them (they shouldn't; leave it out).
- Every place that draws a tab's emoji in the app draws the symbol instead under `"symbols"`. Server-side text (notifications, list_tabs, history) keeps the emoji.

- [ ] Step 1: Tests: two tabs whose emoji hash to the same slot get different symbols; the same tabs in the same order give the same symbols; 64 tabs give 64 different symbols; settings accepts `"symbols"`.
- [ ] Step 2: Tests pass. Commit "Add tabIcons symbols: a coloured shape per tab for terminals that draw emoji badly".

### Task 7: Repairing Claude Code's InOut wiring on server start

**Files:** Create `internal/claudewire/` (move from `internal/cli/install.go`: `claudeSettingsPath`, `claudeHookEvents`, `updateClaudeSettings` and its helpers, `findClaudeBinary`, `registerMCP`/`runsPath`/`mcpArgv`), exporting what `cli` and `server` need. `internal/cli/install.go` and `setup.go` call it. Modify `internal/server/server.go` (`Run`, after plugins load).

- `claudewire.Repair(exe string, getenv func(string) string, home string) (moved bool, err error)`: reads Claude Code's settings; if an InOut hook's quoted path doesn't exist (`os.Stat`), rewrites the hooks to `exe` (the existing `updateClaudeSettings(path, "\""+exe+"\" hook", false)`), and if `claude mcp get inout` (10 s limit) runs a path that doesn't exist, re-registers it. A path that exists is left alone even if it's another InOut.
- `Run` calls it in a goroutine only when `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` are both unset; on `moved`, it records a history entry and toasts "Moved Claude Code's InOut hooks to <exe with ~ for home>" (using Task 9's built-in toast; if Task 9 isn't in yet, add the built-in toast helper here and Task 9 reuses it: `func (s *Server) toast(text string)` that records a new history kind `protocol.NotifyInOut = "inout"` and sends `TypeToast` with `Name: "InOut"` to every window; check the app draws an unknown kind sensibly and add a case if not).

- [ ] Step 1: Tests (temp HOME, `CLAUDE_SETTINGS_FILE` in it, a fake `claude` on PATH): a hook at a missing path is repointed and `moved` is true; a hook at an existing other path is left; with `INOUT_STATE_DIR` set, `Run` never calls `Repair` (inject it as a func field to check). `internal/cli` tests still pass unchanged.
- [ ] Step 2: Commit "Repair Claude Code's InOut hooks on server start when InOut has moved".

### Task 8: The updater's lock and git fixes

**Files:** Modify `internal/update/update.go` (`Run`), `internal/update/git.go` (`Fetch`, `fetchEnv` :125). Tests in `internal/update`.

- `Run` takes an exclusive non-blocking `flock` on `<state dir>/update.lock` (the state path's folder); if held, returns `ErrBusy` ("an update is already running").
- `Fetch` uses `git fetch --tags --force --quiet origin`, so a re-made tag doesn't stop every later fetch.
- `fetchEnv`: when the clone has `core.sshCommand` (`git -C dir config core.sshCommand`), use it with ` -o BatchMode=yes` appended as `GIT_SSH_COMMAND`; else `ssh -o BatchMode=yes` as now.
- A test for the 60 s limit: a local listener that accepts and never answers, `FetchLimit` set to 1 s for the test, `ssh://127.0.0.1:<port>/x` as origin: `Fetch` returns the "took longer than" error within 3 s.

- [ ] Step 1: Tests: two `Run`s at once, one gets `ErrBusy`; a moved tag is fetched; `core.sshCommand` is kept with BatchMode; the timeout test.
- [ ] Step 2: Commit "One update at a time, re-made tags fetch, the clone's own ssh command is kept, and test the fetch limit".

### Task 9: The server updates itself

**Files:** Create `internal/server/update.go` and its test. Modify `internal/server/server.go` (`used` :349 records `lastInput time.Time` under the lock; `Run` starts the updater goroutine near `go srv.readEvents()` and, after teardown, starts the successor when the stop was an update swap), `internal/client/start.go` (export the detached server start as `client.StartServer(bin string) error` so the server can reuse it), `internal/cmd`'s `version` case (`inout version --protocol` prints `protocol.Version`).

- The updater goroutine: when `update.Eligible(runtime.GOOS, version.Version, version.Source, paths.StateDir(), exe, home)` is true, wait 1 minute, then every 6 hours call `update.Run` (with `Log` appending to `<state dir>/update.log`), stopping on `srv.done`.
- On a failed build (`Result` says which tag failed): toast "InOut <tag> didn't build, see update.log". Fetch failures are logged only.
- On install: run the new binary's `version --protocol`. Then wait (checking every 10 s) until `time.Since(lastInput) >= 1 minute` and no plugin popup is open (`s.popups` empty under `plugMu`); if the protocol differs, wait instead until no window is attached and toast "InOut <tag> installed - close and reopen InOut to finish" once. Then write `update.json`'s new `Announce: "<tag>"` field and `s.stop(stopUpdate)` (a new stop kind that tears down as `stopRestart` does).
- After `Run`'s teardown for `stopUpdate`: `client.StartServer(exe)`. If a window's reconnect started one first, the new server's `lockServer` refuses the second; that's fine.
- On start, a server whose `version.Version` equals `update.json`'s `Announce` records and toasts "InOut updated to <tag>" to the first window that greets within 10 minutes (add " - reopen InOut to see what's new" when that window's build differs) and clears `Announce`.
- Use the built-in toast helper from Task 7.
- Make the clock and the minute injectable so tests don't wait.

- [ ] Step 1: Tests with a fake `update.Run` and clock: no swap while input is recent; no swap while a plugin popup is open; swap after a quiet minute; with a different protocol, waits for no windows and toasts once; a failed build toasts; after a `stopUpdate` with no window, a successor server is running (use the existing client test harness that builds inout binaries). `Announce` is toasted once and cleared.
- [ ] Step 2: Mac and Linux tests pass. Commit "The server checks for releases, installs one in the background and swaps itself for it once A is idle".

### Task 10: `inout setup` and `inout update` as commands

**Files:** Modify `cmd/inout/main.go` (cases `setup`, `update`; `install-claude` becomes another name for `setup`), `internal/cli/setup.go` (a real `setupEnv` builder), `scripts/setup` (runs `inout setup` instead of `inout install-claude`; drop its `make` check). Create `internal/cli/update.go` and its test.

- `inout setup [--uninstall] [--undo-emoji-font]`. `--uninstall` does what `install-claude --uninstall` does today. The real env: `exec.LookPath`, `ask` reading y/n from the terminal (nil when stdin isn't a terminal), `fcList` running `fc-list : family`, `fcCache` running `fc-cache -f`, `/etc/os-release`'s text, `os.Stat` for `exists`, and the `tabIcons` setting (add it to `setupEnv`; skip the emoji step unless it's `"emoji"`, and the install hint now ends with `Or set "tabIcons": "symbols"`).
- Setup's step 4 says "Updates: on, from <clone> (origin <url>)" using `git -C <clone> remote get-url origin`, and checks `go` and `git` (not `make`).
- `inout update`: when not eligible, prints why; a build whose `version.Source` is a git checkout that isn't the clone (a `make install` build) asks y/n first ("This replaces your own build from <source>") and goes on only on y. Then steps 1 to 5 with `update.Run` printing each step, then swaps the server like `inout restart` does. `--check` only fetches and says what's newer. `--undo` calls `update.Undo(dest, statePath, current version)` and swaps the server. `ErrBusy` prints "an update is already running" and exits 1.

- [ ] Step 1: Tests (temp HOME and state dir, a clone made in a temp folder with tagged commits, fake binaries): `update --check` reports the newer tag; `update` on an ineligible build explains; `--undo` puts `inout.old` back and records the tag; the busy case. Setup: the real env builder picks `tabIcons` and skips the emoji step for `"symbols"`; the two run-twice colour-font branches (conf already written, floatterm's file present) through `runSetup`.
- [ ] Step 2: `scripts/setup` with HOME, `INOUT_BIN_DIR`, `INOUT_STATE_DIR`, `INOUT_CONFIG_DIR` at temp folders and a blank `INOUT_SOCKET` runs to the end on the Mac and in the container.
- [ ] Step 3: Commit "Add inout setup and inout update".

### Task 11: Docs, and the whole branch on both systems

**Files:** Modify `README.md` (Install :5-11: the one-line new-machine setup, `inout setup`, `inout update`, Linux; Settings: `"symbols"`; Commands :216), `docs/roadmap.md` (:59: the stage is done, with what's left to check by hand on the PC), the spec's "Part 1 status" becomes "Status" covering both parts and listing the checks by hand on the PC.

- [ ] Step 1: `go vet ./...`, `make test`, `scripts/test-linux.sh`: all pass on both.
- [ ] Step 2: Commit "Document setup, updates and Linux, and mark the stage built".
