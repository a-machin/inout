# Installing and updating

How to install InOut, what `inout setup` does, how it updates itself, and what happens to your tabs when it does.

## Install

On a new machine (Mac or Linux), with `git` and Go 1.26 or newer installed, one line sets InOut up:

```
git clone https://github.com/a-machin/inout ~/.local/share/inout/source && ~/.local/share/inout/source/scripts/setup
```

That clones InOut to `~/.local/share/inout/source`, checks out the newest release tag (`vX.Y.Z`) when there is one, builds it, copies it to `~/.local/bin/inout` and runs `inout setup`. A build made from that clone at a release tag updates itself (see [Updates](#updates)). If `go` isn't found it stops before building and says where to get it.

The line works once. After that the folder is there, and git stops with "already exists": run `inout update` for a newer release, or `~/.local/share/inout/source/scripts/setup` to finish an install that stopped part way.

### inout setup

`inout setup` checks everything InOut needs on this machine and only changes what's wrong, printing one line per change. It can be run any time, and `inout install-claude` is another name for it. It:

- finds Claude Code and adds InOut's hooks and MCP server to it (see [Claude in a tab](sessions.md#claude-in-a-tab)), moving them if InOut has moved. With no Claude Code, it leaves Claude's settings alone and says which other agents it found, such as Codex, and how to start one. Install Claude Code later and run it again to connect it. With no agent at all, it says how to install one and exits 1.
- offers to add `~/.local/bin` to `PATH` in your shell's rc file when it isn't there.
- says whether this build updates itself, and why not if it doesn't ("Updates: off, this is a build of e34c3b8 from ~/code/inout").
- on Linux, checks for a colour emoji font and offers to write a fontconfig file that makes it every font's fallback, then says which way copying works (`wl-copy`, `xclip`, `xsel`, or OSC 52 through the terminal).

`inout setup --uninstall` takes the Claude Code wiring out, and nothing else (see [Taking InOut out](#taking-inout-out)). `inout setup --undo-emoji-font` removes the fontconfig file InOut wrote. Separately, when the server starts it checks that Claude Code's hooks and MCP server still point at an InOut that exists, and repairs them if not, with a toast ("Moved Claude Code's InOut hooks to ~/.local/bin/inout"). A path that exists and is a different InOut build is left alone. It does nothing when `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` is set.

### Updates

A build updates itself when its version is exactly a release tag (`v0.1.0`, not `v0.1.0-3-gabc123`), it was built from the clone in `~/.local/share/inout/source`, and it's running from `~/.local/bin/inout`.

The server fetches tags in that clone a minute after it starts and every 6 hours, checks out the newest, builds it, tests the new binary and installs it to `~/.local/bin/inout`, keeping the old one as `inout.old`.

It then swaps the server for the new build once no window has had a key, paste, scroll or click for a minute, no plugin's pop-up is open and InOut isn't waiting for an answer from you. Tabs keep running. A toast says "InOut updated to v0.1.1", or "InOut v0.1.1 didn't build, so this one stays" and which log says why if it failed. If the new build can't talk to an open window, the swap waits until no window is open and the toast says to close and reopen InOut. Tabs stay on the old build until you update them, with the prefix (`ctrl+b`) then `L`.

What happened is in `update.log` and `update.json` in InOut's state folder, `~/.local/share/inout`. With "Install updates automatically" off in Settings, none of this happens by itself, and a release already installed waits for it to be on again, or for `inout restart`. Turned on again, InOut looks at its next six-hourly check.

`inout update` does the same now and prints each step. `inout update --check` only fetches and says what's newer. `inout update --undo` puts `inout.old` back and swaps the server. On a build that doesn't update itself it says why, and on your own build it asks y/n first when there's a clone to update from, and otherwise says how to make one.

### Taking InOut out

This deletes your projects, notes and settings in InOut. Your repos and your Claude conversations stay. Do it before you remove Claude Code, as step 1 needs it.

1. Run `inout setup --uninstall`, which takes InOut's hooks and MCP server out of Claude Code, then lists what's left and where. On Linux, `inout setup --undo-emoji-font` takes out the font setting if you had it added.
2. Copy out anything you want to keep from `~/.config/inout` and `~/.local/share/inout`, such as your notes and projects.
3. In InOut, press `ctrl+b` then `Q`. It asks, then stops InOut and every tab.
4. Delete `~/.local/bin/inout`, `inout.old` beside it, `~/.local/share/inout` and `~/.config/inout`. Delete `~/.claude/decisions` too, unless you want to keep what your sessions asked and what you answered.
5. If setup added `~/.local/bin` to your shell's file and nothing else uses it, take that line out. Remove any worktrees InOut made beside your repos that you've finished with (`git worktree list` names them).

### Linux

InOut runs on Linux. Notifications go through the desktop's D-Bus service, copying uses `wl-copy`, `xclip` or `xsel` and falls back to OSC 52 through the terminal when none is installed (`wl-clipboard` is the package that has `wl-copy`), and the server starts in its own systemd scope (`inout-server-<pid>.scope`) so closing the terminal doesn't stop the tabs. Updates are on, as on the Mac.

If emoji draw badly, `inout setup` offers the fontconfig fix, or set "Icons in notifications and history" to shapes in Settings.

## Updating tabs

Updating a tab moves it to the new build. Press the prefix then `L`, take "Update tab to the newest InOut" or "Update all tabs to the newest InOut" in the palette, or ask an agent to. It always asks first.

- **What happens:** the small process that keeps the tab's program running (its holder) is swapped for the new build, and the program carries on.
- **A forum, board or notes tab** is InOut's own program, so that starts again too, unless something is half written in it.
- **"Update all tabs to the newest InOut"** does every tab, the floats' shells included. It starts a plugin's tab again only if its program has changed and the last key typed there was Enter.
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
