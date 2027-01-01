# Installing and updating

How to install InOut, what `inout setup` does, how it updates itself, and what happens to your tabs when it does.

## Install

On a Mac or Linux, one line sets InOut up:

```
curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
```

It works out which build your computer needs (arm64 or amd64), downloads it from [InOut's newest release on GitHub](https://github.com/a-machin/inout/releases), checks it, puts it at `~/.local/bin/inout` and runs `inout setup`. It says what it will do first, and never uses `sudo`. It needs `curl` and nothing else you'd have to install. [The script](../install.sh) is short, if you'd like to read it before you run it.

Run it again whenever you like. It moves you to the newest release, keeps the build you had as `~/.local/bin/inout.old`, and tabs that are open keep running. If what's there isn't a release, such as a build of your own, it asks before it replaces it.

**What the check is worth.** Each release comes with a list of checksums, and a download that doesn't match is thrown away. That catches one that was cut off or damaged. The list comes from the same place as the download, so it doesn't protect you from somebody who could change InOut's releases on GitHub. The builds aren't signed by an Apple developer either. macOS doesn't mind when the script or InOut downloads them, but it warns you about one you download in a browser.

To build InOut yourself, see [Contributing](../CONTRIBUTING.md).

### inout setup

`inout setup` checks everything InOut needs on this machine and only changes what's wrong, printing one line per change. It can be run any time, and `inout install-claude` is another name for it. It:

- finds Claude Code and adds InOut's hooks and MCP server to it (see [Claude in a tab](sessions.md#claude-in-a-tab)), moving them if InOut has moved. With no Claude Code, it leaves Claude's settings alone and says which other agents it found, such as Codex, and how to start one. Install Claude Code later and run it again to connect it. With no agent at all, it says how to install one and exits 1.
- offers to add `~/.local/bin` to `PATH` in your shell's rc file when it isn't there.
- says whether InOut looks for new releases and asks before it installs one, and why not if it doesn't ("Updates: off, this is a build of e34c3b8 from ~/code/inout").
- on Linux, checks for a colour emoji font and offers to write a fontconfig file that makes it every font's fallback, then says which way copying works (`wl-copy`, `xclip`, `xsel`, or OSC 52 through the terminal).

`inout setup --uninstall` takes the Claude Code wiring out, and nothing else (see [Taking InOut out](#taking-inout-out)). `inout setup --undo-emoji-font` removes the fontconfig file InOut wrote. Separately, when the server starts it checks that Claude Code's hooks and MCP server still point at an InOut that exists, and repairs them if not, with a toast ("Moved Claude Code's InOut hooks to ~/.local/bin/inout"). A path that exists and is a different InOut build is left alone. It does nothing when `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` is set.

### Updates

A minute after it starts, and every 6 hours after that, InOut asks GitHub for the newest release's list of files. That's one small download, and nothing about you goes with it beyond what any download shows, such as your IP address. When there's a newer release, InOut asks:

> InOut v0.1.1 is out. Install it?

- **install it** (`y`) downloads that release, checks it, tries the new build and swaps InOut for it. Your tabs keep running. The build you had is kept as `inout.old`.
- **not now** (`n`) leaves it for a week, or until the next release.
- **what's new** (`v`) shows that release's notes, which InOut downloads before it asks.

Nothing is installed until you say yes. If something's wrong with the download, InOut says so and stays as it is. If the new build can't talk to an open window, the swap waits until no window is open, and InOut says to close and reopen it. Tabs stay on the old build until you update them, with the prefix (`ctrl+b`) then `L`.

Two settings change this:

- **Install updates automatically** is off. Turn it on and InOut installs a new release without asking, once you haven't touched it for a minute, no plugin's pop-up is open and it isn't waiting for an answer from you.
- **Look for new releases** is on. Turn it off and InOut never asks GitHub by itself.

To do it by hand, `inout update` looks now and installs what's newer. `inout update --check` only looks. `inout update --undo` puts `inout.old` back.

A build you made yourself never looks for releases. `inout update` on one asks first, then puts the newest release in its place.

What happened is in `update.log` and `update.json` in InOut's state folder, `~/.local/share/inout`.

### Taking InOut out

This deletes your projects, notes and settings in InOut. Your repos and your Claude conversations stay. Do it before you remove Claude Code, as step 1 needs it.

1. Run `inout setup --uninstall`, which takes InOut's hooks and MCP server out of Claude Code, then lists what's left and where. On Linux, `inout setup --undo-emoji-font` takes out the font setting if you had it added.
2. Copy out anything you want to keep from `~/.config/inout` and `~/.local/share/inout`, such as your notes and projects.
3. In InOut, press `ctrl+b` then `Q`. It asks, then stops InOut and every tab.
4. Delete `~/.local/bin/inout`, `inout.old` beside it, `~/.local/share/inout` and `~/.config/inout`. Delete `~/.claude/decisions` too, unless you want to keep what your sessions asked and what you answered.
5. If setup added `~/.local/bin` to your shell's file and nothing else uses it, take that line out. Remove any worktrees InOut made beside your repos that you've finished with (`git worktree list` names them).

### Linux

InOut runs on Linux. Notifications go through the desktop's D-Bus service, copying uses `wl-copy`, `xclip` or `xsel` and falls back to OSC 52 through the terminal when none is installed (`wl-clipboard` is the package that has `wl-copy`), and the server starts in its own systemd scope (`inout-server-<pid>.scope`) so closing the terminal doesn't stop the tabs. Updates work as on the Mac.

If emoji draw badly, `inout setup` offers the fontconfig fix, or set "Icons in notifications and history" to shapes in Settings.

## Updating tabs

Updating a tab moves it to the new build. Press the prefix then `L`, take "Update tab to the newest InOut" or "Update all tabs to the newest InOut" in the palette, or ask an agent to. It always asks first.

- **What happens:** the small process that keeps the tab's program running (its holder) is swapped for the new build, and the program carries on.
- **A forum, board or notes tab** is InOut's own program, so that starts again too, unless something is half written in it.
- **"Update all tabs to the newest InOut"** does every tab, the floats' shells included. It starts a plugin's tab again only if its program has changed and the last key typed there was Enter.
- **One that's slow:** on a busy computer a tab can take a while to move. It stays in the list and says it's still moving, and its program runs on. What you type for it is kept, and InOut waits for it to answer, however long that is.
- **Which are old:** a tab on an older build has a grey `↻` before its name in the lists, and "Update all tabs to the newest InOut" in the palette says how many there are.
- **A Claude tab whose program starts again** uses `claude --resume`, carrying on with the same conversation, only when its session id is known. Otherwise it starts with what it was first opened with. A shell tab a Claude left a session in resumes that session the same way.
- **A program that ignores being hung up** is stopped after 5 s.

What moves to a new build by itself, after an update, or `inout restart` once another build is in `~/.local/bin`:

| What | Moves to the new build |
|---|---|
| The server, and each plugin's own service | At once |
| Forum, board and notes tabs | By themselves, usually within 15 seconds, where you were in them. A board can take a minute longer, while its lanes keep the places they had when you last used it. One you're using waits until you've stopped for 3 seconds, and one with something half written until it's sent or cleared |
| A plugin's tab in a float, such as Decisions | At once when the plugin's command for it has changed. Decisions then opens on its first list again, with a half-written answer kept. Otherwise once its program's file has changed and you've left it for about a minute. If the last key you typed there wasn't Enter, once it has been out of sight for ten |
| The Decisions pane | At once. It stays on the list or the decision you were reading, and a half-written answer is kept. Pause for a second before you go on typing |
| Sessions and shells | Never. Their programs aren't InOut's. Each tab's holder (the process that keeps its program running) stays on its old build until you update the tab, and works as before. `inout version --holders` says which each tab has |
| An open window | When you close it and run `inout` again |
| A plugin's panel, such as the decisions strip | At once when each window has its own, as the strip does. One that windows share, only the next time its program starts |
| A plugin's space over a tab | Not by itself, as it may have a file open in an editor. It's the new one the next time its program starts |

To start one view again by hand, go to it and press the prefix then `L`: a forum, a board, notes, or a plugin's tab in a float. A forum or board with something half written is left, and says so. InOut can't see into a plugin's tab, so the question warns you. It goes by the installed file and not only the version, so two builds of the same commit (`-dirty`) count as different.

## While InOut starts

While InOut starts, a loading screen says what it's waiting for. Text you type then goes to the tab that opens. Enter, other keys and a paste of several lines aren't kept, and nothing is sent to a session that's asking you something, or when no session is open. InOut says so when it drops something. `ctrl+c` leaves.

When the server starts and has to start tabs' programs again (after a restart, say), the tab on screen comes back first, then the ones you were in last. Claude tabs start up to 1.5 s apart, the bottom bar counts them as they come back, and a toast says how many it reopened. Once the window is open, going to a tab that isn't back yet moves it to the front, and everything you type for it, enter included, is kept until it is.

A Claude tab whose conversation has gone (no transcript left in `~/.claude/projects`) starts a fresh `claude` in its folder rather than a resume that would exit at once. So does one reopened from Closed tabs.
