# Next/previous tab through every tab and project

This document covers ctrl+shift+n/p walking every tab in every project, with project rows and "‹ Back to top level" as stops of their own, plus the clicks, numbers and selected-row look that go with it. It picks up the older Builder session's design (d130, d131, d137 to d140, d148, d149, d152) with A's answers of 11 Dec.

## The walk, worked through

The window's tabs, as the left list shows them:

```
Top level                 Inside InOut            Inside AB-616
1 harness                 ‹ Back to top level     ‹ Back to top level
▸ InOut                   1 Forum                 1 Forum
▸ AB-616                  2 main                  2 main
scratch                   3 1A1
notes
```

ctrl+shift+n from the harness, one press per line:

| Press | Stop | What the window does |
| --- | --- | --- |
| (start) | harness | top level, on the harness |
| 1 | InOut row | moves into InOut, onto its forum |
| 2 | InOut main | |
| 3 | InOut 1A1 | |
| 4 | Back (leaving InOut) | moves out to the top level, Home opens with InOut highlighted |
| 5 | AB-616 row | moves into AB-616, onto its forum |
| 6 | AB-616 main | |
| 7 | Back (leaving AB-616) | top level, Home opens with AB-616 highlighted |
| 8 | scratch | Home closes, onto scratch |
| 9 | notes | |
| 10 | harness | round to the start |

ctrl+shift+p walks exactly the same list backwards, so it's always the reverse of ctrl+shift+n. From the AB-616 forum, ctrl+shift+p lands on Back, which is the row you can see above the forum.

The rules behind the table:

- The order is the left list's order at the top level, with each project's row followed by that project's tabs in their left-list order (forum, main agent, its sessions, then the rest), then a Back stop.
- A project row is the same stop as the project's first tab (its forum, or whatever the server lands on today when there's no forum), as A asked: "landing on a project row goes into that project (its forum)". So the forum isn't visited twice.
- Back is a stop after each project's last tab: the window goes out to the top level and Home opens with that project's row highlighted. It isn't the harness, so the harness is only visited once per loop (A on d131).
- The one place the walk and the list don't line up exactly: from InOut's forum, ctrl+shift+p goes to the harness (what's before InOut), not a Back stop. You still end up at the top level. Putting a Back before every project as well would add a stop between the harness and InOut going forwards, where the list shows nothing.
- Archived projects have no row and aren't walked. A project with no tabs is still a stop (the window moves into it, as switching project does today), followed by its Back.
- The harness dropped down over a tab goes away first, as today. The floating space keeps its own next/previous.

## In the tab bar

ctrl+shift+n/p do the same walk while the tab bar has the keyboard (today they're swallowed there). The bar stays open and its highlight follows where the walk lands. At a Back stop the bar shows the top level with the project you left highlighted, rather than Home opening. If you were browsing another project in the bar, the walk starts from the window's tab, not the browsed list. j/k and the arrows still only move the highlight, and Enter on a project row still only shows its tabs (the peek, d138).

## Clicks

- Left list (d138): clicking a project row goes into it, onto its forum. Clicking "Back to top level" goes out to the top level the same way as the walk's Back stop (Home with that project highlighted, or the bar's highlight when the tab bar has the keyboard). d138 said onto the harness; this keeps the click and the walk the same.
- Home (d139): one click on a tab row goes to it, on a project row goes into it, on the top-level row goes out to the top level. Clicking the fold arrow folds or unfolds. Dragging a tab onto a project still moves it (press and release on the same row is a click). The wheel scrolls the tree.

## Numbers (d137, d152)

- At the top level, project rows get numbers in the left list: 1 harness, 2 InOut, 3 AB-616, 4 scratch, 5 notes. Pressing 2 goes into InOut, onto its forum. Inside a project nothing changes (Back has no number, 1 Forum, 2 main...).
- Home shows the same numbers on project rows and top-level tab rows, and 1 to 9 on Home go there, as they do in the tab bar. Tabs inside a project have no number on Home.
- list_tabs and whoami give each tab the number it has in its own list on screen, with its project's name beside it (1A1 is "3, InOut"). The one-long-list number goes. One function works out the numbering for the left list, Home, number keys and the tools, and a test checks the screen and list_tabs agree.

## Selected row (d148, d149)

The selected row gets a lighter slate background, #363a52 instead of #1f2030, and a white ▶ in front of the number. The bold name follows the highlight in the tab bar. Home uses the same look, so purple only ever means a tab flagged "stuck on you". Dark only: InOut has one dark theme, and Home's highlight should still read on a light terminal background.

## Approaches

| Approach | What it means | Why / why not |
| --- | --- | --- |
| The window walks (picked) | The window works out the walk from the tabs and projects it already has, and asks the server to go to a tab or switch project | The window already does this inside a project (sections), and Back opens Home, which only the window knows about |
| The server walks | Extend the server's next/previous across projects | The server doesn't know the bar's sectioned order or Home, so Back and the order would need new protocol |
| Back before and after every project | An extra Back stop before each project as well | Adds a stop between the harness and InOut going forwards that the list doesn't show |

This is one branch, one session (d140), each part its own tested commit: numbering in one place, the walk, the tab bar keys, left-list clicks, Home clicks and numbers, the selected look.

## Alongside Home by repo

The Home by repo work (branch home-by-repo) keeps `project` and `tab` row kinds in both views, so numbers and clicks here apply to its rows too. A project shown under two repos shows its number both times. Whichever branch merges second takes the other's Home changes.

## Left to the builder

- Where the shared numbering lives so the server and the window both use it.
- Whether the server's own next/previous and go-to-number stay for anything else that sends them.

## Addendum (11 Dec): Back only in the tab bar

A, after using it: "when you go there it just shows the home page which I don't like as it mucks up switching in a project. Also, the homepage should be ctrl+n/p navigatable in there, too". This replaces "The walk, worked through" and "In the tab bar" above. Numbers, clicks, list_tabs numbering and the selected look stay as they are.

Outside the tab bar and Home, ctrl+shift+n/p go round the list the window is in, wrapping at the ends, with no Back stop and no Home:

| Where the window is | ctrl+shift+n from the last row | What a stop does |
| --- | --- | --- |
| Inside InOut (Forum, main, 1A1) | 1A1 → Forum | goes to the tab |
| Top level (harness, InOut, AB-616, scratch, notes) | notes → harness | a tab row goes to it; a project row goes into the project onto its forum, and from there ctrl+shift+n/p stay in InOut |

The order is the list's numbered rows (barorder.Rows), so it matches the numbers. A project with no tabs has nothing to go round, so they do nothing there. barorder.Walk and its Stop go.

In the tab bar, ctrl+shift+n/p move the highlight the same as ctrl+n/p, j/k and the arrows, stopping on "Back to top level" and the project rows; the window doesn't move until Enter. Enter on Back does what clicking it does (out to the top level, the bar's highlight on the project you left). Enter on a project row still shows its tabs (the peek).

On Home, ctrl+n/p and ctrl+shift+n/p move the highlight down and up like j/k. ctrl+n/p already did; ctrl+shift+n/p used to walk out of Home.

Clicking Back with the tab bar closed still opens Home on the project you left, as before. That's a click on Back, not switching tabs.
