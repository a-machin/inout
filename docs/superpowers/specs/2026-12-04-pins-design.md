# Pinning text

This document covers the stage 3 item for pinning text from a tab and reading it back in the floating space.

## Why

A asked (4 December) to select some text, in copy mode or by dragging with the mouse, and pin it, so it can be found again without scrolling back. A pin belongs to the tab it came from.

## What it does

- In copy mode, `p` pins the selection and leaves copy mode, the way `y` copies it. With nothing selected, `p` waits for a motion like `y` does (`pp` the line, `piw` the word, `pip` the paragraph). `p` works with vim off too, as copy mode takes no typing. The strip says "Pinned 3 lines".
- A mouse drag copies and leaves copy mode, as it does now, and the strip says "Copied 3 lines · ^b P to pin". The pins list then starts with a row "Pin what you just copied (3 lines)" for as long as nothing else is copied, and Enter on it pins it. The palette has "Pin copied text" too. A drag that went straight into a pin would break copying, which A uses far more.
- Pinning from a floating space tab pins to the tab the space belongs to.
- The prefix then `P` (or "Pins" in the palette) drops the focused tab's pins from the top centre, like the notification list: newest first, each row its time and its first line, with how many more lines it has. `j`/`k` or the arrows move, Enter opens the pin, `d` deletes it (no question; the pin's text is short and the list is right there), Esc or the prefix then `P` again closes. Clicks work as in the notification list.
- Enter opens the pin as a tab in the floating space, named `📌` and its first words, running the `view` setting (`nvim -R` by default) on the pin's text, so it can be read whole and copied from with nvim or copy mode. Opening a pin that's already open goes to that space tab.
- A pin is at most 1 MB; a bigger selection says it's too big to pin.
- Pins are kept with the tab's record, so they survive restarts, and go when the tab closes (in the decisions pane for A to overrule).

Links pinned in the links plugin showing in this list is left until the links plugin exists.

## How it's built

- Server: `pin` (tab, text) adds a pin to the tab's record with an id and the time; `unpin` (tab, id) removes it. Tab info carries each pin's id, time, first line and line count, never the whole text.
- Opening: `new` with `floatOf` and `pin: <id>` writes the pin's text to `pins/<id>.txt` in the state folder and starts a floating tab of kind `command` running the view command on it, recorded with `pin` so a second ask finds it. The file goes when the tab closes.

## Approaches

| Approach | Trade-off |
| --- | --- |
| **The view command on a file (chosen)** | nvim already reads, searches and copies; nothing new to build. |
| The window draws the pin itself | Would need a scrolling, selectable text view of its own, a second copy mode. |
| Pins as notes in the notes file | Notes are stage 4, and a pin isn't a note. |
