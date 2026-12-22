# 3J: clean-up and main's newer work

This document says what the clean-up session changes before the screens are checked: main's newer work comes in, the old layout's code goes, small leftovers are fixed and the README describes the new layout.

## Main's newer work

main is merged (the links built-in, and agents typing a command into a shell tab). The links list works over the new layout as it is: it drops from the terminal area's top centre, and a file opens in its own float. The prefix popup gains a line for `l links`, which S14 doesn't have because the plugin is newer. Help lists it under PLUGIN KEYS and the palette under ACTIONS.

## The old layout's code

The tab bar, top bar, Home page and old rail can't be reached. Four modes belong to them: `modeTabBar`, `modeHome`, `modeFound` and `modeCommand`. Nothing enters any of the four except another of them. They go, with everything only they call. Helpers the new layout uses move to the file that uses them most.

What a person could do in the old layout and can't now:

| Was | Now |
|---|---|
| A session's review, blocked or parked label on its tab bar row (`tab.label`) | In the Session block's state line |
| `f` in the tab bar: files the tab offered earlier | Gone. The server keeps the files |
| `ctrl+o` on Home: open a session's pull request | The Session block's links |
| `bar x` plugin keys | Accepted in a manifest or in settings, and ignored |
| `tabBarWidth`, `topBar` settings | Not read. A saved file that has them still loads, and saving keeps them |

Kept on purpose:

- `panels.dock` and `panels.width` in a manifest, accepted and unused.
- `internal/builtin/notes/edit.go`. A notes tab saved by today's InOut starts again from its saved command, which is `edit`.
- The server's record of offered files, and tab group names, which MCP and the CLI use.

## Tests

Tests skipped with `offScreen` only cover surfaces that have gone, so they go with them. Before one is deleted, what it protects is checked: if the new layout still has that behaviour and nothing else tests it, the test is rewritten for the new layout instead.

## Leftovers

Each of the brief's leftovers is fixed or listed in `evidence/3J/README.md` with what A would see.
