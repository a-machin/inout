# Projects in the tab list

This document outlines how the tab bar shows projects as rows you can move into and back out of, the way you'd move through folders.

## Why

At the top level the bar only shows top-level tabs today. Getting into a project means the picker (prefix then `o`) or the home page, and both move you onto the project's first tab straight away. A wants to step into a project from the bar, look round, and step back out, without the window jumping about.

## What A sees

At the top level, project rows sit straight after the harness and before loose tabs, in the order the projects were made (d77):

```
Top level
1 harness
▸ InOut         9 tabs  ● 2
▸ SD-616        2 tabs
2 zsh ~/inout
3 claude control-plane
```

- A project row shows its name, how many tabs it has, and how many wait on A, counting both "needs you" (orange) and purple (flagged). If any tab inside is purple, the row takes the purple background (d78).
- Project rows have no number. 1 to 9 still go to tabs (d80).
- Archived projects don't get a row.

Inside a project the first row is "Back to top level", above the project's heading and tabs:

```
‹ Back to top level
InOut
1 Forum
2 Builder
...
```

Projects aren't nested, so the level above is always the top level.

## How moving in and out works

Moving in and out only changes the list while the tab bar is open (d76):

- Enter (or a click) on a project row shows that project's tabs. The screen stays on the tab you were on.
- Enter on "Back to top level" shows the top level again.
- Enter on a tab goes to it, as today. Going to a tab in another project switches the window into that project, which the server already does.
- Leaving the tab bar without picking a tab puts the list back on the project of the tab you're on.
- Next/previous tab keeps meaning the window's real project the whole time. While browsing, a number key goes to the tab showing that number in the list, since that's the number A can see.
- `j`/`k` move through every row, project rows and the Back row included.

## Things that move the list, and things that don't

- `goto_tab` and "go to what needs me" move the list into the tab's project, as they do today.
- A tab turning purple doesn't move the list. Its project's row lights up instead (d79).
- A tab whose parent is in another project shows in its own project's tree, as now (d80).

## Waiting count

The picker and the home page switch to the same count as the strip and the project row: needs you or purple. Today they count only needs you, so the same project can show different numbers in different places (d78).

## Rail mode

Each project is one symbol in the rail, with a purple or orange mark when something inside waits on A. The Back row is a single `‹`.

## Approaches

| Approach | What it means | Why / why not |
| --- | --- | --- |
| Bar rows as their own list (picked) | The bar draws from a list of rows, each a tab, a project or the Back row. Tab rows still point at the tab. | Number, drag, fold and the tab popup keep working on tabs only, and project rows can't be mistaken for one. More change in `bartree.go`, `mouse.go` and `keypress.go` up front. |
| Project rows as pretend tabs | Add fake tabs for each project into the bar's tab list. | Less code at first, but everything that counts tabs (numbers, the server's next/previous, drag and drop, close) would have to learn to skip them. Easy to get a number or a close wrong. |
| Switch the window's project on the server | Reuse the picker's switch. | Ruled out by d76: it moves you off your tab just to look. |

My call: the first. The browsing is held in the window only (`browse` beside `project` on the model). The server doesn't learn about it.

## Not in this work

- The "Project" and "Sessions" sections at the top of a project's list, and the new keybindings for the harness and decisions. Separate work in another session. It sits on top of this, so the Back row stays first above both sections.
- Nested projects.

## Open Questions

None at the moment.
