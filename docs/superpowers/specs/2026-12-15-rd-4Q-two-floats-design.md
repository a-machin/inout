# 4Q Two floats

This document outlines the two floats that replace the harness float, the floating space and the notes float: one for the project A is in, one for everything global. It follows A's feedback of 16 Dec (numbers 8, 9, 10, 11, 14 and 15), `docs/design-guidelines.md`, and forum posts p311, p313, p314, p316 and p317.

## Why

A found the harness float "feels like a full screen app", wanted the floating space to "display more like the harness float, not take over the main area", and wanted one float for the project and one for everything global, each with its tabs down the side. Done means `ctrl+\` and `ctrl+|` swap between the two in a real run, with the app visible on all four sides.

Not in scope: the Decisions and Notifications tabs (5U), going to a project's harness, forum, board or notes in the main area (4R's `GoToFixed`), the prefix menu and help layout (4R).

## Approaches

1. **One float type with a list of tabs (chosen).** A `scopeFloat` replaces `harnessFloat`, `floatSpace` and the notes kind of `spaceFloat`. A tab is either a server tab or a page the window draws.
2. Keep the three float types and draw a shared tab column round them. Less to change at first, but every rule (typing held, refusals, size, what closes) stays written three times, and swapping tabs would close one float and open another.
3. Draw the float as a server program. Rejected: Notifications is drawn by the window, and the forum would need a second copy.

## What A sees

```
 ╭─ Cloud Console › Forum ──────────────────────────────────────────────────╮
 │ 1 ✳ Project harness  ^⇧s │                                               │
 │ 2 ✎ Notes            ^⇧e │   the tab                                     │
 │ 3 # Forum            ^bf │                                               │
 │ 4 ▦ Board            ^bB │                                               │
 │                          │                                               │
 │ SHELLS                   │                                               │
 │ 5 ⌗ zsh                  │                                               │
 │ 6 ⌗ npm run dev          │                                               │
 │ 7 📌 TypeError: cannot…  │                                               │
 │ + New shell              │                                               │
 ╰──────────────────────────────────────────────────────────────────────────╯
```

The global float is the same with the title `Global › Main harness` and one permanent tab, `1 ✳ Main harness  ^space`.

- **Frame.** One function, `FloatFrame(window) Rect`, gives the frame, and everything inside is worked out from it. The margin is 8% of the window on each side, so 200x50 gives 168x42. Below 120 columns the side margin shrinks evenly to 2 columns at 80. The top and bottom margin is never under 1 row.
- **What's under is dimmed**, for both floats. That also makes the same tab showing behind the float acceptable: it's drawn at the float's size and cropped, but reads as background. Checked by a capture.
- **Tab column.** 28 columns wide. When that would leave the tab itself under 70 columns, the column is 5 wide and shows only each tab's number and mark; the title then names the tab and gives its key.
- **The tab showing** is bold on the selected background. A tab whose Claude needs A shows ● or ✦ in purple in place of its mark.
- **Too many tabs for the height:** the column scrolls so the one showing is in view, and `+ New shell` stays on the last row.
- **No other hints in or on the float.** New shell, close, next and previous, and the float's own key go in the bottom bar.

## Opening, closing and moving

| What A does | What happens |
|---|---|
| `ctrl+\`, prefix `\` | Opens the project float on its last tab. Closes it if it's open. Swaps to it if the global one is open. At Top level it acts on the global float |
| `ctrl+shift+\`, `ctrl+\|`, `ctrl+shift+\|`, prefix `\|` | The same for the global float |
| `ctrl+space`, prefix `space` | Opens the global float on Main harness, changes to that tab, or closes the float if it's showing |
| A project key with the project float open | Changes to that tab, or closes the float if it's showing. Otherwise the key is 4R's |
| `ctrl+shift+n/p` | Next and previous tab, in the order drawn, going round |
| Prefix `1`-`9` | That tab |
| `ctrl+t`, prefix `t`, click on `+ New shell` | A new shell in this float |
| Prefix `x` on a shell | Closes it, asking first when something runs in it |
| Prefix `x` on a permanent tab | Closes the float. The tab stays |
| Click on a tab | Shows it |
| Click outside | Closes the float, and the click counts where it landed |
| Wheel over the column | Scrolls it when it's longer than the float |
| `ctrl+shift+h` | Closes the float and goes to column 2, from any tab |

**The last tab** is remembered for each project and for the global float while the window runs. The first time, it's the harness.

**esc.** In a harness or a shell it goes to the program, and esc twice no longer closes the harness. In Notes it closes the float. In the forum and the board it goes to the program, which calls `esc-unused` when it has no text box or filter to leave, and that closes the float. If A has pressed anything since that esc, the float stays. A window-drawn page says itself whether it used esc.

**A project with no harness** shows "Cloud Console has no harness." in that tab. Keys there go nowhere. The main harness is never shown in its place. Opening a project's harness from anywhere else goes to the project (4R's `GoToFixed`).

**An archived project** has no float. The bottom bar says it's archived.

**When the window is too small** for a frame of 22x5 inside, the bottom bar says so and nothing opens, as now.

**When the window moves under an open float** the 1F rules stand: A's own moves close it; a move by an agent leaves it up if A typed in it within the last 5 seconds. A project float left up that way keeps showing its own project's tabs until it's closed.

## Shells

A shell in a float belongs to the float, not to a tab. The saved record gains `floatShell: true`; its `projectId` is the project, or empty for a global one. `floatOf` is empty.

- A project's shells survive any session or the main agent ending. Global ones survive the main harness ending.
- A new project shell starts in the project's folder. A new global shell starts in the open tab's folder, as today.
- A restart of InOut keeps them running, as today. If a shell's program was lost, it's started again when reopening tabs is on.
- **Archiving a project closes its shells**, as it closes its sessions. The question names each shell with something running in it, beside the Claudes it names today. Restoring a project doesn't bring them back, as with sessions.
- **Shells from before this change** are converted as the server starts: one owned by the main harness becomes global, one owned by a session becomes its project's.
- News from a shell (needs you, finished) is its own, as 1G made it. `inout goto` on one opens its float on it. From another project the window goes to the shell's project first, on the session last open there, and opens the float once it has arrived.
- That waits while A is typing, by the same 5 second rule as a plugin's float, so an agent's `goto` can't take the rest of a sentence.
- **Plugins see what they see today.** They're never told of a shell itself. What its Claude does is told as a stand-in tab: the project's main agent, or the main harness for a global shell. With no stand-in, nothing is told.
- A Claude in a shell gets no forum posts handed to it, as today.

**Pins** stay as they are: a tab owned by the session it was pinned in, closing with it. One shows after the shells in the float of that session's project, or in the global float for a Top level session.

## Notes

Notes are a tab of kind `notes`, one per project and one for the top level, pinned after the forum and board. It runs the same editor (`inout builtin notes notebook`) on the same files, so nothing on disk changes.

- The editor never moves with a session now, so a session's move no longer ends it.
- A closing editor is waited for before another opens, so two never write one file. Keys typed before the tab is there are held for it, and kept if A closes the float first.
- If the editor ends while it's showing, it's asked for again, once in 10 seconds at most. After that the float closes and says why.
- Archiving a project ends its editor, which saves first.
- **A notes editor running from before this change** is converted in place as the server starts, so half-typed text isn't interrupted. If a project has two, the first in tab order is kept; the other is reattached as it was and then asked to end, which saves it.
- **Going back to the build before this one:** shells show as ordinary sessions. The notes tab shows as a session too, and the record keeps `space: "notes/notes.project"` so the older build doesn't start a second editor on the same file. Its notes key says the notes are still closing until A closes that tab. Nothing written is lost.
- The editor's footer says only what state it's in (`saved`, `saving`, or what went wrong). Its keys go in the bottom bar.
- The `notes.project` space leaves the notes plugin's manifest. A `space-open` for it opens the notes tab.
- Top level notes aren't in a float. They're a row under Top level (p316).

## Server messages

`TypeForum` and `TypeBoard` gain `Stay`, and `TypeNotes` is new with the same shape. With `Stay` the server opens the tab if there's none and answers with its id, and the window doesn't move. Showing the forum in the float counts as having seen it, as going to it does.

A tab shown in a float no longer moves the window to that tab's project, and isn't saved as the tab the project was last on.

## Plugins

- A plugin's popover keeps its own size.
- A plain space and a panel open in the one frame at the one size, dimmed, with no tab column, and no key hint on the border. `FloatLarge`, `FloatHarness` and the list of large panels go.
- Opening any of these closes the open float, as now.
- Nothing in the plugin protocol changes.

## Calls made without A

Recorded in the decisions pane: pins in the project's float, project keys changing tab while the project float is open, how plugin windows fit, and esc in each tab. Also settled here: archiving closes a project's shells; the last tab isn't kept across a restart of the window; both floats dim what's under them.

## Open questions

- A new project shell starts in the project's InOut folder, where its briefs and forum live, as decided. A may well expect the repo instead. It goes in the hand-back for A to say.
