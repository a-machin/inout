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

## The pages and the palette

- **Overview.** Each filter is a button with its count, and lit when it's on. A card's last row is a strip with the branch, the context used and a Peek button, which does what `space` does. A card that needs you is on faint purple.
- **Catch me up.** Two lines a session while they all fit, else one: its name and age, then what it says with a button for what opening it is for ("Answer →", "Read →"). The whole row is the button.
- **Both** have `esc ×` at the top right to click.
- **The palette** says what it searches while it's empty, and has a blank row between its sections when there's room.
- **Changes and the timeline.** Lines that went are on red and lines that came on green, the whole width. A line that wraps has its sign once. The timeline's last row is a track to click along, earliest at the left, with an arrow at each end; `←` and `→` go the same ways.
- **Keys** in the bottom bar and the answers to a question sit on a cap, in the same columns as before.

## Checked on screen

- The number on the bar's "working" button is how many cards a click on it shows, so main agents and harnesses aren't in it. "All projects" in column 1 still counts them, as the list a click on that opens has them.
- Words have a contrast of at least 4.5 with every row they can be on, in both themes, and a test holds the themes to it. A repo's colour is lightened or darkened until it has that, and so is what's under the pointer.
- In the light theme what's behind a float fades towards white, not black.
