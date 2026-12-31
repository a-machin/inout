# Notes editor: moves as the screen looks, loses nothing

Workstream 7X. The gaps are the "Notes" list in the project folder's `evidence/1F/known-gaps.md`. The user asked for these to be settled without stopping, so each call below is Claude's.

## What changes

| Gap | What happens after |
|---|---|
| Up, down and the page keys go by line | They go by row on the screen, so down in a wrapped paragraph goes to its next row. The column is kept through shorter rows, until another key or a click. |
| Windows line endings become plain | Each line break stays as the file had it. A new break is like the one next to it. |
| Typing lost when the server is slow as the editor ends | The server gives the editor its folder as it starts it, so there's nothing to ask. An editor started without it (by an older server) stops waiting in time to put the text by. |
| A plain drag doesn't select | It selects inside the notes, and letting go copies, as in any other tab. |
| A second editor beside a frozen one | Went when the notes became the project's own tab. Gets a test. |
| A session's move refused over its notes | The same. Gets a test. |
| `inout builtin notes edit` | Removed. |

## Approaches

**Line endings.** Picked: a mark for each line break, kept through splitting and joining lines. The alternative was one style for the whole file, which is less code but rewrites every other line of a file with both.

**The slow server.** Picked: `INOUT_NOTES_DIR` in the tab's environment, set where its command is (`asNotes`). Waiting longer as it ends isn't open to us, as the holder kills the program 3 seconds after the hangup.

**Drag.** Picked: the editor selects. Giving the drag back to the window would select the screen, tab names and all, and stop at its edge. While text is selected, backspace and delete take it out. Typing doesn't replace it: a drag is how the user copies in every other tab, there's no undo here, and carrying on typing after a copy would lose the text. Dragging past the top or bottom row scrolls.

**`edit`.** An old tab can be started from its saved command: `bringBack` runs a space's saved command when its holder has gone, as after a Mac restart. With `edit` gone that program ends at once and the tab isn't brought back. Its note is a file and stays. The user's `tabs.json` has none of these (checked 22 Dec).

## Not in this

Undo, wrapping at words, and selecting with the keys.
