# 1E Arrange

This document outlines how the user resizes and swaps the panes of a split, fills the session panel with one, and takes one out while arranging. Adding a pane, dragging a tab and keeping splits after a restart are separate work and not in scope.

## What the user sees

A main agent is on the left with the keys, a builder on the right. The user presses the prefix then `Z`, and the bottom bar changes:

```
Arrange   h j k l resize   H J K L swap   z fill   x take out   esc done
```

- `l` moves the edge between them 4 columns right, so the main agent gets wider. `h` moves it back.
- `L` swaps them. The main agent is now on the right, and still has the keys.
- `z` fills the panel with the main agent. The builder goes on running out of view. `z` again brings it back.
- `x` takes the main agent out of the split. It's still open.
- `esc` or `enter` ends arranging, and typing goes to the pane with the keys again.

## What `h` means in the left pane and the right one

| Option | For | Against |
|---|---|---|
| `l` is always wider, `h` always narrower | One meaning per key: grow and shrink | In the right pane, `l` moves the edge left, against the key. `j` and `k` have no natural "grow" |
| **The key moves the edge that way** | What the user sees moves the way they press, in either pane. As in tmux | `l` makes the left pane wider and the right one narrower |

Picked the second. With the keys in the right pane, wanting it wider, the user looks at its left edge and presses `h` to push it left. Under "grow" they'd press `l` and see the edge go left.

A pane in the middle has two edges. The key moves its right one (or bottom one), as in tmux, and the left one is moved from the pane on that side. The last pane in a row has only its left (or top) edge, so it moves that.

Only the two sides of that edge change. It stops where either would go under 42 columns by 8 rows, or under what the panes stacked inside it need, and doesn't push the next pane along. The bar then says "That's as far as it goes". With no edge that way (`j` with the panes side by side) it says "No pane above or below".

## How far one press goes

| Option | For | Against |
|---|---|---|
| 1 cell | Exact | A 131 column panel has 47 columns of travel: 47 presses |
| **4 columns or 2 rows** | About 12 presses from one end to the other, and a held key takes half a second. A cell is about twice as tall as it's wide, so both look the same distance | Not exact to the cell |
| A tenth of the panel | Few presses | Differs between windows, and coarse in a big one |

The last press goes the rest of the way, if that's less than 4 or 2.

## When the programs are resized

| Option | For | Against |
|---|---|---|
| **At every press** | What's on screen is what the user gets. Already how dragging the window's own edge works | A held key makes a Claude redraw about 30 times a second |
| A moment after the last press | One redraw | Until then the panes are cut short or have a gap, and the window and server disagree on sizes |
| When arranging ends | One redraw | The user picks a size without seeing how the text wraps in it |

Picked the first, after measuring. In a real window, server and tabs, a program that clears and prints everything again at each resize was given 20 resizes 33 ms apart, as a held key sends them. This is the time from the last one until its text showed at the final size:

| Lines it prints again | One resize | After 20 in a row |
|---|---|---|
| 50 | 775 ms | 217 ms |
| 3,000 | 526 ms | 239 ms |

So resizes don't queue up: a run of them settles no later than one. The Mac was very busy (load 60 to 100), so the figures are rough, and it was a stand-in rather than a real Claude. If a Claude turns out to flicker, the wait goes in one place, `rearrange`.

## Filling the panel

The pane that fills the panel is treated as if there were no split: the others are left out of the show message, its decisions strip is its own, and its side view can sit beside it. It's done in `shownSplit` and `panesWith`, so everything that asks what's on screen agrees.

Is it remembered when the user leaves and comes back?

| Option | For | Against |
|---|---|---|
| No | Going to the split always shows all of it | The user fills the panel to read a long diff, looks at the forum for a second, and comes back to half a panel |
| **Yes, until the user goes to another pane of that split** | Comes back as it was left, as in tmux | The user may forget the others are there |

Picked the second. Going to another pane of the split, by its row or a pop-up, shows the whole split, and it stays whole. Adding a pane also ends it, as the user wants to see what they added. Taking out or closing another pane doesn't. It isn't kept over a restart.

Resizing and swapping do nothing while a pane fills the panel, as the user couldn't see what they did. The bar offers only `z show all`, `x take out` and `esc done`.

## The mode

It's a mode of the window, like choosing a side after prefix `s`. It gets every key, so none reaches a program. A paste, the wheel, and a click on anything but the hints do nothing.

It ends only with `esc` or `enter`. The other choice was to end it when there's nothing left to arrange: the user takes out one of two panes, or a builder's tab closes by itself. But then the `esc` they were about to press would go to a Claude and interrupt it, and a held `l` would type into it. So the bar says "Nothing to arrange" with `esc done`, and other keys do nothing.

`ctrl+shift+h/j/k/l` go to the next pane without ending it, as those keys do in copy mode, so three panes can be arranged in one go. They don't go on to the columns.

Starting it:

- In a tab that's in no split: "This session isn't in a split".
- In a window too small to show the split: "No room to show this split".
- With no session open: "Open a session first".
- From a column, the side view or the decisions strip it works on the open session's split, and the keys go to that session, so the lit border shows which pane it is.
- In a float it does what prefix `s` does: nothing, or "That key is for a session, not a tab of a float".

A pane that changes size returns to its live screen (1H). While one fills the panel, the others lose their place too.

## Dragging an edge with the mouse

Not here. The edge would need its own press, drag and release in the same code as selecting text, a program's own mouse and dragging a tab, a lit state under the pointer, and a rule for what a press on the border does now. It goes on the board. `Resized` below is most of what it needs.

## In the code

```diff
 // internal/layout/panes.go
+// Resized is p in area with an edge of the pane at moved by cells towards side.
+func (p Panes) Resized(area Rect, at string, side Side, cells int) (out Panes, found bool)
+// Swapped is p with tabs a and b in each other's place.
+func (p Panes) Swapped(a, b string) Panes
```

A group's shares become its sizes in cells when it's resized, so what the user set is exact at this window size and in proportion at any other.

`internal/app/arrange.go` has the mode. Every new split goes through `rearrange`, which will call 1G's `changeSplits`. `m.filled` holds the tabs filling the panel, one per split at most.

## Key

Prefix `Z`, action `arrange-panes`, "arrange panes" in the View group after `z`, where there's a spare line at 80 by 24. No direct key.

## What the frame says

While the user arranges, the note at the right of the session's frame says "arranging", not "keys go to the program". While a pane fills the panel it says what's missing, "1 pane hidden · keys go to the program", so the user can tell where the main agent went an hour later. In a narrow frame only the first half shows.

## Open Questions

- When the pane filling the panel closes by itself, the window goes to the next tab in the list and the rest of the split is kept, out of view. Going to another pane of the split would be better, but the server picks that tab from the panes on screen, and a filled panel has none. It's on the board.
