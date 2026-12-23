# Copying without holding up the window

This document outlines how InOut puts text on the clipboard without the window waiting for it.

## What happened before

Copying ran the computer's clipboard tool (`pbcopy` on a Mac) while the key or mouse release was handled, and waited for it to end. It's usually quick, but nothing is drawn and no key is taken until it's done, and it's given up to two seconds.

## Approaches

1. **One copy at a time on another thread, always the last asked for (my pick).** A copy asked for while one is being made waits its turn, and replaces any other that's waiting.
2. A Bubble Tea command for each copy. Simpler, but two can run at once, and then either may be the one left on the clipboard.
3. A queue that makes every copy. The end is the same as 1, after waiting for copies nobody will paste.

## The rules (`copier.go`)

- "Copied" shows only once the text is on the clipboard. A copy that fails says so. The offer to pin what was copied comes with "Copied".
- Of two copies in quick succession, the later is what's left on the clipboard. It alone says how it went.
- A copy that ends late says nothing over a newer message, unless it failed. A theme copy that fails once the pop-up has closed says so in the bottom bar.
- Leaving InOut waits for a copy that's still being made.
- `p` in the themes pop-up reads the clipboard after any copy asked for before it.
- With no clipboard tool, the text goes through the terminal instead, as before. Nothing tells us whether the terminal took it, so there "Copied" means it was sent, and one still waiting as InOut is left is lost.

This covers every copy: a mouse selection, copy mode, an offered file's path, a theme, a record and a brief.

Closing the terminal's window in the moment a copy is being made can still lose that copy, as it could before.

## How we know it's right

The tests use a clipboard that waits to be told to finish, so they check the order of things and time nothing. They're run with the race detector.
