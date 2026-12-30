# 2F Drag to split

This document outlines how the user puts a tab in a pane with the mouse. It builds on 1D's `AddPane`, so a drop and prefix `s` do the same thing. Resizing by dragging the line between panes is separate work and not in scope.

## What the user sees

The user is in a builder and wants its main agent on the left.

1. Press on the main agent's row in column 2 and hold. Nothing changes.
2. Move off the row, over the builder. The part of the panel the main agent will take lights up with its name in it, and the bottom bar says "Put Project harness · shop to the left of builder · shop, esc cancels".
3. Let go. The main agent is there, and the keys are still in the builder.

```
+- builder ------------------------------+
|+--------------------+                  |
||                    | builder's        |
||  Project harness   | screen, still    |
||      · shop        | live             |
||                    |                  |
|+--------------------+                  |
+----------------------------------------+
```

Letting go anywhere else, or esc, leaves everything as it was before the press.

## When a click opens a tab

A press opens the tab at once today, so dragging one would first replace the pane it's meant to go beside.

| Option | For | Against |
|---|---|---|
| Open on the press, go back when a drag starts | A click is as quick as now | The screen changes twice. Going back means undoing the keys, copy mode, scrolling, the project, an open float and the list's cursor, and the server has already been told: a session's "finished" mark is cleared by opening it |
| **Open when the button is let go** | A drag has nothing to undo, as the press did nothing | A click opens on the way up, so later by as long as the button is held |

Picked the second. The press is kept, and letting go on the same row carries it out just as it is today, so a click still does everything it did. If the list has moved meanwhile, it's still the row that was pressed, and nothing happens if that has gone.

- A drag starts when the pointer leaves the row, not at the first movement. Otherwise a click with a small slip along the row would open nothing.
- The row looks chosen from the press on, so a click doesn't feel slower.
- Only rows that can be dragged wait. Headings, +new, a decision mark and rows with no tab yet act on the press as now.
- If a pop-up or a float opens while the button is down, letting go does nothing, as the press was for what was there before.
- A float that's open stays open while the button is down, as its closing is part of the press. What's under it takes no drop.

## Which side a point means

| Option | For | Against |
|---|---|---|
| Bands along the edges, nothing in the middle | Hard to do by accident | The middle of a pane, the easiest place to aim for, does nothing |
| **The nearest edge** | Every point means a side, and the lit area shows which | Near a corner a small move changes it |

Picked the nearest edge, measured as a share of the pane's width or height. A cell is about twice as tall as it is wide and panes are wide, so counting cells would make nearly every point mean above or below. Only sides with room count: in a panel too narrow for two side by side, the left edge lights the top or bottom half. The middle is right, as enter is for prefix `s`.

## What lights up

Exactly where the tab will land, worked out by the same code that then places it (`besideIn`, then the areas of the split it gives). So it can be somewhere other than half of the pane under the pointer:

- a tab already in this split is taken out first, which moves the others
- a third pane gets half of its neighbour's share
- a side view beside the session goes, as a split has none

## When it can't go there

- **No room on any side:** nothing lights. A small grey box in the middle of the pane says "No room for another pane", and so does the bar. Letting go changes nothing and leaves the bar saying so.
- **The pane it's already in:** the bar says a tab can't go beside itself.
- **The strip, a float, a side view that covers the panel, a pop-up or an empty project:** nothing lights and nothing drops.

## What can be dragged

Any row in column 2 with an open tab: sessions, main agents, the forum, the board and notes. Only sessions can go to another project, so Projects lights and takes a drop for those alone, as now. A shell that belongs to a float isn't a tab in the list and can't be a pane.

A pane can also be dragged by its title, to another side or another pane of its split. It's the same kept press with the title as the row, so it's small. A click there still gives that pane the keys. With no split a title does what it does now.

## Ending a drag

- The keys, the list's cursor and the screen haven't changed, so ending one only forgets it.
- esc ends it and does nothing else: it doesn't reach the program. The button coming up afterwards does nothing.
- The window losing focus or a new press ends it, as now. So does the pointer moving with no button down: Warp doesn't report a release outside its terminal area, going by its source.

## What changes for someone who never splits

A click on a tab opens it when the button comes up instead of when it goes down, and dragging a session to a project no longer opens it first. Decided 10 says nothing changes with no split, so this is an exception: the first drag has to start from there.

## Parts

- `internal/app/panedrop.go`: keeping a press and letting it go, where a drop would land, and drawing that.
- `shellmouse.go`: motion and the release go to a kept press first.
- `listblock.go`: which rows can be dragged, and the kept press.
- `mouse.go`, `model.go`, `keypress.go`: keeping a press, and forgetting one.
- `listdraw.go`: the pressed row's look.
- `strip.go`: the bar's words. `view.go`: one call for the lit area, over the panes and under the columns and floats.

Only a dragged session is given to the code that drops on Projects, so that needs no change.
