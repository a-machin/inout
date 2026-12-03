# The floating space

This document covers the stage 3 item that turns the floating terminal into a floating space per tab.

## Why

A asked (4 December) for the floating terminal to become a space belonging to one tab, with its own row of tabs: terminals, pins and later the tab's notes (notes live here, not in a pane down the side). Stage 1's row of every tab's floating terminal goes, and the space no longer follows you when you change tab.

## What it does

- `ctrl+\` opens and closes the focused tab's floating space, as now. It opens on the space tab you last had showing, or a new terminal in the tab's folder when the space is empty.
- The row at the top of the box lists the space's own tabs, in the order they were made: `⌗ 1 zsh`, `⌗ 2 go`, `📌 3 panic: runtime error…`. The one showing is highlighted, and the tab's folder sits at the right as now.
- While it's open, `ctrl+shift+n` / `ctrl+shift+p` move between the space's own tabs and leave the main tab alone. Next after the last goes back to the first.
- While it's open, new tab (`ctrl+t`, or the prefix then `t`) makes another terminal in the space, and close tab (the prefix then `x`) closes the space tab showing, asking first when something runs in it as the float does now. Closing the last one hides the space.
- Changing the main tab any other way while it's open (a click in the bar, a toast's `ctrl+shift+g`, the palette) hides the space. To get to another tab's floating space you close it, switch tab and open it again.
- The bottom row names those keys: `ctrl+\ hide  ctrl+shift+n/p switch  ^t new  ^b x close`.
- In the bar, `⌗` on a tab still means it has a floating space.

## How it's built

Each space tab is an ordinary floating tab on the server (`floatOf` set), as the floating terminal is now, so it survives restarts. The server stops limiting a tab to one: `new` with `floatOf` and `another: true` always starts a new terminal, while plain `floatOf` keeps today's meaning (the first, or a new one when there's none), so an older window still works. Pins (see the pinning spec) are space tabs too.

The window remembers which space tab showed last for each tab, for as long as it runs. When it asked for a new one, the first space tab for that owner that it hadn't seen before becomes the one showing.

## Approaches

| Approach | Trade-off |
| --- | --- |
| **Several floats per tab on the server (chosen)** | Reuses everything the float already has: holders, restore, copy mode, the gutter, closing with its tab. |
| One float with its own multiplexer inside | Would need a second tab system inside one terminal. |
| Space tabs only in the window | Lost on detach, and pins couldn't be read with copy mode. |

## My calls

- New and close act on the space while it's open (in the decisions pane for A to overrule).
- Switching wraps round at the ends.
- Which space tab showed last is not saved across restarts; the first is shown after one.
