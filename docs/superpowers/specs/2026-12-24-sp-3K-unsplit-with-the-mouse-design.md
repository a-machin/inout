# 3K Undo a split with the mouse

This document outlines how the user takes a pane out of a split with the mouse. Until now it needed a key: `ctrl+b` `!`, a "Take out" row after `ctrl+b` `s`, or `x` while arranging. Opening notes, a forum or a board straight into a pane is the other half of 3K and has its own spec.

## What the user sees

Every pane has a button at the right end of its title.

```
 Room to spare
╭ InOut › 1A1 Popover float ──────────────────── ▯ ▯ unsplit ╮
 42 cells, then with the pointer on it
╭ InOut › 1A1 Popover float ───────── ▯ ▯ ╮
╭ InOut › 1A1 Po…  Take out of the split ▯ ▯ ╮
```

A click takes that pane out. Its session goes on running, and the bottom bar says "1A1 Popover float is out of the split, and still open in column 2".

Dragging a pane by its title onto column 2 or Projects does the same. The column lights up with "Take out of the split" in it before the button is let go.

## The mark

| Option | For | Against |
|---|---|---|
| `×` | Floats have it, so it's known | Reads as "close". The user: "might be confusing as a close" |
| **`▯ ▯ unsplit`** | Two boxes apart is what it does, and the word says it | Without the word, two boxes alone are a guess until the pointer is on them |
| `[] []` | Plain characters, drawn by every font | Looks like code |

Picked the second, which `main` settled from the user's own suggestion. Each box is one cell wide. Menlo, macOS's usual terminal font, has it, and macOS borrows it for a font that doesn't, such as Monaco. `◫` (a side view) and `◧` (a tab in a split) are one box with a line down it, so they don't look like two apart. One risk: a font with no such character at all shows an empty box for anything it lacks, which looks much the same. The mark is one constant, so `[] []` is a one-line change.

## When there isn't room

What goes, in this order:

1. "keys go to the program" and "arranging". The lit border and the bottom bar say those too.
2. The word "unsplit".
3. The title, cut as it is today, to keep "3 lines back", "1 pane hidden" and why a session stopped.

The boxes never go. With the pointer on the button, "Take out of the split" has the room first and the title is cut to fit.

The button is the cells it has without the pointer on it, spaces included. The words that then appear beside it aren't part of it, so moving off it to the left puts the title back.

## My calls

- **It acts when the button comes up,** and only if the pointer is still on it. A press that's let go anywhere else does nothing, so it can be changed after pressing. It never starts a drag of the title.
- **With one pane filling the panel** it takes that pane out and the rest show. The same goes for a window too small for the split.
- **It works while arranging** (`ctrl+b` `Z`), when other clicks on a pane are ignored, as it would look broken otherwise.
- **The keys** stay where they are, unless the pane that had them is the one taken out. Then the next pane has them, as with `ctrl+b` `!`.
- **All of column 2 takes the drop,** the Session block under the list included, as a pane being taken out isn't dropped on any row. In column 1 it's Projects only.
- **A second click straight after does nothing,** for half a second, as after a yes/no question. The next pane may have grown to where the button was, so a double-click would take that out too.
- **A pane that fills the panel** can't be dragged by its title, as before. Its button is the way.
- **The notice** says "in column 2" only when column 2 lists the tab. For a tab of another project it says it's still open.

With no split there's no button, and nothing else changes.
