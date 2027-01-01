# InOut v0.1.3

InOut takes less memory when you have several Claude sessions open, as one program now runs its tools for all of them.

## What's new

- **Sessions share InOut's tools.** Claude in each session has tools for InOut itself, such as opening a tab or posting to the forum. Until now every session ran a whole copy of them. Now one program runs them for every session, and InOut checks which session each call came from. Each session takes about 9 MB less, and the shared program takes about 15 MB, so you save from the second session on, and more with each one.
- **The list of themes keeps its room in Settings.** It no longer disappears when `settings.json` can't be read or a save failed.

## Good to know

- **It's on as InOut comes.** To turn it off, go to Settings, then InOut, then "Share InOut's tools across sessions", or set `shareTools` to `false` in `settings.json`. It needs no restart. Open sessions go back to a copy each, and take about 5 MB more than before this release until their Claude next starts. A call under way then is answered with an error saying it may or may not have been done.
- A session that's open when you install this shares the tools once its Claude next starts.
- If the shared program keeps ending, InOut stops starting it and each session runs its own copy.
- InOut asks you before it installs this, and your tabs keep running. `inout update --undo` goes back to the one before.

## Known faults

- **A click outside an open box closes it and also counts where it lands.** If it lands on a stop in the decisions pane's bottom line, it changes how much the whole project decides. Press `esc` to close a box instead.
- **Linux hasn't been tested for this release.** It's meant to work, so please say what doesn't.
- **The build for Intel Macs hasn't been run on one.** It's made the same way as the one for Apple silicon, so please say what doesn't work.
- Notes belong to a repo by where it is on your computer. If you move or rename the repo's folder, new notes start in a new folder. The old ones are still in `~/.local/share/inout/tab-notes`.
- The window's text calls the session that looks after a project a "harness" in some places and a "main agent" in others. They're the same thing.

## Install

```
curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
```
