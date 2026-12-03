# Setup, updates and Linux: research

This document collects what was found before designing the "Setup, updates and Linux" stage (`docs/roadmap.md`): what in InOut is macOS-only today, what happens when the tests run on Linux, how comparable tools ship releases and update themselves, and how each macOS-only part could work on Linux. It's the background for the design spec (`docs/superpowers/specs/2026-12-04-setup-updates-linux-design.md`), not the design itself.

Web sources were read on 4 December 2026. Anything not confirmed from a primary source is marked "not verified".

## What InOut does today that is macOS-only

Read from `main` at e34c3b8. InOut already builds and passes `go vet` for Linux (`GOOS=linux GOARCH=amd64`), because the two places that use macOS kernel calls already have a `!darwin` version reading `/proc`.

| Part | Where | What it does on macOS | On Linux today |
| --- | --- | --- | --- |
| Notifications | `internal/server/notify.go` (`macNotify`) | `osascript -e 'display notification ...'` | `osascript` doesn't exist, so every notification is logged as failed and nothing shows |
| Clipboard | `internal/app/selection.go` (`pbcopy`), used by copy mode and the offer pop-up's "copy path" | Pipes the text to `pbcopy` | `pbcopy` doesn't exist, so copying fails |
| Reduce motion | `internal/app/motion.go` (`systemReduceMotion`) | `defaults read com.apple.universalaccess reduceMotion` | `defaults` doesn't exist, so it reads as "off" and motion stays on. Harmless but ignores the desktop's setting |
| A process's name | `internal/proc/proc_darwin.go` / `proc_other.go` | argv[0] from `kern.procargs2` | `/proc/<pid>/comm`: the executable's name, cut to 15 characters, not argv[0]. A login shell shows as `zsh`, not `-zsh` (fine, `info()` strips the `-` anyway); a program that renames itself (Node's `process.title`) may differ. Reading argv[0] from `/proc/<pid>/cmdline` would match macOS exactly |
| A process's folder | `internal/holder/procinfo_darwin.go` / `procinfo_other.go` | `proc_info` syscall, `lsof` as a fallback | `readlink /proc/<pid>/cwd`. Already fine |
| Starting the server | `internal/client/start.go` | `inout server` with `Setsid`, log to a file | Same, but see "Background processes on systemd" below: on Linux the server lands in the terminal's systemd scope |
| Swapping a holder for a new build | `internal/holder/reexec.go` | `exec` of `os.Executable()` keeping the pty and socket open | Same calls exist on Linux. `os.Executable()` reads `/proc/self/exe` and strips " (deleted)", so after the binary is replaced it still names `~/.local/bin/inout`, which is what a reload wants |
| Test helpers | `internal/testprocs/testprocs.go` | `ps -axo pid=,ppid=,command=` | Works with procps (`ps` on Fedora and Debian) |
| Paths | `internal/paths` | `~/.config/inout`, `~/.local/share/inout` | The same folders are the XDG defaults on Linux. `XDG_CONFIG_HOME` and `XDG_DATA_HOME` aren't read |
| Fonts | `internal/emoji` | Apple Color Emoji always there | Emoji come out as outlines or blanks when no colour emoji font is installed (see "Emoji on Linux") |

There's no `launchd`, `launchctl` or `osascript` anywhere else, and no build tags beyond the two `!darwin` files. The server is started on demand by the first `inout` (or `inout` command) that finds none, not by `launchd`, so "after the Mac restarts" works the same way on Linux.

### The tests on Linux

The whole suite was run in a `golang:1.26` container (Debian, arm64, `/bin/sh` is dash, bash 5.2), with temp `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` and the module cache mounted read-only. Everything passes except two tests, which fail every time, run as root and as an ordinary user:

| Test | What fails | Likely why (not yet confirmed) |
| --- | --- | --- |
| `internal/server` `TestCtrlZLeavesJobInInnerShellStopped` | Times out waiting for "ready": the command typed into the inner `bash -i` never runs | `typeInShell` pastes `line + "\n"`. bash 5.1 and later turn bracketed paste on by default, so the pasted newline is inserted as text rather than running the line. macOS's bash is 3.2, which doesn't. A test problem, not an InOut one: a real person presses Enter |
| `internal/client` `TestSwapRightAfterANewTabKeepsIt` | After connecting as the new build, the server lists no tabs and the tab's `sleep` is gone | Not known. Something in the old server stopping, or the holder it started, takes the tab's program with it on Linux. This is the "a new build mustn't stop a running Claude" promise, so it has to be found before Linux is used day to day |

The plugin build (branch `plugins`) adds a lot of tests to `internal/server` and `internal/plugin`; those haven't been run on Linux.

## Release builds

| Question | Finding | Source |
| --- | --- | --- |
| Building macOS arm64 and Linux amd64/arm64 from one machine | InOut is cgo-free (`creack/pty` and `x/sys` are pure Go), so it's a plain Go cross-compile from any runner | https://goreleaser.com/customization/builds/go/ |
| GoReleaser (free version) | Builds every target, writes `checksums.txt`, uploads to a GitHub Release on a tag push via `goreleaser/goreleaser-action` with `contents: write`. `archives.formats: [binary]` uploads bare binaries instead of tarballs | https://goreleaser.com/ci/actions/, https://goreleaser.com/customization/archive/ |
| Free signing | Cosign keyless signing of `checksums.txt` (needs `id-token: write`), or GitHub artifact attestations (`actions/attest-build-provenance`, checked with `gh attestation verify`). Both free on a public repo | https://goreleaser.com/customization/sign/, https://goreleaser.com/customization/attestations/ |
| macOS signing and notarising | GoReleaser can notarise from Linux using quill, but it needs a paid Apple Developer account ($99 a year), a Developer ID certificate and an App Store Connect key. Without those quill only ad-hoc signs | https://goreleaser.com/customization/sign/notarize/, https://github.com/anchore/quill |
| Does a Mac binary need notarising? | Only if it's quarantined. Quarantine is set by the app that downloads a file (browsers do); `curl` and Go's own HTTP client don't. So a binary InOut downloads itself, or one fetched with `curl` by an install script, is never checked by Gatekeeper. One downloaded in Safari would be | https://developer.apple.com/forums/thread/666452, https://eclecticlight.co/2025/12/08/who-decides-to-quarantine-files/ |
| Ad-hoc signing on Apple silicon | Go's linker ad-hoc signs every darwin/arm64 binary it links internally (which `CGO_ENABLED=0` gives), whatever machine it's built on. Not tried with `codesign -v` on a Linux-built binary yet | https://go.dev/src/cmd/link/internal/ld/lib.go (`NeedCodeSign`) |

The repo: `github.com/AaronMachin/inout` is public. But `origin` in `~/inout` is `git@cssh.flashcloud.nz:amachin/inout-term.git`, not GitHub, and GitHub's `main` was last pushed on 3 December (at 2229c19, behind local `main`). So which one is the repo of record, and how GitHub gets new commits and tags, is open.

## Updating itself

### How other tools do it

| Tool | What it does | Source |
| --- | --- | --- |
| Claude Code (native installer) | Checks on start and while running, downloads and installs in the background, takes effect next start. `~/.local/bin/claude` is a link into `~/.local/share/claude/versions/`, so an update adds a file and moves the link; it keeps the two newest versions and any still running. Channels `latest` and `stable` | https://code.claude.com/docs/en/setup |
| Ghostty | macOS only, through Sparkle: `auto-update = off / check / download`, and a `stable` or `tip` channel. On Linux it leaves updates to package managers | https://ghostty.org/docs/config/reference |
| WezTerm | Checks GitHub once a day and shows a window saying there's a new release. Never downloads it | https://wezterm.org/config/lua/config/check_for_updates.html |
| gh | Checks once a day when a command runs and prints a notice. Never installs | https://cli.github.com/manual/gh_help_environment |
| Zellij | Nothing built in; there's an open request | https://github.com/zellij-org/zellij/issues/2569 |

InOut has something none of these have: tabs keep running through a new build (`inout restart` swaps the server, prefix then `L` swaps a tab's holder). So installing a new build in the background costs A nothing until they choose to reload tabs, which makes "install it on its own, offer the reload" a reasonable default here where it wouldn't be for a terminal that has to close.

### Replacing a running binary

- **macOS**: overwriting a signed binary in place (same file, new contents) gets the process killed, because the kernel caches the signature. Write a new file and `rename` it over the old one. `make install` already does `rm` then `install`, which gives a new file too. (https://developer.apple.com/documentation/security/updating-mac-software, https://github.com/golang/go/issues/54132)
- **Linux**: `rename` over a running binary is fine; running processes keep the old file until they exit. Opening it for writing fails with `ETXTBSY`. The new file has to be in the same folder (same filesystem) for the rename to be one step.
- Either way, the holders, server and app already running keep the old build until they're swapped, which is exactly how `make install` behaves today.

### Libraries

| Library | State | Fits? |
| --- | --- | --- |
| `creativeprojects/go-selfupdate` | Maintained (v1.7.1, November 2026). Finds the newest GitHub release by tag, checks `checksums.txt`, ECDSA or PGP signatures, swaps the file with rollback | Does everything, but no ed25519, and more than InOut needs |
| `minio/selfupdate` | Maintained, only swaps the file (`.new`, rename, `.old`) with optional checksum and minisign | Just the last step |
| `rhysd/go-github-selfupdate` | Unmaintained since 2023 | No |

Writing it ourselves is about 150 lines: ask GitHub's `releases/latest`, download the binary for this OS and architecture and `checksums.txt`, check an ed25519 signature on `checksums.txt` against a public key built into InOut (the private key in a GitHub Actions secret), check the SHA-256, write beside `~/.local/bin/inout`, `chmod 755`, rename over, keep the previous one as `inout.old`. Standard library only.

## Linux

### Notifications

Both GNOME and KDE Plasma implement the freedesktop notifications interface on the session D-Bus. Calling it directly from Go with `github.com/godbus/dbus/v5` (pure Go) needs no other program, and the returned id means a later notification can replace an earlier one. `notify-send` (libnotify) does the same through a program that may not be installed on Fedora Atomic images (not verified). Terminal notifications (OSC 9, OSC 777) only work while a window is attached, and InOut's notifications are for when no window is on the tab, so they don't fit.

(https://github.com/godbus/dbus, https://wiki.archlinux.org/title/Libnotify)

### Clipboard

| Terminal | OSC 52 (the terminal sets the clipboard for the program) |
| --- | --- |
| GNOME Terminal, Ptyxis, Console (VTE) | No, VTE's maintainers have declined it |
| Konsole | Write only, since 2024 |
| kitty, WezTerm, Ghostty, Alacritty | Write, yes by default |
| Warp on Linux | Exists; OSC 52 support only seen in second-hand sources, behind a setting (not verified) |

So OSC 52 can't be the only way on GNOME. The usual order: `wl-copy` when `WAYLAND_DISPLAY` is set, `xclip` or `xsel` on X11, OSC 52 last. Note the app runs in a terminal window but the copy happens in the app process, which has the desktop's environment, so `wl-copy` works from there.

### Background processes on systemd

Desktop terminals put each tab's shell in a systemd scope (`vte-spawn-*.scope` on GNOME, a per-tab scope under Konsole). A process started from that shell, `setsid` or not, stays in the same scope. That matters for InOut, whose server and holders are meant to outlive the window:

- **systemd-oomd** kills every process in a scope under memory pressure. There are reports of whole terminal scopes going this way. (https://www.freedesktop.org/software/systemd/man/latest/systemd-oomd.service.html, https://bugs.launchpad.net/bugs/1985887)
- **Logging out**: with `KillUserProcesses=yes` (systemd's own default, though Fedora has historically turned it off; current Fedora not verified) everything in the session goes. (https://www.freedesktop.org/software/systemd/man/latest/logind.conf.html)
- **Closing the terminal**: today VTE's scopes outlive the terminal, but GNOME Terminal's maintainers have discussed cleaning them up. (https://gitlab.gnome.org/GNOME/gnome-terminal/-/issues/238)

tmux 3.4 deals with this by asking systemd, over D-Bus, to move each pane's process into its own transient scope (`StartTransientUnit`, `tmux-spawn-<uuid>.scope`). For InOut the same thing for the server is enough, because holders are started by the server and land in its scope: on start, the server asks the user's systemd for a scope (`inout-server-<n>.scope`) holding itself. Where there's no systemd user session it carries on as it does now. A permanent `systemd --user` service is the stronger alternative but changes how the server starts on Linux only.

(https://github.com/tmux/tmux/blob/master/compat/systemd.c, https://www.freedesktop.org/software/systemd/man/latest/systemd-run.html)

### Reduce motion

The desktop portal has `org.freedesktop.appearance` `reduced-motion` since xdg-desktop-portal 1.21 (January 2026), read over D-Bus. Fallbacks: GNOME's `org.gnome.desktop.interface enable-animations` (false means reduce), KDE's `AnimationDurationFactor` in `~/.config/kdeglobals` (0 means off). Whether Fedora's GNOME and KDE portals serve the new key yet isn't verified.

(https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Settings.html)

### Emoji on Linux

The floatterm handled this two ways (`~/.config/nvim/lua/floatterm/emoji.lua`, `~/.config/nvim/bin/fix-emoji-font`):

- On Linux it checks once, with `fc-list`, for a colour emoji font, and says so when there isn't one.
- `fix-emoji-font` checks Noto Color Emoji is installed (with the install command for Bazzite, Fedora, Debian), writes `~/.config/fontconfig/conf.d/60-floatterm-color-emoji.conf` that adds it as a fallback after every font and leaves out the black-and-white emoji fonts, and rebuilds the font cache. `--undo` removes it. The terminal has to be quit and reopened.
- `tab_icons = "symbols"` shows a coloured shape per tab (● ■ ▲ ◆ ★ ♥ ♠ ♣ in 8 colours, never two the same up to 64 tabs), for terminals that still draw emoji badly. InOut's `tabIcons` today is `"emoji"` or `"off"`.

The script's install hints name Bazzite first, which suggests the home PC runs Bazzite (Fedora Atomic): the system is read-only, so `~/.local/bin` is the right place for InOut, and Go (for building from source) would come from Homebrew or a toolbox.

### Keys on Linux

Shift+Enter and Ctrl+Shift combos reach InOut in Warp on the Mac because Warp speaks the kitty keyboard protocol. On Linux it depends on the terminal: kitty, WezTerm, Ghostty, foot and Alacritty support it; VTE terminals (GNOME Terminal, Ptyxis) and Konsole support it partly or not at all (not verified per version). Which terminal A uses on the home PC decides whether the direct keys work there or only the prefix.

## Finding Claude Code

`inout install-claude` looks for `claude` on `PATH` only. Claude Code's native installer puts it at `~/.local/bin/claude` (a link into `~/.local/share/claude/versions/`), and older npm installs put it in the npm global folder or `~/.claude/local/claude`. A setup command that "just works" on a fresh machine should look in those places too, since `~/.local/bin` isn't always on `PATH` in a non-login shell.

## A new build loses tabs on Linux: the cause

It isn't Linux, and it isn't every tab. A tab whose program has started but which the server hasn't listed yet is closed if a restart arrives in that moment. That happens on the Mac too. On Linux the test (`TestSwapRightAfterANewTabKeepsIt`) sees the program start soon enough to restart inside that moment every time; on the Mac it can't. Tabs that were already listed survive a new build on Linux (`TestConnectSwapsAnOldServerWithoutTouchingTabs` and `TestOlderAppUsesTheNewerServer` pass there).

What happens, in order:

1. A window asks for a new tab. `Tabs.add` (internal/server/tabs.go:329) calls `launch`, which starts a holder, waits for its socket file (polling every 20 ms, internal/server/spawn.go:81), connects to it and attaches. The holder starts the program as soon as it listens, so the program is running for a while before `launch` returns.
2. A restart arrives in that time (here: the new build's `Connect` asking the old server to restart). `DetachAll` marks the tabs closed, lets go of every listed tab and saves `tabs.json`. The new tab isn't listed yet, so `tabs.json` is `[]`.
3. `launch` returns. `add` sees the tabs are closed and calls `tm.Close()` (internal/server/tabs.go:334-337), which asks the holder to hang the program up. The program exits with 129 (SIGHUP), and the new server finds nothing to bring back and prunes the holder's files.

Evidence: with the restart sent straight after the program appeared, the old server saved `[]` and the holder's exit file said `{"code":129}`, on Linux 2 of 2 and on the Mac 3 of 3 (there by waiting for the holder's socket file rather than for `ps` to show the program).

Why the test only fails on Linux: it waits for the program by reading the process list with `ps` (internal/testprocs/testprocs.go). On the Mac `ps` takes long enough that the tab is already listed by the time it returns (the old server's tabs message listing it arrived 0.2 ms after the test saw the program). On Linux `ps` reads `/proc` quickly, the test sends the restart within about 5 ms, and that is inside the gap every time.

How likely is it for real: a new build is only swapped in when a window of that build connects, so it needs a tab to be opened in the same few milliseconds, by another window or by a program in a tab. Rare, and the same on both systems.

### Fix (part 2)

The fix is in internal/server, which the plugin build is changing. `startOne` already does the right thing for a tab being restored when a restart comes (internal/server/restore.go:129-135): it saves the record and detaches. `add` should do the same, and `DetachAll` must wait for it:

1. Give `Tabs` an `adding sync.WaitGroup` and a `detaching bool`.
2. In `add`, replace the `isClosed()` check (tabs.go:326) with one under `ts.mu` that returns `errStopping` when closed and otherwise calls `ts.adding.Add(1)`; `defer ts.adding.Done()`.
3. In `beginClosing` (tabs.go:650), after setting `closed` and releasing `ts.mu`, call `ts.adding.Wait()` next to the existing `startMu` wait. A `launch` normally takes milliseconds, but the worst case is `spawnWait` (10 s), longer than the client's 3 s `goneWait`, after which `Connect` gives up with "the server didn't stop". Two ways round it: bound the wait at about 2 s and save whatever is still starting as pending anyway, or park the record early: `add` gives it its `Order` and puts it in `ts.pending` before `launch`, and moves it into `ts.tabs` only if the tabs aren't closed once `launch` returns, so `DetachAll`'s save has it without waiting and the WaitGroup in steps 1-3 isn't needed. I'd pick parking early, because a restart then never waits on a holder, and the one cost (a launch that fails after the save comes back next start as a shell) is rare and visible.
4. `DetachAll` sets `ts.detaching = true` (under `ts.mu`) before `beginClosing`.
5. In `add`'s closed branch (tabs.go:334-337): when `ts.detaching`, give the record its `Order` (`nextOrderLocked`) and emoji as the open path does, put it in `ts.pending`, unlock, `tm.Detach()` and return `errStopping`. `DetachAll`'s save runs after `beginClosing`, so the record is saved and the next server reattaches to the holder. When closing for good (`CloseAll`), keep `tm.Close()` as now.
6. Add a test in internal/server that holds `add` between `launch` and its closed check (a test hook like holder's `beforeAttach`), calls `DetachAll`, and checks that `tabs.json` has the tab and its program still runs. That fails on the Mac too, unlike the client test.
7. Check the reload path, which has the same branch: when a reload has ended a tab's program and is starting it again, a restart in that moment makes `swapTerm` fail and the new program is closed ("Closed while it started: end the new program too", internal/server/reload.go:290-296). If that loses the tab the same way, do as in step 5: when detaching, detach the new Term and keep its record instead of `tm.Close()`.

Then `TestSwapRightAfterANewTabKeepsIt` should pass on Linux; run it with `-count=10`.

## Other Linux test failures

### TestKeyAnswersNeedsYou (internal/server)

It waits for a tabs message saying `needs_you` that comes after the client's hello (internal/server/claude_test.go:266). Nothing the test does after hello changes the tab, so that message only comes if the tab's project lookup (`git rev-parse`, started by `watch` at tabs.go:691 and finishing in `resolveProject`, tabs.go:797) answers after hello. On the Mac git always answers after hello. On Linux it does on the first run (git is cold) but not on later runs in the same `go test`, so the project is already in the hello's tabs message, no later one comes, and the test times out. That's why it passes alone with `-count=1` and fails with `-count=2` or in the full package. Seen directly: on Linux the hello's tab had `Project: ""` on run 1 and the folder on runs 2 and 3, with a later tabs message only on run 1; on the Mac `Project: ""` and a later message on all 3.

Fix (part 2): the server's state is already checked at claude_test.go:263. Check `NeedsYou == "Approve?"`, `Since != 0` and `State == "needs_you"` on the tabs `c.hello()` returned (or the client's latest `c.tabs`), instead of waiting for another tabs message at lines 266-271.

### TestCtrlZLeavesJobInInnerShellStopped (internal/server)

Confirmed: bash 5.2 (in the container) turns bracketed paste on, so `typeInShell`'s `Paste(line + "\n")` (claude_test.go:199) puts the line on the prompt highlighted and doesn't run it; a pasted `"\r"` doesn't either. Fix (part 2): paste the line without the newline, then `SendKey(uv.Key{Code: uv.KeyEnter})`.

### TestCloseRightAfterStart (internal/holder): fixed here

A real data race, in the holder. When a Close frame arrives, `hangup` signals the program and then asks the pty for its foreground group (`h.ptmx.Fd()`, holder.go:399 before the fix). If the program dies and is reaped in between, `run` returns and `Run`'s deferred `ptmx.Close()` (holder.go:141) runs while `hangup` still reads the pty. The race detector caught it; without `-race` the read gets `-1`, the ioctl fails and nothing worse happens, but a closed descriptor's number can be reused. `info` (an InfoRequest) and Resize had the same gap. It shows on Linux because `sleep` dies and is reaped within microseconds of the SIGHUP there.

Fixed in internal/holder/holder.go: `foreground` and `resize` use the pty only under `h.mu` and only while the holder hasn't exited. `run` sets `exited` under `h.mu` before returning, so the pty can't be closed while either is using it. `TestPtyNotUsedAfterRunClosesIt` closes the pty alongside a hangup, an info and a resize, and failed under `-race` on the Mac before the fix.
