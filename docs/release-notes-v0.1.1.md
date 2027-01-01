# InOut v0.1.1

See and change how much each session decides without you, right where its questions are. And a project's main agent now shows every question waiting in the project, whichever session asked.

## What's new

- **How much a session decides is always on screen.** It's a small slider in the bottom border of the decisions pane, under the session you're in, and in the big Decisions view (`ctrl+b` then `D`). It goes from "Nothing" to "Everything it can". Click a stop to move it, or press `ctrl+b` then `U` to set it for the session or its whole project, and how you're told when a session is stuck. Nothing moves it but you. Wherever it's set, a session is told to ask you before a push, a deploy or a message to someone.
- **Every question in a project, in one place.** Go to the project's main agent and press `ctrl+shift+d`: its own questions come first, then its sessions', each with who asked. One that's holding up work goes before the rest. Your answer goes to the session that asked.
- **No more "None pending" while something waits.** In a session with no questions of its own, the pane says "None here · 2 waiting in this project", and `ctrl+shift+d` opens those.

## Good to know

- InOut asks you before it installs this, and your tabs keep running. `inout update --undo` goes back to the one before.
- With the setting `tokenUse` on `low`, sessions settle nothing without you, as no model checks their decisions then. The slider says so.
- `ctrl+b` then `U` is new. If you'd given it to another of InOut's actions, that keeps it, and "How much this session decides" is in the palette. If you'd given it to a plugin's command, that needs another key now, and InOut says so.

## Known faults

- **Wait for v0.1.2 before you use "Update all tabs to the newest InOut" on a busy computer.** A tab that's slow to answer can disappear from the list. Its program keeps running, and the tab is back the next time InOut starts. Installing this version doesn't do it by itself.
- **Linux hasn't been tested for this release.** It's meant to work, so please say what doesn't.
- **The build for Intel Macs hasn't been run on one.** It's made the same way as the one for Apple silicon, so please say what doesn't work.
- Notes belong to a repo by where it is on your computer. If you move or rename the repo's folder, new notes start in a new folder. The old ones are still in `~/.local/share/inout/tab-notes`.
- The window's text calls the session that looks after a project a "harness" in some places and a "main agent" in others. They're the same thing.

## Install

```
curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
```
