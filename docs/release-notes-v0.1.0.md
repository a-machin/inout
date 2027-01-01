# InOut v0.1.0

The first release. InOut keeps your shells and Claude Code sessions in one window, and they keep running when you close it. [The README](https://github.com/a-machin/inout/blob/v0.1.0/README.md) says what it does and how to install it.

## What you need

- A Mac, or Linux (see the known faults).
- Claude Code for most of what InOut adds. Without it, tabs still run shells, other programs and other agents such as Codex.

## Good to know

- `inout setup`, which installing runs, adds InOut's hooks and MCP server to Claude Code's settings for your user. `inout setup --uninstall` takes them out again and says how to remove InOut itself.
- Some of what InOut does uses your Claude plan, such as summaries of sessions. The setting `tokenUse` turns most of that down, and [What it changes, spends and sends](https://github.com/a-machin/inout/blob/v0.1.0/docs/what-it-touches.md) lists it.
- InOut asks GitHub for a new release every six hours, and asks you before it installs one. Your tabs keep running. `inout update --undo` goes back to the one before. The setting `lookForUpdates` stops it looking, and `autoUpdate` has it install them without asking.
- The line that installs InOut downloads a program built for your computer and checks it against the release's checksums. The builds aren't signed by an Apple developer, so macOS warns you about one you download in a browser instead.
- Your sessions' notes are kept in InOut's own folder, `~/.local/share/inout/tab-notes`, not in your repos. If you used InOut before this release, a repo with notes in `.nvim/fterm/notes` keeps using them there.

## Known faults

- **Linux hasn't been tested for this release.** It's meant to work, so please say what doesn't.
- **The build for Intel Macs hasn't been run on one.** It's made the same way as the one for Apple silicon, so please say what doesn't work.
- Notes belong to a repo by where it is on your computer. If you move or rename the repo's folder, new notes start in a new folder. The old ones are still in `~/.local/share/inout/tab-notes`.
- The window's text calls the session that looks after a project a "harness" in some places and a "main agent" in others. They're the same thing.
