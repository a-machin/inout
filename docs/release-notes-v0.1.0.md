# InOut v0.1.0

The first release. InOut keeps your shells and Claude Code sessions in one window, and they keep running when you close it. [The README](../README.md) says what it does and how to install it.

## What you need

- A Mac, or Linux (see the known faults).
- git and Go. InOut is built on your computer, by the same line that installs it.
- Claude Code for most of what InOut adds. Without it, tabs still run shells, other programs and other agents such as Codex.

## Good to know

- `inout setup`, which installing runs, adds InOut's hooks and MCP server to Claude Code's settings for your user. `inout setup --uninstall` takes them out again and says how to remove InOut itself.
- Some of what InOut does uses your Claude plan, such as summaries of sessions. The setting `tokenUse` turns most of that down, and [What it changes, spends and sends](what-it-touches.md) lists it.
- InOut looks for a new release every six hours and installs it, with your tabs still running. `inout update --undo` goes back to the one before, and the setting `autoUpdate` turns it off.
- Your sessions' notes are kept in InOut's own folder, `~/.local/share/inout/tab-notes`, not in your repos. If you used InOut before this release, a repo with notes in `.nvim/fterm/notes` keeps using them there.

## Known faults

- **Linux hasn't been tested for this release.** It's meant to work, so please say what doesn't.
- Notes belong to a repo by where it is on your computer. If you move or rename the repo's folder, new notes start in a new folder. The old ones are still in `~/.local/share/inout/tab-notes`.
- Running the install line a second time stops, as the folder it copies InOut into is already there. To get a newer InOut, run `inout update`.
- The window's text calls the session that looks after a project a "harness" in some places and a "main agent" in others. They're the same thing.
