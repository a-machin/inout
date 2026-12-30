# Dragging the edge between two panes

This document covers changing the size of split panes with the mouse, and three small faults in splits fixed with it. Resizing with the keys was built with [arranging the panes](2026-12-23-sp-1E-arrange-design.md).

## What it does

The edge between two panes turns heavy under the pointer, with a small handle in its middle, and the bottom bar says what dragging it does. Hold it and move: both panes, and the programs in them, change size as it goes. Letting go keeps the size, after a restart too. Esc puts it back. A double-click makes the two panes beside it the same size.

A plain click on a border still gives that pane the keys. Selecting text, a program that uses the mouse itself, and dragging a tab or a pane by its title go over an edge as they did.

## Choices

All were taken by the session that built it.

### How often the programs are told

| Option | For | Against |
|---|---|---|
| Every cell the pointer moves | Nothing is ever behind | A fast drag is hundreds of sizes a second, and a full-screen program draws everything again for each |
| **At most every 33 ms, and once more when the pointer stops** | The same pace as holding a resize key, which programs were measured to keep up with | Panes can be a cell or two behind a fast pointer for a moment |
| Only as it's let go, with a line shown meanwhile | One size a drag | You can't see how the text will fit until it's done |

### When the server is told of the split

Once, as the edge is let go. The server saves it to a file and passes it to other windows, so doing that 30 times a second would be work for nothing. If another window changes a different split meanwhile, that is kept.

### What counts as the edge between a pane and the one below it

Only the bottom line of the upper pane. The line under it is the lower pane's title, and dragging a title already moves that pane.

### What a double-click makes the same

The two panes beside the edge, and not every pane of the split. Those are the two it's between.

## Faults fixed with it

- Closing the pane that fills the panel went to the next tab in the list. It goes to another pane of its split now. The window tells the server which panes are behind the one that fills it, so both pick the same.
- Notes that got stuck closing were out of their split in the window and still in it in the server. Both have them out while they close, and in again if they don't.
- With two board tabs open for one repo, the server could close the one just put in a pane. It was real: the server kept the one opened first and the window showed the first in its list. The window now says which it has.

## Measured

Taken on 31 December with the Mac busy with other sessions (load 12 to 16). The limits are the ones for [arranging by key](2026-12-23-sp-1E-arrange-design.md) and [drawing](2026-12-23-sp-0B-drawing-speed-design.md).

`BenchmarkDraggingAnEdge` has four panes, three of them drawing their whole screen 30 times a second. It drags the edge down the middle 25 cells in about 135 ms, there and back, ten times over. Three runs:

| | Run 1 | Run 2 | Run 3 | Limit |
|---|---|---|---|---|
| Sizes each program got in a drag of 25 cells, at most | 5 | 6 | 6 | one every 33 ms, and the last |
| From the last move to every program drawn at its new size, middle of 20 | 30 ms | 32 ms | 29 ms | 33 ms |
| The same, slowest of 20 | 37 ms | 51 ms | 53 ms | none set |
| Drawing the window once | 3.0 ms | 3.6 ms | 3.2 ms | 33 ms |

Typing with four panes, the others printing, took 12 to 15 ms from key to screen (middle of 40). That's with no drag going on. Typing during a drag wasn't measured.

## With a pane showing its past

The first change of size ends rewinding, as it does with the resize keys, and the bar says so. The drag goes on. Keys are ignored for a moment after rewinding ends, apart from esc while an edge is held, which puts it back.
