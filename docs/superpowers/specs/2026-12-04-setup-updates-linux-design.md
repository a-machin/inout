# Setup, updates and Linux design

This document outlines the "Setup, updates and Linux" stage in `docs/roadmap.md`: one command that sets InOut up on a new machine, InOut updating itself, and InOut running on A's Linux home PC. It comes straight after the plugin system and before stage 3. It's written for a builder to plan from.

The research behind it is `docs/superpowers/research/2026-12-04-setup-updates-linux.md`: what's macOS-only today, what happens when the tests run on Linux, and how other tools ship and update.

## Why

A decided on 4 December that InOut should go on their Linux home PC, and that this stage comes before stage 3 so every later stage reaches both machines. A's words for setup: "I should run one command, it should just work - it can determine if claude is installed, etc". For updates, A doesn't want an app-style release pipeline: "I thought this was just a cli install? ... we could just check for updates, and pull them from git and the machines can make install".

## Goals

- One line on a new machine gets InOut built, installed and wired into Claude Code. Running `inout setup` again at any time fixes whatever has drifted (InOut moved, Claude Code reinstalled) and says what it changed.
- A machine set up that way updates itself when A makes a release: InOut notices, pulls, builds, installs, and offers to reload tabs onto the new build. Tabs keep running throughout, as they do for `make install` today.
- InOut works on Bazzite in Warp as it does on the Mac: notifications, copying, Reduce motion, and tabs surviving the window closing and a new build.
- The tests run on Linux as well as macOS, from the Mac.
- Tab icons that work where emoji draw badly, and a fix for the font when they do.

## Non-goals

- Release binaries, GitHub Releases, signing, notarising. Each machine builds from source (A, 4 December).
- Windows.
- Packaging (rpm, Flatpak, Homebrew).
- Sharing InOut with other people.
- `XDG_CONFIG_HOME` and `XDG_DATA_HOME`. The folders InOut uses are already the XDG defaults; honouring the variables is separate work and not in scope.

## Anti-goals

- An update that stops a running tab. That's the promise InOut is built on; on Linux it's currently broken (see "Linux"), and updates on Linux stay off until it's fixed.
- An update the Mac's development builds get overwritten by. A builds InOut on the Mac with `make install` from `~/inout`; nothing replaces those.
- Setup that changes things without saying so.

## Decided

A decided on 4 December 2026:

| Decision | What |
| --- | --- |
| Home PC | Bazzite's developer image (Bazzite DX: Fedora Atomic, so the system is read-only; it ships Homebrew, distrobox and Docker), with Warp as the terminal. How Warp is installed and the desktop aren't known; A said "let's just try it and go for it". So build for a normal shell on the host, and have `inout setup` say plainly when it finds itself in a Flatpak or container (`$container`, `/run/.containerenv`, `/.flatpak-info`) and what won't work there |
| Where the PC pulls from | GitHub (`https://github.com/AaronMachin/inout`, public, so no key on the PC). flashcloud stays `origin` for `~/inout`. `make release` pushes `main` and the tag to both |
| Updates come from git, built on each machine | No release binaries. A machine keeps a clone of the repo, and an update is a pull and a build. This replaces A's earlier pick in the pane of building on the Mac and uploading to GitHub, which also makes the question of paying Apple to sign builds no longer apply |
| A release is when A says | `make release` tags `main` with the next version and pushes the tag. Machines update to tags, never to whatever is on `main` |
| `make install` builds never update themselves | Only a build of a release tag, made from InOut's own clone (below), updates itself. A build from `~/inout` on the Mac stays exactly as A built it |

Claude's calls, for A to confirm (the first three A confirmed in the decisions pane as d12 to d14, and A approved the spec with the rest on 4 December):

| What | Answer | Why |
| --- | --- | --- |
| How an update lands | Built and installed in the background, then the server swaps itself for the new build once A has been idle a minute. A toast says what happened; tabs on the old build get `↻` and the usual reload (prefix then `L`) moves them over, asking first | Holders keep tabs running through a server swap, so installing costs nothing until A chooses to reload |
| The Linux server and systemd | On Linux the server asks the user's systemd for its own scope, so closing the terminal, logging out or memory pressure on the terminal's group can't take InOut's tabs with it. With no systemd it carries on as now | tmux's fix for the same problem; no extra program, and the server still starts the same way on both machines |
| One setup command | `git clone <repo> ~/.local/share/inout/source && ~/.local/share/inout/source/scripts/setup` on a new machine; `inout setup` after that | One line, and safe to run again |
| Where the clone lives | `~/.local/share/inout/source` (the state folder's `source`), not `~/inout` | Updating checks out tags in it, which would trample a working copy A develops in |
| Versions | `vMAJOR.MINOR.PATCH`. `make release` bumps the patch; `make release BUMP=minor` for the end of a stage. The first release is `v0.1.0` | Simple, and `git describe` gives exactly the tag for a clean checkout of it |
| How often to check | On server start (after a minute) and every 6 hours, plus `inout update` by hand | Releases are rare (when A says), so there's no point checking often |
| Copying on Linux | `wl-copy` under Wayland, then `xclip` or `xsel` under X11, then OSC 52 written to the app's terminal | GNOME's terminals don't take OSC 52, and whether Warp does on Linux isn't confirmed |
| Notifications on Linux | The freedesktop notification service over D-Bus, from Go (`github.com/godbus/dbus/v5`) | Works on KDE and GNOME without depending on `notify-send` being installed |
| Tab icons | `tabIcons` gains `"symbols"`: a coloured shape per tab, as the floatterm had | The floatterm's answer for terminals that draw emoji badly, and Warp was one |

## Approaches considered

| Approach | What it would take | Why not |
| --- | --- | --- |
| GitHub Releases built by GitHub Actions | A workflow builds on each tag, signs the checksums, uploads; InOut downloads and swaps the binary | A runs InOut as a CLI they build; a release pipeline, signing key and second remote is a lot of machinery for two machines |
| Built on the Mac, uploaded by hand | `make release` cross-builds, signs and uploads with `gh` | Same machinery minus CI; A picked it in the pane, then preferred building from source |
| **Each machine builds from its own clone (chosen)** | InOut fetches tags in its clone, checks out the newest, builds and installs | Needs Go and git on each machine. On Bazzite that's `brew install go` once (Bazzite ships Homebrew) |

## Setup

### On a new machine

```
git clone <repo URL> ~/.local/share/inout/source && ~/.local/share/inout/source/scripts/setup
```

On the PC that's `https://github.com/AaronMachin/inout`. Updates use the clone's `origin`.

`scripts/setup` is a plain `sh` script, not a make target, because Bazzite's read-only base may not have `make` (Claude's call, A to confirm). It needs only `git` and `go`. It first checks out the newest `vX.Y.Z` tag in the clone (detached), when there is one, so the build is a release build and updates itself from then on. Then it builds with `scripts/build` (below), installs to `~/.local/bin/inout` (as `make install` does, including `inout restart` if a server is running), then runs `inout setup`. If `go` isn't found, it stops before building and prints how to get it (`brew install go`; Bazzite ships Homebrew).

`scripts/build` is the one place the build command and its `-ldflags` live: `make build` calls it (once the Makefile can change, after the plugin merge), and so do `scripts/setup` and the updater. It sets `version.Version` from `git describe --always --dirty` as today, and also `version.Source`, the absolute path of the checkout it built from.

### `inout setup`

Each step checks first and only changes what's wrong, printing one line per change and a summary ("Everything was already set up" when nothing changed). It can be run any time. `inout install-claude` stays as another name for it; `--uninstall` still takes the Claude Code wiring out.

1. **Finds Claude Code.** `claude` on `PATH`, then `~/.local/bin/claude` (the native installer), `~/.claude/local/claude`, the npm global bin folder, `/opt/homebrew/bin`, `/home/linuxbrew/.linuxbrew/bin`. Not found: says so with the install command (`curl -fsSL https://claude.ai/install.sh | bash`), sets up the rest, and exits 1 so A notices.
2. **Hooks and MCP server.** Today's `install-claude`: `inout hook` for the six events, `inout mcp` registered as `inout`, both pointing at this binary's path. If they point at another path they're moved here.
3. **`PATH`.** If `~/.local/bin` isn't on `PATH`, says so and asks y/n to add `export PATH="$HOME/.local/bin:$PATH"` to the shell's rc file (`~/.zshrc` for zsh, `~/.bashrc` for bash, from `$SHELL`). Without a terminal to ask on, it only says so.
4. **Updates.** Says whether this build updates itself and why: "Updates: on, from ~/.local/share/inout/source (origin git@...)", or "Updates: off, this is a build of e34c3b8 from ~/inout". Checks `go`, `git` and `make` are findable for the updater.
5. **Linux only: emoji.** See "Emoji on Linux".
6. **Linux only: copying.** Says which way copying will work (`wl-copy`, `xclip`, or OSC 52 through the terminal) and, if it's OSC 52, that `rpm-ostree install wl-clipboard` (then a reboot) makes it reliable.

### Catching a moved InOut without running setup

When the server starts, it checks Claude Code's settings: if `inout hook` points at a path that no longer exists, or the `inout` MCP server runs one, it repairs both to the running binary (step 2 alone) and shows a toast, "Moved Claude Code's InOut hooks to ~/.local/bin/inout". A path that exists and is a different InOut is left alone (A may be trying a build). This never runs when `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` is set, so tests and trial runs never touch A's real Claude settings.

## Releases and updates

### Making a release (`make release`)

On the Mac, in `~/inout`, run by A (it pushes, and Claude sessions don't push; a Claude finishing a stage asks A whether to release):

1. Refuses unless on `main` with a clean tree and `main` matching `origin/main`.
2. Runs `make test` and the Linux tests (`make test-linux`, below). Either failing stops it.
3. Works out the next version from the newest `v*` tag (`v0.1.0` if none): patch by default, `BUMP=minor` or `BUMP=major`.
4. Makes an annotated tag on `main` and pushes `main` and the tag to `origin` (flashcloud) and to the remote named `github` (`git@github.com:AaronMachin/inout.git`). No `github` remote: it stops before tagging and prints the `git remote add` line. GitHub's `main` is an older commit of local `main` today, so the first push is an ordinary one, no force.

`make release` calls `scripts/release`, so the script can be written before the plugin merge and the target added after.

### Which builds update themselves

A build updates itself only when both hold:

- its version is exactly a release tag (`v0.4.0`, not `v0.4.0-3-gabc123` or `e34c3b8-dirty`), and
- it was built from InOut's own clone: `version.Source` is `~/.local/share/inout/source` (or `$INOUT_STATE_DIR/source`), and that folder is a git checkout. The running binary is `~/.local/bin/inout` (resolved through links).

So `make install` in `~/inout` on the Mac never updates itself, even straight after `make release` and even if a clone ever exists in the state folder, because its `version.Source` is `~/inout` (Claude's call: the source path is built in rather than inferred from what's on disk). `inout update` by hand works on any machine with the clone.

### The update

Done by the server, one at a time, logged to `update.log` in the state folder, with what happened last kept in `update.json` (last check, newest tag seen, last failure and on which tag):

1. `git -C <clone> fetch --tags --quiet origin`, with a 60 s limit, `GIT_TERMINAL_PROMPT=0` and SSH in batch mode so it never stops to ask for a password. Failing (offline, no key) is logged only.
2. The newest `vX.Y.Z` tag. Not newer than the running version: stop. Newer, but the same tag already failed to build: stop (it's retried when there's a newer one or by `inout update`).
3. `git checkout --quiet --detach <tag>` in the clone (the clone is InOut's own, so nothing of A's is in it), then `scripts/build` there. A failed build: toast "InOut v0.4.1 didn't build, see update.log", keep running the current build.
4. Probe the new binary: `bin/inout version` prints the tag, and `bin/inout hold --can-resume` succeeds (the check reload already uses). Either failing is treated as a failed build.
5. Install: hard-link the current `~/.local/bin/inout` to `inout.old`, copy the new binary to a temp file beside it, `chmod 755`, `rename` over `inout`. Never written in place: on macOS that gets the running process killed, and on Linux it fails while the binary runs.
6. Swap the server for the new build, as `inout restart` does, once no window has had a key or click for a minute and no popup needing an answer is open. Every tab keeps running on its holder. If the new build speaks a different socket protocol (`protocol.Version`), an open window couldn't reconnect to it, so the swap waits until no window is attached, and the toast says "InOut v0.5.0 installed - close and reopen InOut to finish" (Claude's call).
7. The new server shows a toast "InOut updated to v0.4.1" (and the notification centre keeps it). Tabs on the old build show `↻`; prefix then `L` or "Reload all tabs" moves them over, asking first as today. An open window is itself still the old build (it reconnects to the new server, as after `make install` today), so new things a window draws, like `"symbols"`, show once A reopens InOut; the toast adds "reopen InOut to see what's new" when the window's build differs. Windows don't restart themselves (Claude's call: re-running a full-screen program under A mid-keystroke is riskier than one reopen).

`inout update` does steps 1 to 6 now and prints each step, swapping the server straight away. On a build that doesn't update itself it explains why, and on one from `~/inout` asks y/n first, since it replaces A's own build. `inout update --check` only fetches and says what's newer. `inout update --undo` puts `inout.old` back and swaps the server.

**On Linux, updating stays off until the "a new build loses tabs" bug below is fixed and its test passes on Linux.** Until then the updater says "Updates on Linux are off until tabs survive a new build" and does nothing.

## Linux

Each macOS-only part and its Linux version. "Now" means it can be built while the plugin system is still being built; "after" means it waits for the plugin merge (see "Building alongside the plugin system").

| Part | Linux version | When |
| --- | --- | --- |
| **A new build loses tabs** (`TestSwapRightAfterANewTabKeepsIt` fails on Linux) | Find and fix the cause. This comes first: until it's fixed, every update and every `make install` on Linux closes every tab | Now (diagnosis); the fix lands wherever the cause is |
| Notifications (`osascript` in `server/notify.go`) | `org.freedesktop.Notifications.Notify` over the session D-Bus, in a new package. On macOS it stays `osascript` | Package now; wiring after (`notify.go` changes in the plugin build) |
| Copying (`pbcopy` in `app/selection.go`) | A new package choosing `wl-copy`, `xclip`/`xsel`, or OSC 52 (see Decided). OSC 52 needs the app's terminal, so the app passes a way to write to it | Now |
| Reduce motion (`defaults` in `app/motion.go`) | The desktop portal's `org.freedesktop.appearance` `reduced-motion`, then GNOME's `enable-animations`, then KDE's `AnimationDurationFactor` in `kdeglobals` | Now |
| The server in its own systemd scope | Before serving, the Linux server calls `org.freedesktop.systemd1.Manager.StartTransientUnit` on the user bus for `inout-server-<pid>.scope` holding its own pid, with `CollectMode=inactive-or-failed`. Holders it starts land in that scope. No user bus or a refusal: logged, carry on | After (in the server's start-up) |
| A process's name (`proc_other.go` reads `comm`) | argv[0] from `/proc/<pid>/cmdline`, `comm` when that's empty, matching macOS | Now |
| The tests | `TestCtrlZLeavesJobInInnerShellStopped` pastes a line ending in a newline; bash 5.1+ doesn't run a pasted newline (bracketed paste). Type Enter as a key instead | After (`server/claude_test.go` changes in the plugin build) |

### Running the tests on Linux

`make test-linux` runs `go test -race ./...` in a `golang` container (Docker, which the Mac has through Rancher Desktop): the repo copied in, the module cache mounted read-only, `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temp folders, `INOUT_SOCKET` and `INOUT_TAB_ID` blank, as an ordinary user. It's amd64 by default (Bazzite's architecture; Docker emulates it on Apple silicon) with `ARCH=arm64` for speed. The container needs `bash`, `zsh` and `procps`, which the plain image has (`zsh` installed in the image the script builds). The script lives in `scripts/test-linux.sh`; the Makefile target is added after the plugin merge.

The container isn't Bazzite or a desktop: D-Bus, systemd, Wayland and Warp aren't there. Code that talks to them is written behind small interfaces and tested with fakes; the real thing is checked by hand on the home PC (below).

## Emoji on Linux

- `tabIcons` gets a third value, `"symbols"`: each tab shows one of 8 shapes (● ■ ▲ ◆ ★ ♥ ♠ ♣) in one of 8 colours from the theme, worked out from its emoji so a tab keeps the same symbol, and never two the same up to 64 tabs. As the floatterm did.
- `inout setup` on Linux, when `tabIcons` is `"emoji"`: checks for a colour emoji font with `fc-list`. None: prints `rpm-ostree install google-noto-color-emoji-fonts` (then reboot) for Bazzite and Fedora Atomic, `dnf` or `apt` for others, or suggests `"tabIcons": "symbols"`. Installed: asks y/n to write `~/.config/fontconfig/conf.d/60-inout-color-emoji.conf` (what `fix-emoji-font` writes: Noto Color Emoji as every font's fallback, the black-and-white emoji fonts left out) and rebuild the font cache, then says to quit Warp completely and reopen it. If the floatterm's `60-floatterm-color-emoji.conf` is already there, it says so and writes nothing. `inout setup --undo-emoji-font` removes InOut's file.
- If emoji still draw badly in Warp after that, `"symbols"` is the answer; setup says so.

## Checks by hand on the home PC

These can't be tested from the Mac:

- Shift+Enter reaches Claude as a new line, and Ctrl+Shift+n moves to the next tab, in Warp on Linux (needs Warp's kitty keyboard support there).
- Copying in copy mode reaches the clipboard, and which way it went (`inout setup` says).
- A notification shows when a Claude tab you're not on needs you, with no window open.
- Closing Warp completely leaves tabs running; `systemctl --user status 'inout-server-*'` shows the scope.
- `inout update` after a `make release` on the Mac: tabs keep running, the toast shows, reload works.
- Emoji or symbols in the tab bar look right.

## Building alongside the plugin system

The plugin build (branch `plugins` in `~/inout-plugins`) changes most of `internal/app`, `internal/server`, `internal/cli`, `internal/paths`, `internal/settings`, `internal/keys`, `internal/mcp`, `cmd/inout/main.go`, the `Makefile` and the README. Work that stays out of those files can start now in its own worktree (`~/inout-linux`, branch `linux` from `main`); the rest waits for the plugin merge.

| Now | After the plugin merge |
| --- | --- |
| Diagnosing "a new build loses tabs" on Linux (and the fix, if it's in `internal/holder` or `internal/client`) | Its fix, if it's in `internal/server` |
| `scripts/test-linux.sh`, `scripts/setup`, `scripts/build`, `scripts/release` | `make test-linux`, `make release`, and `make build` calling `scripts/build`, in the Makefile |
| New packages: the updater's git and install steps (`internal/update`), notifications, clipboard and Reduce motion for Linux, the systemd scope call | Wiring notifications into `server/notify.go`, the scope call into server start-up, the updater into the server, the update toasts (they use the plugin system's toasts) |
| Copying through the new package (`app/selection.go`), Reduce motion (`app/motion.go`) | `"symbols"` (touches `settings`, `app/tabbar.go`, `app/toast.go`, `server/tabs.go`) |
| `proc_other.go` reading argv[0] | `inout setup` and `inout update` as commands (`cmd/inout/main.go`), the repair check on server start |
| `internal/cli/install.go` growing into setup's steps 1 to 6 (it isn't touched by the plugin build) | The Ctrl+Z test fix in `server/claude_test.go`, README, roadmap |

The `linux` branch is rebased on `main` after the plugin merge, as InOut always merges.

Two plans (Claude's call): one now, in full detail, for the "Now" column; a second written against `main` once the plugin system has merged, since its toasts, notification centre and Makefile can't be planned against reliably before then.

## Open questions

- How Warp is installed on the PC (layered rpm, AppImage or Flatpak) and whether shells start inside a distrobox. A doesn't know; the first time `inout setup` runs there will say. A Flatpak Warp or a distrobox shell would mean follow-up work.

## Left to the builder

- Package names and layout for the new packages.
- How the server tells it's been idle a minute (it already sees every key and click).
- The wording of setup's and update's lines, within the examples above.
- Whether D-Bus calls use `godbus/dbus/v5` directly or a thin wrapper.

## Part 1 status

Part 1 is built on the `linux` branch in `~/inout-linux` (from 527c387, ending with the final review's fixes) and isn't merged. Part 2 starts by rebasing it on `main` once the plugin system has merged. `go.mod` and `go.sum` will need a small merge for godbus.

What's on the branch:

| Piece | Where | State |
| --- | --- | --- |
| Running the tests in a Linux container | `scripts/test-linux.sh` | Built. Uses the Mac's own arch by default, because emulated amd64 times out in 5 more tests |
| Holder race (a tab's pty used after it was closed) | `internal/holder/holder.go` | Fixed, with a test |
| Process name from argv[0] on Linux | `internal/proc/proc_other.go` | Built |
| Notifications, Reduce motion, systemd scope and sandbox check | `internal/desktop` | Built as functions. Nothing calls notifications or the scope yet |
| Clipboard on Linux (wl-copy, xclip, xsel) | `internal/clipboard`, `app/selection.go` | Built and used by copy mode |
| Reduce motion on Linux | `app/motion.go` | Built and used |
| Build, setup and release scripts | `scripts/build`, `scripts/setup`, `scripts/release` | Built. `release` has only been run against throwaway local remotes |
| Updater steps (fetch, pick the newest tag, build, check, install, undo) | `internal/update` | Built as functions. Updates on Linux stay off (`LinuxSafe=false`) until the tab-loss fix below |
| `inout setup`'s steps 1 to 6 | `internal/cli/setup.go`, `emojifont.go`, `install.go` | Built as functions. The command itself is part 2 |

Tests on d79b13e: everything passes on the Mac. On Linux, two tests fail, both expected:
- `TestSwapRightAfterANewTabKeepsIt`. This is the "a new build loses tabs on Linux" bug: a tab that is still starting when a restart arrives gets hung up. The fix is in `internal/server`, which the plugin build owns, so it's written up as steps in the research doc under "Fix (part 2)".
- `TestCtrlZLeavesJobInInnerShellStopped`. Bash 5.2's bracketed paste stops the test's pasted command from running. Test fix in part 2.

`TestKeyAnswersNeedsYou` sometimes fails on Linux too (git answers before the client says hello). That's a timing problem in the test, also written up for part 2.

What part 2 needs to know:
- Turn `update.LinuxSafe` on only after the tab-loss fix is in and `TestSwapRightAfterANewTabKeepsIt` passes with `-count=10`.
- `findClaude` is called `findClaudeBinary`, because `hook.go` already has a `findClaude` (the one that finds Claude's process).
- When the `inout setup` command is wired up, it must pass a real `lookPath` (step 6 calls `clipboard.Way` with it and would crash on nil), an `fcCache` that runs `fc-cache`, and the `tabIcons` setting (setup currently assumes emoji).
- `Eligible` gives no sentence when updates are on, so setup prints "Updates: on, from <state dir>/source" without the git remote. The spec's example adds "(origin ...)".
- `update.Undo` is now `Undo(dest, statePath, undone)`: it records the undone tag as failed, so the next check doesn't install it again. `inout update --undo` passes the state path and the tag.
- `scripts/build` exits 127 when it can't find `go` or `git`, and the updater doesn't count that against the release. A machine with no `go` will fail every check, so the toast for that shouldn't show every minute.
- No release can be made until part 2: `scripts/release` needs both test runs to pass, and the two Linux failures above (and the flaky `TestKeyAnswersNeedsYou`) are fixed in part 2. Fix those first.
- Left for part 2 by the final review:
  - Fetch sets `GIT_SSH_COMMAND`, which overrides a `core.sshCommand` in the clone. Check that the Mac's remote doesn't need a key set that way.
  - Nothing stops `inout update` by hand and the server's timer running the updater at once. The spec says one at a time, so part 2 needs a lock.
  - A release tag that's re-made stops every later fetch ("would clobber existing tag"). Never re-make a tag, or fetch with `--force`.
  - Connecting to the session bus has no time limit, so a stuck bus leaves the Reduce motion read waiting.
  - `scripts/setup` checks for `make`, which nothing uses any more.
  - A test for the 60 s fetch limit with a server that never answers (checked by hand in the final review), the colour-font branches in the run-twice setup test, and lower-casing `Eligible`'s Linux sentence so setup doesn't print "Updates: off, Updates on Linux...".
