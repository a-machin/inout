# Bar sections and harness keys

This document covers two changes to InOut's tab bar and keys: splitting the bar inside a project into a "Project" section and a "Tabs" section, and keys that open the harness for where A is.

It builds on the projects-in-tab-list branch (tab 2), which adds project rows at the top level and a "‹ Back to top level" row inside a project, and merges after it. The row shape is agreed on the forum (p3, p4).

## Why

Inside a project the bar is one tree today: forum, Asks, the main agent with every session it started nested under it, then shells. The project's own tabs get lost among the work. A wants them at the top on their own, with everything else below a break.

The harness key (prefix then space) always drops down the top-level harness, wherever A is. Inside a project the agent A usually wants is the project's main agent.

## Sections inside a project

```
  ‹ Back to top level         <- tab 2's row
  InOut                       <- the project's name, as today
  PROJECT                     <- section heading
  1 Forum
  2 planner (main)            <- the main agent on its own, no fold arrow

  TABS                        <- section heading (d85)
  3 1B1 Expired sign-in       <- sessions the main agent started, one level up
  4 2A1 Bar sections
  5 ▾ zsh ~/inout
  6     claude
```

- The Project section holds the project's forum and its main agent (`Key == "main"`). The main agent shows alone; the sessions it started move to the top of Tabs, each one level shallower, still nested under each other (d84).
- Everything else, including Asks, goes in Tabs, in the server's order.
- The window does the reordering when it builds the bar's list (d93). The server, the protocol and the home page don't change. Tab numbers, next/previous tab, folding and dragging all follow the reordered list, so they match what A sees.
- Section headings and the break are rows of their own kinds beside tab 2's (`rowSection`, `rowBreak`). j/k, arrows and clicks pass over them, so the selection goes straight from the main agent to the first tab under Tabs.
- A tab can only be dragged among tabs with the same real parent, so a session the main agent started can't be dropped among the loose shells (the server would put it back under the main agent anyway).
- When the project has no main agent and no forum, or nothing outside the Project section, the bar shows no section headings: just the tree as today.
- The top level doesn't get sections. Tab 2's layout stands there.
- Rail mode: no heading words (there's no room); the break shows as an empty row.

## Harness keys

| Key | At the top level | Inside a project |
| --- | --- | --- |
| prefix then space | drops down the top-level harness, as today | drops down the project's main agent |
| prefix then shift+space | drops down the top-level harness | drops down the top-level harness |
| ctrl+shift+h (no prefix, d88) | same as prefix then space | same as prefix then space |
| ctrl+shift+alt+h (no prefix, d96) | same as prefix then shift+space | same as prefix then shift+space |

The direct keys sit alongside the prefix keys, not instead of them. Both are direct keys, so A can override them in settings like InOut's other direct keys.

- The main agent drops down over the current tab the same way the harness does, and the same key hides it (d87). The drop-down's title is the tab's name, not "Harness".
- Pressing a harness key while the other one is down swaps to the one asked for. Pressing it while that one is down hides it.
- A project with no main agent: prefix then space drops down the top-level harness.
- "Inside a project" means the project the window is in, not one A is browsing in the bar with tab 2's rows.
- The server's harness request gains an optional project. With one, the server drops down that project's main agent and skips the harness's fresh-start rules, which are only for the harness.

### Seeing shift+space

InOut asks the terminal for basic key reporting only, at which shift+space arrives as a plain space. Seeing the shift needs InOut to ask for every key as an escape code, plus alternate keys so shifted symbols (shift+1 as "!") and other layouts still type correctly. Keys are already re-encoded for each tab from the parsed key, so typing in tabs should be unchanged, but this touches every key.

So it's a spike first (d86): turn it on, then A types in Claude, vim and a shell, pastes, and uses shifted symbols. If anything breaks, the top-level harness goes on prefix then `S` instead and the key reporting stays as it is. In a terminal that can't report every key, shift+space will still look like space; prefix then `S` is the fallback there too, so I'd bind both either way (my call).

## Approaches

| | What | Why not |
| --- | --- | --- |
| Window reorders (picked, d93) | The window builds the sectioned list from the server's tree | |
| Server sends sections | The server's tree order changes for every window | Changes the home page too, and more overlap with tab 2's server work |

For the shift+space key: fuller key reporting (picked, d86, spike first), space pressed twice, or another letter (the fallback).

## Left to the builder

- Where the reorder lives (`barTabs` or a step after it) and how the scroll and drag arithmetic counts the extra rows.
- The heading style (dim, upper case, as the sketch).
