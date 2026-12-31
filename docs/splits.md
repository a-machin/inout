# Splits

Two or more tabs side by side.

## Two tabs side by side

Two or more open tabs can share the session panel (the part of the window beside the columns, where the open tab shows), side by side or one above the other. Example: a project's main agent (Project harness in the sessions list) on the left and its builder on the right, so you can type to the main agent while you watch the builder work. The tabs shown together are a split, and each one's part of the panel is a pane. They're still ordinary tabs, so taking one out of the split leaves it running.

### The quick keys

Press `ctrl+b`, let go, then the second key:

| Key | What it does |
| --- | --- |
| `ctrl+b` `M` | Puts the project's harness, its main agent, on the left of the session you're in, or on another side if there's no room. Again from that session takes it out |
| `ctrl+b` `-` | Puts the tab you were in before this one beside it, notes, a forum or a board too. You stay where you are |
| `ctrl+b` `%` / `ctrl+b` `"` | Opens a new shell on the right / below, and you type in it |
| `ctrl+b` `+` | Opens a new Claude beside this session, and you type in it |
| `ctrl+b` `;` | Goes to the pane you were in before this one. Again comes back |
| `ctrl+b` `{` / `ctrl+b` `}` | Swaps this pane with the one before / after it |
| `ctrl+b` `=` | Makes the panes even |
| `ctrl+b` `!` | Takes this pane out of the split. Its tab stays open. With two panes that ends the split |

In a split these are one press:

| Key | What it does |
| --- | --- |
| `ctrl+shift+h` / `j` / `k` / `l` | Goes to the pane on the left / below / above / on the right |
| `ctrl+alt+h` / `j` / `k` / `l` | Moves the edge between this pane and the next one left / down / up / right. In the last pane it's the edge before it. Hold it to go on |
| `ctrl+alt+f` | Shows only this pane. Again shows them all |

Example: you're in a builder. `ctrl+b` `M` puts its main agent on the left, `ctrl+shift+h` goes to it, `ctrl+alt+l` makes it wider, and `ctrl+b` `!` takes it out again.

`ctrl+alt` is `ctrl+option` on a Mac. The four that move an edge need a terminal that gives every key its own name, as Warp, iTerm2, Ghostty and kitty can. In others, macOS's Terminal and tmux among them, they go to the program, because some send the same thing for `ctrl+alt+backspace`. There, use `ctrl+b` `Z` to move the edges (see [Arranging the panes](#arranging-the-panes)). To fill the panel in one of those, use `ctrl+b` `F`.

With no split these keys go to the program too. To send one to the program in a split, press `ctrl+b` and then the key.

### Adding any tab and taking one out

With the keyboard, press `ctrl+b` then `s` ("Split with another tab" in the palette):

1. Pick the tab. Every other open tab is listed, main agents, forums, boards and notes too. The notes, forum and board of the project the sessions list is on are there even when they aren't open yet.
2. Choose its side with an arrow, or `h` `j` `k` `l` as in vim. `enter` takes the first side with room, and `esc` cancels.

With the mouse, drag the tab's row from the sessions list onto the panel. The part it will take lights up, and it goes there when you let go. `esc` cancels. Notes, Forum and Board can be dragged whether or not they're open: one that isn't opens straight into the pane. So can the Main harness from Projects, while it's running. A row that can't be a pane, such as Overview, says why. In a split, drag a pane by its title to move it.

You carry on typing where you were. A tab is in one split at a time, so one that's already in another leaves it.

To take a pane out with the mouse, click `▯ ▯ unsplit` at the right end of its title, or drag it by its title onto the sessions list. In a narrow pane only the `▯ ▯` shows, and with the pointer on it, it says "Take out of the split". The tab stays open and what's in it goes on running. With two panes, taking either out ends the split.

With the keyboard, press `ctrl+b` then `!` to take out the pane you're in. For another one, press `ctrl+b` then `s` and pick its "Take out" row at the top, or type its name.

A pane needs 42 columns and 8 rows, so in a small window there may be room on some sides only, or none.

### Moving between panes

One pane has your keys, and only that one gets what you type. It has the blue border. `ctrl+shift+h` / `j` / `k` / `l` go to the pane that way, and from the outermost pane to the area beside it. `ctrl+b` then an arrow does the same, for a terminal that doesn't pass those on. A click in a pane goes there too.

In the sessions list, `◧` marks a tab that's in a split. Going to one shows its whole split, with your keys in that tab. Going to any other tab shows that tab alone, and the split is there when you go back.

### Arranging the panes

With the mouse, drag the edge between two panes to resize them. For one pane above another that's the line along the bottom of the upper one, as the line under it is the lower one's title. What's in them redraws at the new size while you drag, up to 30 times a second. A pane stops at 42 columns by 8 rows. `esc` before you let go puts the edge back, and a double-click on it makes the two panes the same size. The sizes are kept over a restart, as they are with the keys.

The quick keys do most of this. To change several things in a row, press `ctrl+b` then `Z` ("Arrange panes" in the palette) in a split. Until you press `esc` or `enter`, these keys are for the pane you're in and nothing you press reaches a program:

| Key | Action |
| --- | --- |
| `h` / `j` / `k` / `l` | Move the pane's edge left / down / up / right. With one pane beside another, `l` makes the left one wider and `h` the right one. It stops at 42 columns by 8 rows |
| `H` / `J` / `K` / `L` | Swap with the pane that way. You stay in the same tab |
| `z` | Show only this pane, or all of them again. The others go on running |
| `x` | Take this tab out of the split. It stays open |
| `ctrl+shift+h` / `j` / `k` / `l` | Go to the pane that way |
| `esc` / `enter` | Done |

A pane that fills the panel still does when you go to another tab and come back. To see them all again, press `ctrl+alt+f`, or `ctrl+b` then `F`. Going to another pane of its split does it too, with `ctrl+shift+h` / `j` / `k` / `l`, `ctrl+b` `;` or a click in the sessions list, and so does adding one. If the tab that fills the panel closes, you go to another pane of its split and see the rest again. Until then the keys that resize and swap have no other pane to work on. This isn't the same as `ctrl+b` then `z`, which hides the columns and leaves every pane showing.

### While you type in another pane

- **Reading back:** the wheel scrolls the pane under the pointer, and it stays on those lines while its session prints (see [Copy mode and scrolling back](copying.md#copy-mode-and-scrolling-back)).
- **Forum posts** wake a session you can see, as long as your keys aren't in it and nothing is half typed there.
- **When a session needs you**, its pane's title turns purple with the same mark as its row. One that stopped on an error turns red and says why. No notice pops up over the panel. A desktop notification comes only if you're in another app, you haven't used InOut for a minute, or something covers the pane.
- **Decisions:** one decisions strip runs under the whole split. It's for the pane with your keys, and its border says which that is.
- **A side view** doesn't show beside its session. The session's title has `◫` and the view's name, and going to it puts it over the whole split until you go back.

### What's kept

A split stays when you close the window, restart InOut or install a new build. Every window shows the same splits, so a change in one shows in the others. Showing only one pane is the exception: it's only for that window, and isn't kept. In a window too small for a split you see only the pane with your keys, and its border says how many are hidden. They come back when there's room.
