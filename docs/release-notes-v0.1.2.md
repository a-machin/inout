# InOut v0.1.2

What you set for a project is now on screen as buttons, and the decisions pane shows the project's settings and not one session's.

## What's new

- **The decisions pane is about the project.** Under any session in a project, its bottom border says "Project decides:" with the slider's stops, and a click on one sets it for the whole project. Beside it are how you're told when a session is stuck ("Tells you: card") and "Project settings". Each part you can click looks like a button, and lights up under the pointer.
- **The top of the sessions list has the same.** "Decides: easy · Tells you: card" opens the two sliders, and "Project settings" opens the project's settings page. The Session block no longer has a row for it.
- **A session with its own setting says so.** The pane says "this session: everything it can", and a click on that changes it. Under the project's main agent it says how many sessions have their own.
- **The decisions pane says what is decided and not a number.** Its headings say "decides the easy ones" where they said "step 2".

## Good to know

- InOut asks you before it installs this, and your tabs keep running. `inout update --undo` goes back to the one before.
- **A click on a stop in the pane now changes the whole project**, where in v0.1.1 it changed only the session you were in. Sessions with their own setting keep it.
- `ctrl+b` then `U` opens the sliders on the project, and `tab` in there goes to just the session. In the palette it's now "How much sessions decide", and the old name still finds it.
- In the Session block, `d` no longer opens the sliders.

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
