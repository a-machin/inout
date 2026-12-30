# 3K Notes, forum and board in a split

This document outlines how the user puts a project's notes, forum or board beside a session, whether or not it's open yet. The user tried it on 24 December: "oh notes, forum, board don't do this?" Taking a pane out with the mouse is the other half of 3K and has its own spec.

## What was wrong

A session is always an open tab. Notes, a forum and a board have a row in column 2 from the start, but no tab until somebody first opens them, and all three ways into a split wanted a tab.

| Row | Drag onto the panel | `ctrl+b` `s` | `ctrl+b` `-`, coming from it |
|---|---|---|---|
| Notes, Forum, Board, open | worked | worked | added an older session instead |
| Notes, Forum, Board, not open | did nothing | not listed | can't be: it's open if the user was in it |
| Project harness, repo's main agent, running | worked | worked | worked |
| The same, stopped | did nothing | not listed | can't be |
| Main harness, in Projects | opened it | worked | worked |
| A session, in a project or in Everything's lists | worked | worked | worked |
| A tab a plugin opened, such as an Ask | worked, it's a session's row | worked | worked |
| Overview and Catch me up, in Everything's lists | opened the page | not listed | can't be, it's no tab |
| Global float and a float's shells | opened the float | not listed | can't be |
| "No main agent, add one" | started one | not listed | can't be |
| Decisions, notifications, a plugin's own page | no row in column 2: they're tabs of the global float | not listed | can't be |
| Changes | no row: it's a page opened by key | not listed | can't be |
| A project or a heading, in Projects | goes to it, as a click does | not listed | can't be |

## What it does now

- **Dragging** Notes, Forum or Board works whether or not it's open. One that isn't is opened straight into the pane.
- **Dragging the Main harness** from Projects works while it's running.
- **`ctrl+b` `s`** lists the notes, forum and board of the project column 2 is on, open or not, once each.
- **`ctrl+b` `-`** goes by the tab the user was really last in, of any kind. `ctrl+b` `tab` stays as it is, going between sessions.
- **A row that can't be a pane** says why while it's dragged, and letting go does nothing. Example: "Overview is a page, so it can't be a pane".

## Options for one that isn't open

| Option | For | Against |
|---|---|---|
| Go to it, then split | Uses what's there | The panel changes twice and the user loses their place, which the brief rules out |
| As a new shell (`newBeside`) | Its waiting is already written | A new shell takes the keys and keeps what's typed for it. A dragged tab doesn't |
| **Ask for it in the background, then add it as a drag of an open tab would** | The panel changes once, and the keys never move | A small wait of its own |

Picked the third. The server already opens these without moving the window, for the project float, and says which tab it is once it's listed. So nothing in the server changes.

## My calls

- **The keys stay where they are.** That's what dragging and `s` do for an open tab, and it shouldn't depend on whether somebody had opened the forum before.
- **The bottom bar says "Opening Forum · shop"** until it's there, which is usually too quick to see.
- **No room** is checked before asking, so nothing is opened for nothing, and again when it comes. If the room has gone by then, or the session it was for has closed, the tab is left open without a pane and the bar says why. It never takes the panel.
- **Too long** is ten seconds, as for any tab. Then the bar says "The forum didn't open", and a late answer does nothing.
- **With no project in view** the top level has notes only, so only those are listed and dragged.
- **A Board row can be dragged.** Column 2 has one in every project: under REPO, or under PROJECT for a project in no repo.
- **A stopped harness isn't started by a drag.** That starts a Claude, which only enter or a click on its row does (guideline 21). The drag says it isn't running.
- **`-` after InOut's window has been reopened** goes by the saved list of sessions, as only those are kept.
- **Projects and headings** keep working on the press. They aren't tabs and don't look like one.
- **The list keeps the project it opened with.** If the project in view changes while it's up, a highlighted Forum stays the first project's.
- **A press on Overview, Catch me up, a harness or Global float acts as the button comes up,** as on any other row that can be dragged.
- **A repo's projects share one board.** It's listed once, as the board of the project in view, and becomes that project's when it's added, as it does when the user goes to it.
- **If the server restarts before it answers,** the bar says the page didn't open, and trying again works.
- **A forum in a pane counts as seen,** as one in the project float does, so its row doesn't say "3 new" beside the posts themselves. That's so wherever the keys are.
