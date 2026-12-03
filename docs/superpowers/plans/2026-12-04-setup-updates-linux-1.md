# Setup, updates and Linux, part 1: what can be built during the plugin build - Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Everything in the setup, updates and Linux stage that stays out of the files the plugin build is changing: the Linux test run, the "a new build loses tabs" bug found (and fixed where it's outside those files), the Linux versions of copying, Reduce motion, notifications, process names and the systemd scope, the build, setup and release scripts, the updater's git and install steps, and `inout setup`'s steps as functions.

**Architecture:** New packages with no knowledge of the server or app: `internal/desktop` (D-Bus calls behind a small `Bus` interface: notifications, Reduce motion, the systemd scope, sandbox detection), `internal/clipboard`, `internal/update` (fetch, pick the newest tag, build, probe, install, undo, its state file). Two existing app files that the plugin build leaves alone (`app/selection.go`, `app/motion.go`) start using them. `internal/cli` gets setup's steps as functions. Shell scripts in `scripts/` hold the build, setup, release and Linux test commands so the Makefile can call them after the plugin merge. Wiring into the server, `cmd/inout/main.go` and the Makefile is part 2.

**Tech Stack:** Go 1.26, the existing modules, plus `github.com/godbus/dbus/v5` (v5.2.4 or the latest v5 tag at the time). POSIX `sh` for the scripts. Docker (Rancher Desktop on the Mac) with the `golang:1.26` image for Linux tests.

**Spec:** `docs/superpowers/specs/2026-12-04-setup-updates-linux-design.md`. Research: `docs/superpowers/research/2026-12-04-setup-updates-linux.md`. Part 2 (written after the plugin merge) covers the spec's "After the plugin merge" column.

## Global Constraints

- Work in a worktree `~/inout-linux` on a branch `linux` made from `main`. Never open, change or run anything in `~/inout-plugins` or on the `plugins` branch. Don't push; A pushes. Don't merge to `main`: the branch is rebased on `main` after the plugin merge, in part 2.
- **Files the plugin build is changing, which this plan must not touch:** everything under `internal/server`, `internal/plugin`, `internal/mcp`, `internal/protocol`, `internal/paths`, `internal/settings`, `internal/keys`, `internal/store`, `internal/layout`, `internal/theme`, `internal/testprocs/build.go`, and in `internal/app` the files `model.go`, `view.go`, `keypress.go`, `mouse.go`, `offer.go`, `palette.go`, `help.go`, `rail.go`, `strip.go`, `tabbar.go`, `toast.go`, `server.go`, `appstate.go`, `dock.go`; also `cmd/inout/main.go`, `Makefile`, `README.md`, `docs/roadmap.md`. `go.mod` and `go.sum` change here (godbus) and will need a trivial merge on rebase; that's accepted.
- **Nothing touches A's live InOut.** No `make install`, no `inout restart` against the real socket, nothing read or written under `~/.config/inout`, `~/.local/share/inout`, `~/.local/bin` or `~/.claude`. Every test sets `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to temp folders and blanks `INOUT_SOCKET` and `INOUT_TAB_ID`; anything that could write to the home folder sets `HOME` to a temp folder too. The scripts are only ever run with `HOME`, `INOUT_BIN_DIR`, `INOUT_STATE_DIR` and `INOUT_CONFIG_DIR` pointing at temp folders, or inside the Linux container.
- Every task ends with `go test -race ./...` and `go vet ./...` passing on the Mac, and `scripts/test-linux.sh` showing no failures other than the two known ones (`TestCtrlZLeavesJobInInnerShellStopped`, and `TestSwapRightAfterANewTabKeepsIt` until Task 2 fixes it).
- Values from the spec, used as written: release tags `vMAJOR.MINOR.PATCH`, first release `v0.1.0`; the clone at `<state dir>/source`; installed binary `~/.local/bin/inout` with the previous one kept as `inout.old`; fetch limit 60 s with `GIT_TERMINAL_PROMPT=0` and SSH in batch mode; scope name `inout-server-<pid>.scope` with `CollectMode=inactive-or-failed`; the fontconfig file `~/.config/fontconfig/conf.d/60-inout-color-emoji.conf`, the floatterm's `60-floatterm-color-emoji.conf`; state files `update.json` and `update.log` in the state folder.
- User-facing text in UK English and plain words, no em-dashes (use " - "). Call the user "A" (they/them) anywhere text reaches docs or comments.
- Commit messages say what changed in plain words and end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- `go get` reaches the internet directly (checked 4 December); no proxy needed.

## Review Focus

1. **The updater on a machine that can't reach the git server** (offline, or an SSH key that wants a passphrase): the fetch must give up within its limit and never sit waiting on a prompt. Test in Task 7 (`TestFetchNeverPrompts`).
2. **`~/.local/bin/inout` is a link** (to a build in a checkout, say): renaming over it would silently swap A's link for a file. Install refuses and says what it links to. Test in Task 7 (`TestInstallRefusesLink`).
3. **Tags that aren't releases or sort wrongly as text** (`v0.10.0` vs `v0.9.0`, `v1.0.0-rc1`, `nightly`): only `vX.Y.Z` counts, compared as numbers. Test in Task 7 (`TestNewest`).
4. **A clone with local changes** (someone edited a file in it): checking out the tag fails, and nothing is built or installed, with the reason in the result. Test in Task 7 (`TestRunDirtyClone`).
5. **`PATH` written differently from the home folder** (`/home/a/.local/bin/`, a trailing slash, or the literal `$HOME/.local/bin` in a list built by an rc file that didn't expand): setup must recognise it's already there and not add a second line. Test in Task 9 (`TestPathAdvice`).

---

### Task 1: The worktree and running the tests on Linux

**Files:**
- Create: `scripts/test-linux.sh`

**Interfaces:**
- Produces: `scripts/test-linux.sh [go test args...]`, run from anywhere in the repo. Defaults to `./...`. `ARCH=arm64` runs natively on Apple silicon; default `amd64`. Exit status is `go test`'s.

- [ ] **Step 1: Make the worktree**

```bash
cd ~/inout && git worktree add ~/inout-linux -b linux main
```

- [ ] **Step 2: Write `scripts/test-linux.sh`**

It copies the working tree (tracked and untracked-but-not-ignored files, via `git ls-files -co --exclude-standard`) into a fresh temp folder, then runs `docker run --rm --platform linux/$ARCH --user 1000:1000` on `golang:1.26` with: that folder at `/src`; `$(go env GOMODCACHE)` mounted read-only at `/go/pkg/mod`; `HOME=/tmp/home`, `GOCACHE=/tmp/gocache`, `GOFLAGS=-mod=mod`, `GOPROXY=off`, `INOUT_SOCKET=`, `INOUT_TAB_ID=`; and inside, `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to `mktemp -d` folders before `go test -race "$@"`. Docker not running: print "Docker isn't running (start Rancher Desktop), so the Linux tests can't run" and exit 2. `zsh` isn't needed by any test today; don't install anything in the image.

- [ ] **Step 3: Run it**

Run: `scripts/test-linux.sh`
Expected: every package `ok` except `internal/client` (`TestSwapRightAfterANewTabKeepsIt`) and `internal/server` (`TestCtrlZLeavesJobInInnerShellStopped`). Also run `ARCH=arm64 scripts/test-linux.sh ./internal/proc/` and expect `ok`.

- [ ] **Step 4: Commit**

```bash
git add scripts/test-linux.sh
git commit -m "Run the tests on Linux in a container from the Mac"
```

---

### Task 2: Find out why a new build loses tabs on Linux

**REQUIRED SUB-SKILL:** superpowers:systematic-debugging.

**Files:**
- Modify: `docs/superpowers/research/2026-12-04-setup-updates-linux.md` (a new section "A new build loses tabs on Linux: the cause")
- Modify, only if the cause is there: anything in `internal/holder`, `internal/client`, `internal/proc`, `internal/term`, `internal/testprocs/testprocs.go`, `internal/client/client_test.go`
- Test: `internal/client/client_test.go` (`TestSwapRightAfterANewTabKeepsIt`, which exists)

**Interfaces:**
- Produces: the cause, written down; if it's fixed here, Task 7 sets `update.LinuxSafe = true`.

- [ ] **Step 1: Reproduce**

Run: `scripts/test-linux.sh -run TestSwapRightAfterANewTabKeepsIt -count=3 -v ./internal/client/`
Expected: FAIL 3 of 3, "tabs after the swap: []" and "the tab's program had pid N, now 0".

- [ ] **Step 2: Find the cause**

What's known: on Linux the old server is replaced (`canReplace`, then restart), and afterwards the new server lists no tabs and the tab's `sleep` is gone, so the holder or its program died with the old server, or the new server couldn't find or reach the holder and cleaned it up. Read `server.log` and the holder's log from the test's temp state folder (copy them out of the container, e.g. by adding `-v` and a `t.Logf` of the files on failure, kept only while debugging). Check at least: whether the holder outlives the old server (`ps` in the container), whether `os.Executable` in the holder resolves to the test's binary, whether the holder socket path is the same for both servers, and whether `syscall.Kill(-pid, ...)` in a cleanup path hits the holder's group on Linux.

- [ ] **Step 3: Write the cause down**

In the research doc's new section: what dies, which code kills it or fails to find it, and why it differs from macOS, in plain sentences with file and line.

- [ ] **Step 4: Fix it, if the fix is outside the plugin build's files**

Fix it with the failing test as the proof. If the fix belongs in a file listed in Global Constraints as the plugin build's (most likely `internal/server/...`), don't change it: write the intended fix as concrete steps in the research section, under "Fix (part 2)", and stop here.

- [ ] **Step 5: Run the tests**

Run: `scripts/test-linux.sh ./internal/client/ ./internal/holder/` and `go test -race ./internal/client/ ./internal/holder/`
Expected (if fixed): all `ok` on both. (If not fixed: unchanged, and the research section says why.)

- [ ] **Step 6: Commit**

```bash
git add -A docs/superpowers/research internal
git commit -m "<what was found, and what was fixed if anything>"
```

---

### Task 3: A process's name on Linux is its argv[0], as on macOS

**Files:**
- Modify: `internal/proc/proc_other.go` (`Name`)
- Test: `internal/proc/proc_test.go`

**Interfaces:**
- Produces: `proc.Name(pid int) string`, unchanged signature: argv[0]'s base name from `/proc/<pid>/cmdline` (up to the first NUL), falling back to `/proc/<pid>/comm` when cmdline is empty (kernel threads, zombies).

- [ ] **Step 1: Write the failing test**

`TestNameIsArgvZeroNotComm`: start `exec -a my-very-long-program-name sleep 5` via `bash -c` (skip if `bash` isn't on `PATH`); `Name(pid)` is `"my-very-long-program-name"` (comm would be `sleep`, and anything over 15 characters is cut in comm). Runs on both systems.

- [ ] **Step 2: Run to fail**

Run: `scripts/test-linux.sh -run TestName ./internal/proc/`
Expected: FAIL, got `"sleep"`. (Passes on the Mac already.)

- [ ] **Step 3: Implement** in `proc_other.go`.

- [ ] **Step 4: Run to pass** on Linux and the Mac.

- [ ] **Step 5: Commit**

```bash
git add internal/proc
git commit -m "Name a process by its argv[0] on Linux, as on macOS"
```

---

### Task 4: Talking to the Linux desktop: notifications, Reduce motion, the systemd scope, sandboxes

**Files:**
- Create: `internal/desktop/bus.go`, `internal/desktop/notify.go`, `internal/desktop/motion.go`, `internal/desktop/scope.go`, `internal/desktop/sandbox.go`
- Modify: `go.mod`, `go.sum` (`go get github.com/godbus/dbus/v5@latest`)
- Test: `internal/desktop/desktop_test.go`

**Interfaces:**
- Produces:
  - `type Bus interface { Call(dest, path, method string, args ...any) ([]any, error) }`: one method call; the reply's values with any `dbus.Variant` unwrapped (recursively for a variant in a variant, which the portal returns).
  - `func SessionBus() (Bus, error)`: the session bus via godbus (`dbus.ConnectSessionBus`), with a 2 s limit on each call. Errors when there's no session bus (macOS, a container).
  - `func Notify(b Bus, title, body string) error`: calls `org.freedesktop.Notifications.Notify` on `org.freedesktop.Notifications` at `/org/freedesktop/Notifications` with `("InOut", uint32(0), "", title, body, []string{}, map[string]dbus.Variant{}, int32(-1))`.
  - `func ReduceMotion(b Bus, run func(name string, args ...string) (string, error), home string) bool`: the portal first (`org.freedesktop.portal.Settings.ReadOne` on `org.freedesktop.portal.Desktop` at `/org/freedesktop/portal/desktop` with `("org.freedesktop.appearance", "reduced-motion")`: `uint32(1)` is true, `uint32(0)` false); when that errors (nil `b` counts), `gsettings get org.gnome.desktop.interface enable-animations` through `run` (`false` is true, `true` false); when that errors, `AnimationDurationFactor` in the `[KDE]` group of `<home>/.config/kdeglobals` (a value of `0` is true); otherwise false.
  - `func StartScope(b Bus, pid int) (string, error)`: calls `org.freedesktop.systemd1.Manager.StartTransientUnit` on `org.freedesktop.systemd1` at `/org/freedesktop/systemd1` with the name `inout-server-<pid>.scope`, mode `"fail"`, properties `PIDs` = `[]uint32{pid}` and `CollectMode` = `"inactive-or-failed"`, and no aux units. Returns the unit name. (The property list is `[]struct{ Name string; Value dbus.Variant }`; aux is `[]struct{ Name string; Props []struct{ Name string; Value dbus.Variant } }`.)
  - `func Sandbox(getenv func(string) string, exists func(string) bool) string`: `"flatpak"` when `/.flatpak-info` exists; `"toolbox"` or `"distrobox"` or `"container"` when `/run/.containerenv` exists or `container` is set (the value of `container`, or `TOOLBOX_PATH`/`DISTROBOX_ENTER_PATH` set, decide which word); `""` on the host.
- The package builds and its tests run on macOS too; callers decide when to use it.

- [ ] **Step 1: Write the failing tests** with a `fakeBus` that records each call (dest, path, method, args) and returns set replies or errors.
  - `TestNotifyCall`: dest, path, method as above; `args[3] == "InOut"`-titled call has `args[3]` the title and `args[4]` the body; `args[7] == int32(-1)`.
  - `TestReduceMotionOrder` table: portal `uint32(1)` → true and `run` never called; portal error, gsettings `"false\n"` → true; portal error, gsettings error, kdeglobals `[KDE]\nAnimationDurationFactor=0\n` → true; same with `=0.5` → false; nothing works → false; nil bus → goes straight to gsettings.
  - `TestStartScopeCall`: method `org.freedesktop.systemd1.Manager.StartTransientUnit`, `args[0] == "inout-server-4242.scope"`, `args[1] == "fail"`, the properties hold `PIDs` with `[]uint32{4242}` and `CollectMode` `"inactive-or-failed"`; returns the name.
  - `TestSandbox` table: nothing → `""`; `/.flatpak-info` → `"flatpak"`; `/run/.containerenv` with `TOOLBOX_PATH` → `"toolbox"`; `container=podman` with `DISTROBOX_ENTER_PATH` → `"distrobox"`; `container=docker` → `"container"`.
  - `TestUnwrapVariants`: a `dbus.MakeVariant(dbus.MakeVariant(uint32(1)))` comes back as `uint32(1)` (test the unwrapping helper the real bus uses).

- [ ] **Step 2: Run to fail** - `go test ./internal/desktop/`

- [ ] **Step 3: Implement** the files above, then `go get github.com/godbus/dbus/v5@latest`.

- [ ] **Step 4: Run to pass** on the Mac and with `scripts/test-linux.sh ./internal/desktop/`.

- [ ] **Step 5: Commit**

```bash
git add internal/desktop go.mod go.sum
git commit -m "Talk to the Linux desktop over D-Bus: notifications, Reduce motion, a systemd scope, and spotting a sandbox"
```

---

### Task 5: Copying and Reduce motion work on Linux

**Files:**
- Create: `internal/clipboard/clipboard.go`
- Modify: `internal/app/selection.go` (`pbcopy`), `internal/app/motion.go` (`systemReduceMotion`)
- Test: `internal/clipboard/clipboard_test.go`, `internal/app/motion_test.go` (exists, add to it)

**Interfaces:**
- Consumes: `desktop.SessionBus`, `desktop.ReduceMotion` (Task 4).
- Produces:
  - `var ErrNoTool = errors.New("no clipboard tool: install wl-clipboard (Wayland) or xclip (X11)")`
  - `func Way(goos string, getenv func(string) string, lookPath func(string) (string, error)) []string`: the command to copy with, or nil. darwin: `pbcopy`. Otherwise: `WAYLAND_DISPLAY` set and `wl-copy` found → `wl-copy`; `DISPLAY` set and `xclip` found → `xclip -selection clipboard`; `DISPLAY` set and `xsel` found → `xsel --clipboard --input`; else nil.
  - `func Copy(text string) error`: `Way` for this system, the text on stdin, stdout and stderr not captured (`wl-copy` and `xclip` leave a process behind holding the clipboard, which must not keep `Run` waiting), a 2 s limit. No way: `ErrNoTool`.
  - In `selection.go`, `pbcopy` keeps its name (so `model.go` is untouched) and becomes `return clipboard.Copy(text)`, with its comment saying the name is renamed in part 2.
  - In `motion.go`, `systemReduceMotion` keeps macOS as it is and on Linux returns `desktop.ReduceMotion(bus, run, home)`, where `bus` is `desktop.SessionBus()` (nil on error) and `run` runs a command with `reduceMotionWait`.
- The OSC 52 fallback (copying through the terminal when there's no tool) is part 2: it needs a `tea.Cmd` from the app's update loop, in `model.go`.

- [ ] **Step 1: Write the failing tests**
  - `TestWay` table: darwin → `[pbcopy]`; linux with `WAYLAND_DISPLAY=wayland-0` and `wl-copy` found → `[wl-copy]`; Wayland set but no `wl-copy`, `DISPLAY=:0`, `xclip` found → `[xclip -selection clipboard]`; only `xsel` → `[xsel --clipboard --input]`; no display variables → nil; Wayland with only `xclip` and no `DISPLAY` → nil.
  - `TestCopyDoesNotWaitForAForkedTool` (Linux only, skip elsewhere): a fake `wl-copy` script on a temp `PATH` that reads stdin to a file then runs `sleep 30 &` with its output inherited; `Copy` returns within 2 s and the file holds the text.
  - `TestSystemReduceMotionLinux` (Linux only): with a temp `HOME` holding `.config/kdeglobals` `AnimationDurationFactor=0`, no session bus and no `gsettings` on `PATH`, `systemReduceMotion()` is true.

- [ ] **Step 2: Run to fail** - `go test ./internal/clipboard/` and `scripts/test-linux.sh ./internal/clipboard/ ./internal/app/`

- [ ] **Step 3: Implement.**

- [ ] **Step 4: Run to pass** on both, plus `go test -race ./internal/app/` on the Mac (copy mode's tests must still pass with the real `pbcopy` replaced by their stub).

- [ ] **Step 5: Commit**

```bash
git add internal/clipboard internal/app/selection.go internal/app/motion.go internal/app/motion_test.go
git commit -m "Copy with wl-copy, xclip or xsel on Linux, and read the desktop's Reduce motion there"
```

---

### Task 6: One build script, and setup on a new machine

**Files:**
- Create: `scripts/build`, `scripts/setup`
- Modify: `internal/version/version.go` (add `Source`)

**Interfaces:**
- Produces:
  - `version.Source string`: the absolute path of the checkout the binary was built from; `""` for a build that didn't set it (`make build` until part 2, `go test`).
  - `scripts/build`: run from anywhere; builds `<repo>/bin/inout` with `-ldflags "-X github.com/AaronMachin/inout/internal/version.Version=$(git describe --always --dirty) -X github.com/AaronMachin/inout/internal/version.Source=<repo>"`. Prints nothing on success.
  - `scripts/setup`: run from anywhere. Finds `go` on `PATH`, else `/home/linuxbrew/.linuxbrew/bin/go` or `/opt/homebrew/bin/go` (added to `PATH` for the build). No `go`: prints "Go isn't installed. Install it with: brew install go" and exits 1 before anything else. No `git`: same with `git`. When the repo is `${INOUT_STATE_DIR:-$HOME/.local/share/inout}/source` and has `vX.Y.Z` tags, checks out the newest (`git tag --list 'v*' --sort=-v:refname`, first one matching `^v[0-9]+\.[0-9]+\.[0-9]+$`) detached. Runs `scripts/build`. Installs to `${INOUT_BIN_DIR:-$HOME/.local/bin}/inout` by copying to a temp file in that folder and `mv` over (never writing in place). Runs `<bin dir>/inout restart` (which does nothing with no server). Then runs `<bin dir>/inout install-claude` (part 2 changes this to `inout setup`). Prints one line per step.

- [ ] **Step 1: Add `Source` and write both scripts.**

- [ ] **Step 2: Verify the build script**

Run: `scripts/build && bin/inout version && go version -m bin/inout | grep -o 'version.Source=[^ ]*'`
Expected: the `git describe` output, then `version.Source=<this worktree's path>`.

- [ ] **Step 3: Verify setup in the Linux container**, which has no Claude and nothing of A's

Run (from the worktree): `docker run --rm --user 1000:1000 -v $PWD:/repo:ro -v $(go env GOMODCACHE):/go/pkg/mod:ro -e HOME=/tmp/h -e GOCACHE=/tmp/gc -e GOFLAGS=-mod=mod -e GOPROXY=off golang:1.26 sh -c 'git config --global --add safe.directory "*"; mkdir -p /tmp/h/.local/share/inout && git clone -q /repo /tmp/h/.local/share/inout/source && git -C /tmp/h/.local/share/inout/source tag v0.0.1 && /tmp/h/.local/share/inout/source/scripts/setup; echo exit $?; /tmp/h/.local/bin/inout version'`
Expected: the setup lines, `install-claude` saying it couldn't find claude (exit 1 from setup is fine here), then `v0.0.1`. (Commit the scripts first if the clone doesn't see them, or clone with the working tree copied in, as `test-linux.sh` does.) Repeat with `PATH` stripped of Go (`PATH=/usr/bin:/bin`) and expect "Go isn't installed" and exit 1.

- [ ] **Step 4: Commit**

```bash
git add scripts/build scripts/setup internal/version
git commit -m "Build through one script that records where a build came from, and set up a new machine with scripts/setup"
```

---

### Task 7: The updater's steps: fetch, newest tag, build, probe, install, undo

**Files:**
- Create: `internal/update/update.go`, `internal/update/git.go`, `internal/update/install.go`, `internal/update/state.go`
- Test: `internal/update/update_test.go`, `internal/update/install_test.go`

**Interfaces:**
- Consumes: `version.Version`, `version.Source` (Task 6).
- Produces:
  - `var LinuxSafe = false`: set to `true` by Task 2 if it fixed the bug, otherwise by part 2 when it does. While false, `Eligible` refuses on Linux.
  - `func Eligible(goos, ver, source, stateDir, exe, home string) (bool, string)`: true only when `ver` matches `^v\d+\.\d+\.\d+$`, `source == filepath.Join(stateDir, "source")` and that folder holds `.git`, and `exe` resolved through links is `<home>/.local/bin/inout`; plus `goos != "linux" || LinuxSafe`. The string says why not, in A's terms: "this is a build of e34c3b8-dirty from /Users/a/inout, not a release", "Updates on Linux are off until tabs survive a new build", and so on; when eligible, "on, from <source> (origin <url>)" is the caller's to add.
  - `func Newer(a, b string) bool` and `func Newest(tags []string) string` (`""` when none is a release).
  - `func Fetch(ctx context.Context, dir string) error`: `git -C dir fetch --tags --quiet origin` with a 60 s limit (`FetchLimit`, a variable for tests), env `GIT_TERMINAL_PROMPT=0` and `GIT_SSH_COMMAND=ssh -o BatchMode=yes`, stdin `/dev/null`.
  - `func Tags(ctx context.Context, dir string) ([]string, error)`.
  - `func Build(ctx context.Context, dir, tag string, log io.Writer) (string, error)`: `git -C dir checkout --quiet --detach tag`, then `dir/scripts/build` with output to `log`; returns `dir/bin/inout`. A checkout failure says "the clone at <dir> has local changes" when `git status --porcelain` is non-empty.
  - `func Probe(ctx context.Context, bin, tag string) error`: `bin version` prints exactly `tag`, and `bin hold --can-resume` exits 0, each within 5 s.
  - `func Install(newBin, dest string) error`: refuses when `dest` is a link ("<dest> is a link to <target>, so it isn't replaced"); hard-links `dest` to `dest + ".old"` (removing an old `.old` first) when `dest` exists; copies `newBin` to a temp file in `dest`'s folder, `chmod 0755`, renames over `dest`.
  - `func Undo(dest string) error`: renames `dest + ".old"` over `dest`; none: "there's no previous build to go back to".
  - `type State struct { LastCheck time.Time; Newest, Failed, FailedErr string }` (JSON fields `lastCheck`, `newest`, `failed`, `failedErr`), `func LoadState(path string) State` (missing or broken file: zero `State`), `func (s State) Save(path string) error` (atomic write).
  - `type Result struct { From, To string; Installed bool; Note string }` and `func Run(ctx context.Context, o Options) (Result, error)` with `type Options struct { Dir, Dest, Version, StatePath string; Log io.Writer; Force bool }`: Fetch, Tags, Newest; nothing newer → `Result{Note: "up to date"}`; newer but equal to `State.Failed` and not `Force` → skip with a note; Build, Probe, Install; records `LastCheck`, `Newest`, and `Failed`/`FailedErr` (cleared on success) in the state file. It doesn't check `Eligible` (callers do) and doesn't swap the server (part 2).

- [ ] **Step 1: Write the failing tests.** A helper makes a temp "remote" repo whose `scripts/build` writes `bin/inout` as a shell script printing its tag for `version` and exiting 0 for `hold --can-resume` (and a second variant that exits 1 for it), tags it, and clones it as the "source".
  - `TestEligible` table: release build from the clone, exe is `<home>/.local/bin/inout` → true; `v0.1.0-3-gabc123` → false, says "not a release"; `Source` is `/Users/a/inout` → false; exe elsewhere → false; linux with `LinuxSafe` false → false and the Linux sentence; linux with it true → true.
  - `TestNewest`: `[v0.9.0 v0.10.0 v1.0.0-rc1 nightly]` → `v0.10.0`; `[]` → `""`; `Newer("v0.10.0", "v0.9.0")` true, `Newer("v0.1.0", "v0.1.0")` false, `Newer("v0.1.0", "e34c3b8")` true (anything is newer than a non-release).
  - `TestFetchNeverPrompts`: origin set to `ssh://git@127.0.0.1:1/x.git`, `FetchLimit` 5 s; `Fetch` returns an error within 6 s.
  - `TestRunInstallsNewerTag`: remote gets `v0.2.0`; `Run` with `Version: "v0.1.0"` returns `To: "v0.2.0", Installed: true`; `dest` prints `v0.2.0`; `dest.old` exists; the state file has `newest: v0.2.0` and no `failed`.
  - `TestRunUpToDate`: same tag → `Note: "up to date"`, nothing installed.
  - `TestRunDirtyClone`: a tracked file in the clone edited → error mentions "local changes", `dest` unchanged.
  - `TestRunRemembersFailedTag`: the probe variant that fails → error; state `failed: v0.2.0`; a second `Run` doesn't build again (the build log is empty); with `Force` it does.
  - `TestInstallRefusesLink`: `dest` a symlink → error names the target, link untouched.
  - `TestUndo`: after an install, `Undo` puts the previous binary back; with no `.old` the error is the sentence above.

- [ ] **Step 2: Run to fail** - `go test ./internal/update/`

- [ ] **Step 3: Implement.** If Task 2 fixed the Linux bug, set `LinuxSafe = true` in this task with a comment naming the test that proves it.

- [ ] **Step 4: Run to pass** on the Mac and `scripts/test-linux.sh ./internal/update/`.

- [ ] **Step 5: Commit**

```bash
git add internal/update
git commit -m "Add the updater's steps: fetch tags, pick the newest release, build it, check it, install it beside the old one"
```

---

### Task 8: `scripts/release`

**Files:**
- Create: `scripts/release`

**Interfaces:**
- Produces: `scripts/release [--dry-run]`, `BUMP=patch|minor|major` (default `patch`), `SKIP_TESTS=1` for its own verification only. Refuses (exit 1, one line saying why) unless: on `main`; `git status --porcelain` empty; after `git fetch origin`, `HEAD` equals `origin/main`; a remote named `github` exists (else prints `git remote add github git@github.com:AaronMachin/inout.git`). Runs `go test -race ./...` and `scripts/test-linux.sh` unless `SKIP_TESTS=1`. Next version from the newest `vX.Y.Z` tag (`v0.1.0` when there's none). Prints "Release vX.Y.Z: tag main (<short sha>) and push main and the tag to origin and github? [y/N]"; `--dry-run` prints that line without the question and exits 0. On `y`: `git tag -a vX.Y.Z -m "InOut vX.Y.Z"`, `git push origin main vX.Y.Z`, `git push github main vX.Y.Z`. A push failing after the tag is made prints which remote failed and the command to retry; the tag stays.

- [ ] **Step 1: Write the script.**

- [ ] **Step 2: Verify in temp repos** (never in `~/inout` or the worktree's real remotes)

Run a shell block that: makes two bare repos `o.git` and `g.git` in a temp folder; clones `o.git`, commits a file on `main`, pushes; copies `scripts/release` in (uncommitted is fine if `.gitignore`d, or commit it); `git remote add github <g.git>`; then
- `SKIP_TESTS=1 scripts/release --dry-run` → "Release v0.1.0: ..."
- `echo y | SKIP_TESTS=1 scripts/release` → `git -C o.git tag` and `git -C g.git tag` both list `v0.1.0`
- `echo y | SKIP_TESTS=1 BUMP=minor scripts/release` → `v0.2.0` (after a new commit pushed)
- with an uncommitted change → refuses, exit 1
- without the `github` remote → prints the `git remote add` line, exit 1
Expected: each as listed.

- [ ] **Step 3: Commit**

```bash
git add scripts/release
git commit -m "Add scripts/release: tag the next version and push it to both remotes"
```

---

### Task 9: `inout setup`'s steps, as functions

**Files:**
- Create: `internal/cli/setup.go`, `internal/cli/emojifont.go`
- Modify: `internal/cli/install.go` (use `findClaude` instead of `lookPath("claude", ...)`)
- Test: `internal/cli/setup_test.go`, `internal/cli/emojifont_test.go`

**Interfaces:**
- Consumes: `update.Eligible` (Task 7), `clipboard.Way` (Task 5), `desktop.Sandbox` (Task 4), `version.Version`, `version.Source`.
- Produces:
  - `func findClaude(getenv func(string) string, home string) (string, error)`: `PATH`, then `<home>/.local/bin/claude`, `<home>/.claude/local/claude`, `<home>/.npm-global/bin/claude`, `/opt/homebrew/bin/claude`, `/usr/local/bin/claude`, `/home/linuxbrew/.linuxbrew/bin/claude`; executable files only. Not found: `exec.ErrNotFound`. `InstallClaude` uses it, and its "couldn't find claude" message adds "Install it with: curl -fsSL https://claude.ai/install.sh | bash".
  - `func pathAdvice(path, home, shell string) (needed bool, rcFile, line string)`: needed when no `PATH` entry, after cleaning and expanding a literal `$HOME` or `~`, equals `<home>/.local/bin`. `rcFile` is `<home>/.zshrc` for a zsh `shell`, `<home>/.bashrc` for bash, `<home>/.profile` otherwise; `line` is `export PATH="$HOME/.local/bin:$PATH"`.
  - `func colourEmojiFont(fcList func() (string, error)) (bool, error)`: whether `fc-list : family` output has a family containing "color emoji" (any case).
  - `func writeEmojiFontConf(configHome string) (string, error)`: writes `<configHome>/fontconfig/conf.d/60-inout-color-emoji.conf` with the same rules as `~/.config/nvim/bin/fix-emoji-font` (reject `Noto Emoji` and `Symbola`, append `Noto Color Emoji` to every pattern), with a comment naming `inout setup --undo-emoji-font`. Returns `errFloattermFontConf` (message: "the floatterm's 60-floatterm-color-emoji.conf already does this") without writing when that file is in the same folder. `func removeEmojiFontConf(configHome string) error`.
  - `func emojiFontInstallHint(sandbox string, osRelease string) string`: Bazzite or any `VARIANT_ID` ending in `-atomic`/Silverblue/Kinoite (from `/etc/os-release` text) → `rpm-ostree install google-noto-color-emoji-fonts, then reboot`; Fedora → `sudo dnf install google-noto-color-emoji-fonts`; Debian/Ubuntu → `sudo apt install fonts-noto-color-emoji`; else `install Noto Color Emoji`. Each followed by `Or set "tabIcons": "symbols"` once part 2 adds symbols (leave that sentence out until then).
  - `type setupEnv struct { getenv func(string) string; home, goos, exe, stateDir string; ask func(string) bool; fcList func() (string, error); osRelease string; exists func(string) bool; lookPath func(string) (string, error) }` and `func runSetup(e setupEnv, stdout, stderr io.Writer) int`: steps 1 to 6 of the spec's `inout setup` in order, one line per change, and a final summary ("Everything was already set up" when nothing changed). Step 1 and 2 call `InstallClaude`'s internals with the found path. Step 3 asks with `ask` and appends `line` to `rcFile` on yes (nil `ask`: only says so). Step 4 prints `Eligible`'s sentence prefixed "Updates: on, " or "Updates: off, ". Steps 5 and 6 only on Linux. When `desktop.Sandbox` isn't `""`, the first line says "InOut is running inside <word>: keeping tabs alive after the terminal closes and notifications may not work here."
  - The `inout setup` command itself (`cmd/inout/main.go`) and the server's repair-on-start check are part 2.

- [ ] **Step 1: Write the failing tests** (every one with a temp `HOME`, `CLAUDE_SETTINGS_FILE` in it, and a `PATH` of temp folders only)
  - `TestFindClaude`: on `PATH` → that one; not on `PATH` but at `<home>/.local/bin/claude` → that; a non-executable file there is skipped; nowhere → `exec.ErrNotFound`.
  - `TestPathAdvice` table: `PATH=/usr/bin:/home/a/.local/bin` → not needed; `/home/a/.local/bin/` (trailing slash) → not needed; `$HOME/.local/bin` literal → not needed; `~/.local/bin` → not needed; `/usr/bin` with `/bin/zsh` → needed, `.zshrc`; with `/bin/bash` → `.bashrc`; with `/bin/fish` → `.profile`.
  - `TestColourEmojiFont`: `"Noto Color Emoji\nDejaVu Sans\n"` → true; `"Noto Emoji\n"` → false; an error → the error.
  - `TestWriteEmojiFontConf`: writes the file, contains `<rejectfont>`, `Symbola` and `Noto Color Emoji`; with the floatterm's file present → `errFloattermFontConf` and nothing written; `removeEmojiFontConf` removes it and is fine when it's gone.
  - `TestEmojiFontInstallHint`: `ID=bazzite` → contains `rpm-ostree install google-noto-color-emoji-fonts`; `ID=fedora` → `dnf`; `ID=ubuntu` → `apt`.
  - `TestRunSetupFresh` (goos `linux`): a fake `claude` script on `PATH` that records its arguments and answers `mcp get` with exit 1; no `.local/bin` on `PATH`, `ask` says yes, `fcList` has no colour font, `osRelease` `ID=bazzite`: output has "Added inout hook for SessionStart.", "Registered the inout MCP server.", the `.bashrc` line appended once, "Updates: off, ", and the rpm-ostree hint; exit 0.
  - `TestRunSetupTwiceChangesNothing`: running again (with the fake `claude` now answering `mcp get` with this binary's path) prints "Everything was already set up".
  - `TestRunSetupNoClaude`: no `claude` anywhere → prints the install command, still does the `PATH` step, exits 1.
  - `TestRunSetupInSandbox`: `exists` reports `/.flatpak-info` → first line mentions "inside flatpak".

- [ ] **Step 2: Run to fail** - `go test ./internal/cli/`

- [ ] **Step 3: Implement.**

- [ ] **Step 4: Run to pass** on the Mac and `scripts/test-linux.sh ./internal/cli/`; the existing `install_test.go` must still pass.

- [ ] **Step 5: Commit**

```bash
git add internal/cli
git commit -m "Give inout setup its steps: find Claude Code wherever it's installed, PATH, update status, and the emoji font on Linux"
```

---

### Task 10: The whole branch on both systems, and what part 2 picks up

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-setup-updates-linux-design.md` (a short "Part 1 status" section at the end: what's built on `linux`, what Task 2 found, anything part 2 must know)

- [ ] **Step 1: Run everything**

Run: `go vet ./... && go test -race ./... && scripts/test-linux.sh && ARCH=arm64 scripts/test-linux.sh`
Expected: all `ok` on the Mac; on Linux, at most `TestCtrlZLeavesJobInInnerShellStopped` failing, and `TestSwapRightAfterANewTabKeepsIt` too only if Task 2 couldn't fix it outside the plugin build's files.

- [ ] **Step 2: Check no forbidden file changed**

Run: `git diff --stat main...linux` and compare against Global Constraints' list.
Expected: none of those files except `go.mod` and `go.sum`.

- [ ] **Step 3: Write the status section and commit**

```bash
git add docs/superpowers/specs/2026-12-04-setup-updates-linux-design.md
git commit -m "Say what part 1 of setup, updates and Linux built and what part 2 picks up"
```

The branch stays unmerged; part 2 starts by rebasing it on `main` after the plugin merge.
