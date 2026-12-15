# 2I: narrow windows

This document outlines how the window gives up space as it gets narrower. The aim: the program in the terminal never gets under 80 columns, and you can still see what needs you. Board: S12. A was asleep, so every choice here is Claude's call.

## Widths

`layout.ShellFor` picks the mode. `TermMin` becomes 82 (80 for the program, 2 for the frame).

| Window | Mode | Column 1 | Column 2 | Terminal (with frame) |
|---|---|---|---|---|
| 140 and up | `ShellFull` | 27 to 32 | 31 to 37 | 82 and up |
| 120 to 139 | `ShellStrip` | 10 | 28 to 37 | 82 and up |
| 86 to 119 | `ShellRail` | 4 (the rail) | none | 82 and up |
| under 86 | `ShellTermOnly` | none | none | the whole window |

120 is 10 + 28 + 82. S12 says "about 110", which would need column 2 at 18. Under 86 the rail itself would take the program under 80, so it goes too. Zoom is `ShellTermOnly` at any width.

## The strip (120 to 139)

- Same two blocks as column 1 at full width, drawn short, so focus, j/k, numbers, clicks and drops are the code that's there. Titles and the foot go (S12 has neither).
- Everything is one row: `All` and one dot. ● if a session needs you, then ✦ flagged, ◆ decisions, ◌ working, ✓ done. Picking it lists everything in column 2, as at full width.
- Projects: `✳ Hns`, `⌂ Top`, then each project as four letters in its repo's colour with one dot (same order, no ◆). A blank row goes between repos, dropped when the rows don't fit the height.
- Rows come from `col1AllRows()`: no headings, nothing folded away, no archived projects.
- When rows are scrolled out of sight the first or last row drawn becomes `↑` or `↓` with how many there are, and the dot of the most pressing of them, so a purple dot is never hidden without a sign. With room for fewer than three projects (a window under 10 rows) there's no arrow, and the dot on All is the sign. A session can't be dropped on an arrow.
- Labels: a ticket at the start of the name gives its first letter and the last three digits (`SD-616` to `S616`). Otherwise three letters of the first word and the first letter of the next (`DecR`), or the first four letters of a name of one word. Setting a label per project isn't built, as there's no field for it.
- Column 2 keeps its list. The Session block returns -1 from `Rows`. The harness text gets one line without the `Harness: ` prefix, and session rows leave out the context %.
- ctrl+shift+b focuses column 2.

## The rail (86 to 119)

- One box 4 wide: ✳, ⌂, then for each repo a bar in its colour and one symbol per project. The open project has the ▎ mark. S12 leaves ⌂ out, but then a loose tab waiting on you wouldn't show.
- ✳ and ⌂ turn into ● or ✦ when something there needs you. A project with no sessions is `·`.
- Rows that don't fit: as the strip, `↑` / `↓` in purple when something hidden needs you.
- The bottom bar stays, the window's width, with the waiting count it already has there plus `◆ n` for decisions.
- The columns slide out over the terminal. Which one is out follows focus, so there's no state to get out of step: focus in Everything or Projects draws column 1 at its full 32, focus in column 2 draws that at 37, focus on the terminal puts it away. The terminal isn't resized.
- ctrl+shift+b slides column 1 out, and again (or esc) puts it back. Enter on a project goes on to column 2, as at full width. ctrl+shift+h from the terminal slides column 2 out.
- A click on a project's symbol goes to it; anywhere else on the rail slides column 1 out.
- Under 86 the same keys slide the columns out. Not while zoomed.
- The slide takes 150 ms, or none with motion off.
- The harness drop-down and the floating space go away when a column slides out, and copy mode puts the column away.

## Search, and naming a project

These need the full width. On the strip, column 1 slides out at 32 over column 2 while search, a new project's name, a rename or an archive question is up, and goes back to the strip after. On the rail it's the same slide-out as always.

## Resizing

A focused block that goes because the window got narrower gives focus to the terminal, the Session block included. On the strip column 1 and column 2 keep focus.

## Approaches considered

- **A new strip block swapped in with `SetColumn1`.** Closing search calls `SetColumn1(nil)`, and the block would repeat column 1's cursor, landing, number and drop code. Not picked.
- **The two blocks draw themselves short (picked).** One branch in each for the rows and the drawing.
- **The slide-out as a Float.** Floats take every key and have their own way back, so column 1's keys would need routing again. Not picked: focus already says which column is wanted.

## Not in this

A short label per project that you can set. Columns on the rail at the same time as each other.
