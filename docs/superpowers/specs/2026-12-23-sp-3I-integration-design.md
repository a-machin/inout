# 3I Integration

This document outlines how the parts of split panes were tried together on one build, what that found, and what was done about it. New behaviour is separate work and not in scope.

## How it was tried

A throwaway InOut in tmux with its own HOME, state and config folders, made-up projects from `scripts/seed-demo`, a stand-in for Claude and the decisions plugin. Keys and the mouse were sent as the bytes a terminal sends. The heavy stand-in prints 3,000 lines again each time it's resized.

Once before quicker drawing came in (3025b39f), and all of it again after (f54c70ab).

For "nothing changes without a split", the same 33 steps ran on two builds and the screens were compared row by row, colours included, less clocks and spinners: 3025b39f against the one from before panes (a35a7c70), then f54c70ab against the batch it was merged with (205fb7d5).

## Which gaps to fix here

| Option | For | Against |
|---|---|---|
| Report everything, fix nothing | The branch stays small | Small faults between two workstreams have no owner left to fix them |
| **Fix what's a few lines and changes only what a split shows, report the rest** | The seams get closed | Two small changes nobody designed up front |
| Fix everything, the board's three included | Nothing left over | Two of those need a change to the show message or a new way of dragging, on the last day |

Picked the second.

## What it found

| Found | What was done |
|---|---|
| In a window too small for a split, the open pane fills the panel with nothing to say the others are still there. A pane filled on purpose already says "1 pane hidden" | The border says it in both cases. The title is cut to leave room, and a pane that's scrolled back says both |
| The box under a split says "Decisions · main" for every main agent, where the pane's title says "Project harness" (guideline 19) | It uses the pane's name for it, with the project in front when another project's pane has the same name |
| The README said a post never wakes a session a window is showing. One in a pane without the keys is woken | Corrected |
| The README had no word on moving between panes, the `◧` mark, needing the user in a pane, or what's kept | The section is rewritten as one piece |
| The design guidelines had nothing on panes | Rules 35 to 40, and a line in the checklist |
| After a restart, zsh leaves a stray `%` line for each prompt printed at another width | Left. It does the same without panes, after the window changes size |

## The checklist, for panes

- **Level:** none of its own. A pane is a tab, at whatever level that is. The keys are under Session (`s`) and View (`Z`).
- **Place:** the session panel (rule 35).
- **Keyboard alone, mouse alone:** adding, moving between and rearranging panes, both. Resizing, filling the panel and taking one out need the keyboard, though the bottom bar's hints for filling and taking out can be clicked. Dragging an edge is on the board.
- **Prefix key, help and README:** yes for both keys.
- **Hints only in the bottom bar:** yes.
- **One of it:** yes. A tab in a pane is the same tab as in the list.
- **Taking the user's keys:** nothing an agent or plugin does moves them between panes. A `goto_tab` does, as it does today with no split.
- **In a pane:** at the least size, without the keys and over the decisions box, all tried.

## The ten cases, on f54c70ab

| Case | What was seen |
|---|---|
| 1. Type to the main agent while its builder prints | Every key went to the main agent, none to the builder |
| 2. Split by key and by drag | Side by side, stacked, three and four panes. The lit area was where the tab landed |
| 3. Arranging with a key held | 49 presses resized two heavy stand-ins, which settled within the second. Panes stopped at 42 by 8. No key reached a program |
| 4. A forum post to a builder in view | In at once with the keys elsewhere. Held with the keys in it, and in once they left. Held with half a line typed. That it then arrives with the next prompt was seen on 3025b39f only |
| 5. Reading back while the other prints | The lines stayed put while typing in the other pane, moving the keys, moving an edge of other panes and dropping a tab in. Resizing the pane itself returned it to live |
| 6. The decisions box | Closed and open under three stacked panes, which kept their 8 rows |
| 7. Windows and restarts | The split came back in a new window, after a restart and after the server was killed. Old windows from a35a7c70 and 205fb7d5 went on working on the new server, and the split was kept |
| 8. Two windows | A resize showed in both. Filling the panel stayed in its own window |
| 9. Too narrow, then wide | "3 panes hidden" at 140 and at 80 columns, and the same split again at 200 |
| 10. No split | From panes, only a tab opening as the button comes up, and the new keys in the menus |

InOut now types a post only into a Claude whose screen shows its empty prompt box, so a stand-in has to draw one.

On a450b27a, with two panes open, the theme went from `dark` to `light`, `nord` and back: both titles, the lit border and the decisions box changed together, and a half-typed line stayed. A session stopped at a made-up usage limit said "stopped: usage limit until 10:30pm" in red on its pane without the keys, and the title went back to normal when the session carried on.

A fresh reader could make a split, move in it and undo it from the README alone. The README was wrong about getting back from a filled pane, and is corrected.
