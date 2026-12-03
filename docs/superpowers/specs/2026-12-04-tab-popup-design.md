# The tab popup and the whole command

This document covers two stage 3 items that sit together in the tab bar: the popup beside the highlighted tab while you move through the bar (back from the floatterm), and `c` on a highlighted tab showing its whole running command.

## Why

The bar packs a lot into two rows of symbols: `↻`, `◌ 1h7m`, a cut-off last action, `94%`, `✓`, a group label, the project colour on the edge, plugins' badges. A asked (4 December) for "all information should be expanded upon in there so you can understand it". A shell tab's name is only its program's name (`go`), so what's actually running (`go test -race ./internal/app/...`) can't be read anywhere.

## What it does

While tab bar mode is on (`ctrl+shift+b`, or the prefix then `b`), a box sits beside the highlighted tab, to the right of the bar and level with the tab's row (pushed up when it would run off the bottom). Nothing is dimmed and it takes no keys of its own: the bar's keys work as they do now. It moves with the highlight and goes when you leave the bar.

It says, one line each and only the lines that apply:

| What | Line |
| --- | --- |
| Title | the tab's number, emoji and full name |
| `↻` | "Running on an older InOut build. Prefix then L to reload it." |
| Look | "Claude flagged this tab: <the whole line>" |
| needs you | "Claude is waiting for you: <what it asked>" |
| `◌` | "Claude has been working on this turn for 1 hour 7 minutes" |
| last action | "Last thing it did: <the whole action>" (wrapped, never cut) |
| `%` | "94% of Claude's context used; it will compact soon" (the second half from 80%) |
| `✓` | "Claude finished its turn and is waiting for you" |
| shell | "Running: <the whole command>" or "Idle at a prompt" |
| group | "In the group <name>" |
| project | "Project <folder>, shown in this colour" with a swatch in the colour |
| badges | each plugin's badge text with the plugin's name |
| offer / found | "Offering a file to open" / "3 found files you haven't opened (f)" |
| float | "Has a floating space with 2 tabs" |
| folder | "In <folder>" |
| keys | the keys that apply here: `enter` open, `r` rename, `x` close, `K`/`J` move, `f` found (when there are any), `c` whole command (when one runs), `L` reload (when `↻`) |

"Named by Claude" for the group, a label, putting a tab under another and Claude's summary aren't built yet, so they join the popup when they are. The box is at most 60 columns wide, or whatever fits beside the bar; with less than 24 columns free it isn't shown.

`c` in the bar opens a box in the middle of the screen with the screen dimmed behind it, titled with the tab, holding the whole command wrapped across as many lines as it needs. `y` copies it and closes the box, Esc or `c` again closes it. With nothing running it says so. `c` was free in the bar.

## How the command gets to the window

The server already finds each tab's foreground process (`term.Info` gives its pid). It now also reads that process's whole command line (`kern.procargs2` on macOS, `/proc/<pid>/cmdline` on Linux) in the same periodic refresh, and sends it as `command` on the tab's info. A tab whose own program has the terminal (an idle shell, a Claude tab) sends its own program's command line. Nothing is saved.

## Approaches

| Approach | Trade-off |
| --- | --- |
| **Command on every tab's info (chosen)** | Costs one sysctl per tab per refresh, which the refresh already does for the name. The popup and `c` show it straight away. |
| Ask the server when `c` is pressed | Less sent, but the popup couldn't show it without asking on every move. |

## My calls

- The popup never dims and never takes keys, so moving through the bar feels the same as now.
- Lines for things that don't apply are left out rather than showing "no".
- `c` gets a dimmed box rather than the strip, because a long command needs several lines.
