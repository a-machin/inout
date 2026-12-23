# 3I Integration

This document outlines how the parts of split panes were tried together on one build, what that found, and what was done about it. New behaviour is separate work and not in scope.

## How it was tried

A throwaway InOut in tmux with its own HOME, state and config folders, made-up projects from `scripts/seed-demo`, a stand-in for Claude and the decisions plugin. Keys and the mouse were sent as the bytes a terminal sends. The heavy stand-in prints 3,000 lines again each time it's resized.

For "nothing changes without a split", the same 33 steps ran on this build and on the one from before panes (a35a7c70), and the screens were compared cell by cell.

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
| The README had no word on moving between panes, the `◧` mark, needing Ash in a pane, or what's kept | The section is rewritten as one piece |
| The design guidelines had nothing on panes | Rules 35 to 40, and a line in the checklist |
| After a restart, zsh leaves a stray `%` line for each prompt printed at another width | Left. It does the same without panes, after the window changes size |

## The checklist, for panes

- **Level:** none of its own. A pane is a tab, at whatever level that is. The keys are under Session (`s`) and View (`Z`).
- **Place:** the session panel (rule 35).
- **Keyboard alone, mouse alone:** adding, moving between and rearranging panes, both. Resizing, filling the panel and taking one out need the keyboard, though the bottom bar's hints for filling and taking out can be clicked. Dragging an edge is on the board.
- **Prefix key, help and README:** yes for both keys.
- **Hints only in the bottom bar:** yes.
- **One of it:** yes. A tab in a pane is the same tab as in the list.
- **Taking Ash's keys:** nothing an agent or plugin does moves them between panes. A `goto_tab` does, as it does today with no split.
- **In a pane:** at the least size, without the keys and over the decisions box, all tried.
