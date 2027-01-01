# InOut v0.1.4

The sessions list now starts with how the project is going: how far it has got, what waits for you and what's next.

## What's new

- **The sessions list starts with the project's summary.** It says what the project is for, how far it has got, how many decisions wait for you and which session they hold up, what's being built, what finished last and what's next. With one session open, that comes from the session's plan.
- **The Session block is down to a line or two**, as the project's summary has most of what it said. `ctrl+b` then `'` shows all of it, and the same again goes back.
- **A click outside an open box now only closes it.** Before, it also counted where it landed, so closing the big Decisions view could move the slider behind it. To go to another session with a box open, click once to close the box and again to go.

## Good to know

- **The project's own rows come first in the list now**, with REPO under them: the repo's main agent and board. The keys for the next and previous row go in that order too.
- InOut counts all of the summary from what it already has, so no model is asked. With token use on low, anything that comes from what InOut wrote about a session says it's not updated. What isn't known is left out.
- When one session has all the decisions that wait and none holds it up, only its own row counts them (`◆ 3`).
- In a short window, what has finished goes first, and the decisions that wait move above the bar.
- InOut asks you before it installs this, and your tabs keep running. A window that's open goes on showing the old list until you close it and open it again. `inout update --undo` goes back to the one before.

## Known faults

- **Linux hasn't been tested for this release.** It's meant to work, so please say what doesn't.
- **The build for Intel Macs hasn't been run on one.** It's made the same way as the one for Apple silicon, so please say what doesn't work.
- Notes belong to a repo by where it is on your computer. If you move or rename the repo's folder, new notes start in a new folder. The old ones are still in `~/.local/share/inout/tab-notes`.
- The window's text calls the session that looks after a project a "harness" in some places and a "main agent" in others. They're the same thing.

## Install

```
curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
```
