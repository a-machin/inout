# 7W: the right thing on screen

What the window shows always matches what's really open, after any order of clicks, gotos and plugin calls. This covers eleven reported cases. Each was tried on c8d21ad first, in a test. The choices below are Claude's calls, and the user can overrule any of them.

## What was found

| Case | On c8d21ad | What we do |
|---|---|---|
| A plugin's popover opened while search previews another session | Never shows | Fix 1 |
| ctrl+t with Everything picked, after an empty project | Already fixed by ae51aed. One case left: no tab open anywhere, not even the main harness | Leave it, and keep the test for the fixed part |
| A goto to the tab the user is on, under a float | Float stays, server thinks it has gone | Fix 2 |
| Picks and gotos within milliseconds leave "Nothing open" | Happens, when a float is opened on the way back from an empty project | Fix 3 |
| The notifications list names a float shell's owner | Already fixed by 2018b54 and 87af91a | Keep a test |
| A new window lands on the owner of a float shell | Didn't happen in ten variants | Keep a test |
| The notifications list opens the main harness as a tab | Already fixed by 87af91a. If the harness is already in the main area it opens again as a float over itself | Fix 4 |
| The pins list over a harness shows the session behind | The list no longer opens there at all, and text pinned there goes to the session behind | Fix 5 |
| A second dropped connection closes a waiting panel | Happens | Fix 6 |
| An exited project harness can't be restarted from its row | Happens. After /exit, tab history brings back a plain shell too | Fix 7 |
| Plugins see tab number 0 for harnesses | True, and right: the window shows no number on those rows, bar the main harness's 1 in column 1 | Fix 8, the docs and two places that print it |
| An old notification for a closed harness shows its tab name | Happens | Fix 9 |

## How each should behave

1. **Popover during a search.** The user presses `/`, types, and the preview shows another session. A plugin opens its popover for the session the user came from. Nothing shows over the search, and the popover opens once the user is back on that session. If the user goes to another session instead, it doesn't open, then or when they next visit. One asked for before the screen has left that session follows the older rule: it waits, and opens when the user is next there. A program in the tab that asks (`space-open`) gets the same, not an error. The window tells the server which tab the search came from, as the server can't tell a preview from a real move.
2. **Goto to the tab under a float.** The float closes, as it does for a goto to any other tab. One the user is typing in stays up, by the same rule as every other goto (`staysUp`). Either way the server and the window agree on what's in front.
3. **Nothing open.** When the server's list says the window is in the project of the tab the user went back to, the window is on that tab, whatever older list came first.
   **The user's last move stands.** Added after random orderings of picks, gotos and floats turned it up. The window numbers each move the user makes, and the server says which it had taken when it says where the window is. The window passes over a place named before its last move, so a goto already on its way no longer undoes a pick. A goto that comes after the pick still moves the window. A side that gives no numbers works as before.
4. **Main harness from the notifications list.** If it's already in the main area the list only closes and the keys go to it. Otherwise it opens in the global float, as from the toast. Its row in the Everything list still opens it in the main area (design guideline 1).
5. **Pins over a harness.** The pins are the harness's, for the list, copy mode's `p`, a mouse copy and "Pin copied text". A shell in a float has no pins, as the README says.
6. **Panels over two reconnects.** A panel that was up before the first drop stays and asks again after each one. One still waiting for its first tab closes, as now. So does one under the palette at the second drop, as only the float in front is asked for again.
7. **Restarting a project's harness.** Enter or a click on its row, `ctrl+shift+s` and prefix `S` start it again in its last conversation. With none to go back to, it starts fresh in the role and folder it had, or a standing project's if it never had one. After /exit it resumes once the tab-recovery branch is in, and starts fresh until then. If its conversation is open in another tab, the bar says which and nothing starts. The key does the same from the project float. Asking twice starts one. Moving past the row with j/k starts nothing. An archived project's isn't started: restore the project first.
8. **Number 0.** Stays, and the docs say what it means: the window shows no number for that tab. Tally and the notes' Ask prompt leave it out.
9. **Closed harness in the notifications.** Entries say "Main harness" or "Project harness", as the live rows do, and still say so once it has closed. Entries already stored keep their name, and drop off the list at midnight.

## Approaches considered

- **1:** letting the window decide on every `space/open` needs no new field, but sends windows spaces for tabs they aren't on, which `TestSpaceOpenMethod` rules out, and doesn't help `space-open`.
- **2:** closing the float whenever the server names the window's own tab breaks shells ending in a float, as the server names the same tab then.
- **3:** a wider guard on the empty show breaks two tests of moving to an empty project.
- **7:** having the window reopen from tab history needs the project and key on every closed tab it's sent, and doesn't cover a harness with no entry.
- **8:** numbering harnesses would give plugins numbers the screen doesn't show, or two tabs numbered 1.
- **9:** guessing from the old name in the window is wrong for a renamed tab.

## Not in this work

The strip and dock, `restore.go`, `closed.go`, `notify.go`, `internal/work`, and how column 2 draws its rows.
