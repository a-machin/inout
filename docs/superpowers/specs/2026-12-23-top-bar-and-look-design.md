# The top bar and the look

InOut keeps the layout and the feel it has, and takes the look of the design page drawn on 23 December: a top bar, real buttons, something that changes under the pointer, more space, fewer lines and fewer colours. Each part is a commit of its own.

## The top bar

One row over everything: the app's mark and name, then buttons for Overview, Catch me up, the palette ("Search or run a command"), how many sessions work, notifications and help. Each shows its key.

- On by default, `topBar` in settings.json turns it off (Settings, "Top bar"). It needs a window of 28 rows and goes while a session is zoomed.
- The terminal keeps its columns, so never under 80 where the window allows it. It loses one row.
- Nothing is said twice. With the bar up, column 1 has no row of its own for help and the name, Everything has no row for new notifications, and the bottom bar leaves out the palette and help. Decisions and what waits stay at the bottom right.
- A button does what its key does, and a second click closes what it opened. What's open is lit.
- Short of room, the search field narrows, then Catch me up goes (it has its row and its key), then the working count, then help.
- There is no Terminal button.

Set aside: two rows, which costs the terminal more for no more buttons, and putting decisions in it, which are at the bottom right already.

## Space, lines and colours

- **Lines.** Only the place the keys go to has a frame. The other blocks are panels: a slightly lighter background, the title on a thin line, and one thin line down the right. No block moves or changes size when it gets the focus. `frames` set to `"all"` puts a frame round every block, as before, without the added space.
- **Space.** A blank row under each block's title when the whole column fits with it, and one between repos in column 1 and between groups in column 2. They go one at a time as the window gets shorter, always before a session has to scroll out of sight.
- **Colours.** Purple is for what needs you, and a row that waits has a faint purple behind it. Blue is for what has the keys, what's open or chosen, and the keys to press. Repo colours are mixed two fifths of the way to grey: still told apart, no longer the brightest thing in the window. A plugin's `accent` stays purple and its `highlight` is unchanged.

Set aside: a frame round everything as the default. With five boxes on screen the one with the keys is hard to pick out.
