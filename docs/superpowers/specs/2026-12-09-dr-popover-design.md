# Popover float (decisions revamp, 1C)

This document sets out how InOut gets a popover: a kind of float any plugin can declare, drawn near the top centre of the window over whatever tab A is in, sized to what the plugin asks for, with no space-tab row and no keys row. The decisions overlay (2D) and floating panel (3G) run in one. The approved design (`2026-12-09-decisions-revamp-design.md`, part 3, "Where it sits") decides that InOut gets one; this covers what it left to the builder.

## Why

ctrl+shift+d has to show the decisions overlay from any tab without it feeling like leaving the tab. Today's space floats fill a fixed box 8% in from the sides with a row of space tabs and a row of keys, which reads as a full page. The popover should read as a notification drop-down: small, at the top, the tab still visible around it, none of InOut's own furniture.

Not in scope: clicking outside to close (the mouse code is outside what 1C may change), a plugin choosing its width at run time, more than one popover open at once.

## What was decided, and by whom

All five are my calls under A's "go with recommended approaches" (p8), in the decisions pane, A can overrule any of them.

| | Decision | Pane |
|---|---|---|
| Manifest | A popover is a `[[spaces]]` block with `kind = "popover"`, `width` and `height`. Commands, keys, `space/open`, `space/close`, permissions and the server's tab record (one per tab it's opened over) all work as for spaces. | d143 |
| Closing | InOut hides it when the key or command that opened it runs again and when A switches tab; it goes when its program exits. esc goes to the program: the decisions overlay exits on esc, the panel uses esc to go back. | d144 |
| Lifetime | Changed by A after the first build: hiding a popover leaves its program running, as for a space float, and opening it again on the same tab shows the same program. The program ends only when it exits, through `space/close`, or through prefix close tab (which asks first, d158). Keys typed while it starts are held and passed on, as floats do today. | d145, d158 |
| Small windows | The popover is capped to the window. Only below 20 columns by 3 rows of content does it refuse to open (or hide), with the notice floats use today. | d146 (waiting on A) |
| Size | `width` and `height` are maximums. The program's terminal is that size, capped to the window. The box is drawn at that width and only as tall as the last row the program has written on, never under 3 rows. | d147 |

## Approaches

For the manifest, a new `[[popovers]]` section was the alternative. It would copy the space path (checks, catalogue, protocol, server ops, client code) for nothing the overlay needs, so a kind on `[[spaces]]` won.

For size, three were considered:
- Fixed width, height follows what's drawn (chosen). Gives the drop-down look and keeps the box from jumping sideways as rows of different width scroll past. Cost: a trailing row that is only background colour with no text is cut off, because the window only sees the drawn text, not cell colours.
- Fixed size. Simplest, but two decisions in a 24-row box looks like a page.
- The program asks for a size through a new op. Exact, but needs the server's connection code, which 1A owns in phase 1, and resizing a terminal makes the program redraw, which can loop.

For esc, InOut always closing on it, or a manifest flag for it, were set aside: the floating panel needs esc to go back inside the same popover, so only the program can decide.

## The manifest

```toml
[[spaces]]
id = "decisions.overlay"
title = "Decisions"
kind = "popover"        # "" or "space" (today's float) or "popover"
width = 100             # columns of content, 20 to 200
height = 24             # rows of content, 3 to 60
command = ["bin/decisions", "overlay"]
```

- `kind` is optional; empty means today's space. Anything other than `space` or `popover` is refused.
- `width` and `height` are required for a popover and refused on a space.
- `icon` stays required on a space and becomes optional on a popover (there's no tab row to show it in).
- Opened the same way as a space: a `[[commands]]` entry with `space = "decisions.overlay"` and a key (ctrl+shift+d works as a direct key), or `space/open` from the plugin's run process.

Errors follow the manifest's style: `space "decisions.overlay": kind "drawer" must be "space" or "popover"`, `space "x": width 300: must be 20 to 200`, `space "x": width and height are only for a popover`, `space "x": a popover needs width and height`.

## How it gets to the window

- `protocol.PluginSpace` gains `Kind`, `Width`, `Height` (`omitempty`), filled where the server builds `PluginsInfo`.
- The app looks a space's kind and size up by its bare id (unique, because a space id must start with its plugin's id), from the plugin info it already keeps. A float whose `TabInfo.Space` names a popover is drawn as one.
- A popover's tab record is a space's tab record, one per owner tab and space. `spaces.go` treats it exactly as a space: opening it when a record for it already exists over that tab returns that tab. (The first build started a fresh one every time; that went with the change to keep the program running.)

## Popovers and the tab's other floats

A tab can already have space floats (a shell float, a plugin's space). A popover is kept apart from them:

- It never appears in the space-tab row, and next/previous space never lands on it.
- Opening a popover while a space float shows: the popover shows instead. Hiding the popover goes back to the tab, not to the space float (the space float is still there, hidden, as when A hides it today).
- Opening popover B while popover A shows: A is hidden, then B shows (started if the tab doesn't have one yet).
- Until the popover's program arrives, nothing else is drawn and keys are held, even if the tab has other floats (today they'd go to the tab's first float). Nothing else is asked for either: the tab's first shell float is only asked for when the floating space itself opens.
- A popover nobody in this window is waiting for when it arrives stays hidden and keeps running: one A let go of while it was starting (switched tab, or pressed the key again), one the plugin opened with `space/open` before the server says to show it, one another window opened. The next open on that tab shows it.

## Where it sits

Given the tab area (`tabArea()`), at origin `tx, ty` and size `tw x th`:

- Content width `cw = min(width, tw - 4)`; terminal rows `ch = min(height, th - 3)`. (A border on each side, a column of margin each side, one row of margin above.)
- If `cw < 20` or `ch < 3` it doesn't fit (d146).
- The program's terminal is `cw x ch` (what `shown()` sends the server).
- Drawn rows `dh` = the last row of the program's screen with any non-space text, plus one, clamped to `3..ch`.
- The box is `cw + 2` wide and `dh + 2` tall, at `x = tx + (tw - cw - 2) / 2`, `y = ty + 1`.
- The terminal starts at `x + 1, y + 1`: no tab row. No keys row.
- Border colour as floats today (the focused tab's repo colour).

At a few sizes, for a popover asking 100 x 24 with 6 rows drawn:

| Tab area | Box | Terminal |
|---|---|---|
| 200 x 50 | 102 x 8 at column 49, row 1 | 100 x 24 |
| 90 x 29 | 88 x 8 at column 1, row 1 | 86 x 24 |
| 40 x 10 | 38 x 8 at column 1, row 1 | 36 x 7 |
| 22 x 10 | doesn't fit, notice | |

(Columns and rows relative to the tab area.)

## Keys

Opening takes the keys exactly as a float does now: keys go to the popover's terminal while it shows, the prefix and direct keys still work. Pressing the opening key again runs the same command, which hides it.

While a float shows, `do()` (`keypress.go`) sends prefix next/previous/new/close tab to `switchSpace`, `newSpaceTab` and `closeFloat` in `float.go`. For a popover, next/previous/new hide it and then call `do()` again with the same action now that no float shows, so it moves or opens a tab as normal. Prefix close tab behaves as it does for a space float (d158): it asks "Close <popover title>? Its program stops.", and on yes ends the popover's program and goes back to the tab. It never closes the tab underneath. A popover still starting has nothing to close yet, so prefix close tab only hides it. This keeps the change inside `float.go`.

## Closing

Every route ends with the float hidden and keys back on the tab underneath. Most only hide: the popover's program keeps running and the next open on that tab shows it again, as it left it. Three end the program.

| Route | What happens to the program |
|---|---|
| The opening key or command again | Keeps running, hidden (`toggleSpace`). |
| A switches tab (any way), or prefix next/previous/new tab | Keeps running, hidden (`hideFloat`, called from `setFocus`). |
| The window shrinks below the floor | Keeps running, hidden, with the notice. |
| The program exits (esc in the overlay) | Ended by itself. The server drops the tab; `floatsChanged` hides the float and gives the keys back, rather than moving to the tab's next space float as it does for spaces. |
| `space/close` from the plugin | Ended, as today. |
| Prefix close tab | Ended after the confirm, as for a space float (d158). |

All of this lives in `float.go`: `hideFloat`, `toggleSpace`, `switchSpace`, `closeFloat` and `newSpaceTab` look at whether the shown float is a popover. Opening looks for the tab's popover of that space in the floats the window knows and shows it, sending `new` only when there is none.

A program that wants to know it has been shown again (the decisions overlay refreshing its list, say) turns on focus events (`ESC [ ? 1004 h`): it then gets `ESC [ O` when hidden and `ESC [ I` when shown again. There's no resize, as the size doesn't change. See 2026-12-11-dr-popover-focus-design.md for exactly what is sent and when.

## Tally's test popover

`plugins/tally` declares a popover so the tests and a throwaway InOut can open one:

```toml
[[spaces]]
id = "tally.peek"
title = "Tally"
kind = "popover"
width = 40
height = 8
command = ["bin/tally", "peek"]

[[commands]]
id = "tally.peek"
title = "Peek at turn counts"
space = "tally.peek"
```

and a `[[keys]]` entry binding `ctrl+shift+l` to it (free in InOut's defaults and the built-in plugins; ctrl+shift+u is avoided because IBus takes it on Linux). `tally peek` prints the counts it can read and a line saying "esc closes", and exits on esc or q.

## Tests

- Manifest: a popover passes; refused for a bad kind, width or height out of range, width or height on a space, a popover missing either.
- Geometry: the table above, plus the drawn height following the program's last written row.
- Keys: while open they reach the popover's terminal (the show message focuses it); after closing they go to the tab.
- Hiding: by the opening command again, by switching tab, by prefix next/previous/new tab, by shrinking the window; none sends `close`, and opening again shows the same tab with no `new`.
- Ending: by the program exiting (back to the tab), and by prefix close tab (asks, then a `close` for the popover only).
- Opening a popover asks for nothing else (no shell float under it).
- Drawing: no tab row and no keys row; the tab underneath shows around the box.

## What's left to the builder

Exact names of the new fields and helpers, how the drawn-height trim reads the screen lines (`ansi.Strip` then trim), and which `termArea()` callers (copy mode, search, gutter) need the drawn height rather than the terminal's; the default is to leave them on the terminal's size. My calls: the cursor isn't drawn when it's below the drawn box; with line numbers on, the gutter comes out of the terminal's width as for floats; the 20 x 3 floor is rechecked where floats recheck theirs today (window resize, settings), not on zoom or the rail.

If any of this turns out to need a change outside the files the brief lists (most likely `app/model.go` for a field, or `app/keypress.go`), I ask A first rather than making it.
