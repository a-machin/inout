# 5U: decisions and notifications in the global float

This document outlines how decisions and notifications become permanent tabs in the global float. It builds on 4Q's two floats (`floatscope.go`) and 4R's keys and bottom bar.

**What A asked for** (16 Dec, points 4 and 15): "notifications popup was good, but when I opened it I couldn't press esc to get back out", and "The global one will have the main harness as a permentant tab, along with decisions and notifications [...] along with easy key bindings to get there".

**Done when** A can open each with its key, move down it, act on a row and leave with esc, with the keyboard alone and with the mouse alone.

## What A gets

```
╭ Global › Decisions ────────────────────────────────────────────────╮
│ 1 ✳ Main harness    ^space │ Waiting 5   Big picture   Dashboard    │
│ 2 ◔ Notifications · 3  ^bN │ 1B1 Expired sign-in · redirect or not  │
│ 3 ◆ Decisions · 5     ^⇧d  │ > d12  Where the config file lives     │
│                            │   d14  Keep the old route              │
╰────────────────────────────────────────────────────────────────────╯
 ⏎ open  s send  o go to tab  g big picture  esc close
```

| | Opens it | In it | Leaves |
|---|---|---|---|
| Notifications | prefix `N`, the bell row | j/k, arrows, pgup/pgdn, home/end, enter or a click goes to the row | esc, prefix `N`, `ctrl+\|` |
| Decisions | `ctrl+shift+d`, prefix `D`, the ◆ row, the Session block and the record | the plugin's own keys | esc, its keys, `ctrl+\|` |

## Approaches

1. **A space of a new kind, `tab`, in the manifest (chosen).** The plugin's program runs once, in a server tab that belongs to no session, and InOut draws the frame, the title and the tab's row. Another plugin gets the same from three lines of manifest.
2. **The window draws the decisions itself from data the plugin sends.** Looks the same as the rest of InOut, but InOut would then own the answering flow, and no other plugin could use it.
3. **Put today's popover inside the float, one per session.** Least work, but it'd be a different tab for each session, so a half-typed answer is only there from the session A typed it in. A permanent tab is one thing (guideline 4).

## Manifest

```toml
[[spaces]]
id = "decisions.overlay"
title = "Decisions"
icon = "◆"
kind = "tab"
scope = "global"     # or "project"
command = ["bin/decisions", "tab"]
```

- `scope` is required with `kind = "tab"` and refused without it. `width` and `height` are refused, as the float decides. `icon` is one symbol, as for a plain space.
- The tab's key is that of the command that opens the space.
- An InOut from before this refuses a manifest with `kind = "tab"`. The decisions plugin already needs the new InOut for `group = "Global"`, so nothing changes about the order: InOut first, then the plugin.

## The tab on the server

- One tab per space for a global one, and one per space and project for a project one. It starts the first time A opens it, and runs on when the float closes. That's what keeps a half-typed answer.
- Its record has `Space` set, no `FloatOf`, and `ProjectID` for a project one. `InBar()` says no to it, so it's never a session: not in column 2, not in `list_tabs`, not in the tab events.
- Its program gets `INOUT_SPACE_ID`, `INOUT_SPACE_SCOPE`, `INOUT_SPACE_DIR` (the project's folder, or the plugin's for a global one) and, for a project one, `INOUT_SPACE_PROJECT`. It doesn't get `INOUT_SPACE_OWNER`.
- It closes when the plugin goes, stops declaring it, or its project is archived or removed. A space of the same id left running as the other kind (a popover from before the update) closes too.
- If its program ends while A is on it, it starts again once. Ending again within 10 seconds closes the float, and the bottom bar says so.
- `space/open`, `space/close` and `space/hide` refuse it: they're about a session's space. A program leaves by `esc-unused`.

## The tab in the window

- A plugin's tabs come after InOut's own permanent ones, in the order of the plugin list, so InOut's numbers are the same with or without plugins: 1 Main harness, 2 Notifications, 3 Decisions.
- Every way to open the space goes to it: its command's key, the ◆ row, the palette, the Session block, the record, and the forum's "open d12". A press of its key on it closes the float.
- The bottom bar shows what the program says with 4R's `tab-hints` call.
- The row says how many wait: the number in the plugin's top bar text for Decisions (`◆5`), and the unread ones for Notifications. The mark is purple while decisions wait.

## Which session A was on

InOut tells the plugin each time one of its tabs comes into view: `space/shown {space, window, tab}`, where `tab` is the session under the float. `window/focus` isn't enough, as it's only sent when a window changes tab. Going back to another window, or the plugin starting again, sends nothing, and it can come after the program has already drawn. A plugin that starts while its tab shows is told too.

The plugin's process passes that on in its next snapshot with a mark that's new for each showing, and the program places itself once for each mark.

- **From the same session as last time:** everything is as A left it: view, row, open decision, half-typed answer.
- **From another session:** it's on the answering list, on that session's first decision. With none there, it's on the first row. A half-typed answer on another decision is kept, and that row says "draft".
- `space/shown` can arrive just after the program hears it's in view. If A has pressed a key by then, nothing moves.

## The three views

One program with three views: **Waiting** (what the overlay was), **Big picture** and **Dashboard**. The first line names all three with the current one bold. `g` goes to the next, round to the first, and a click on a name goes there. `decisions.board` and `decisions.dashboard` go as commands and spaces, and prefix `D` opens the tab like `ctrl+shift+d`.

## Esc

- In a text box, esc stops typing. The text stays and opening the box again has it. A condition shows under its option and goes with the answer. This is what the forum's and the board's boxes do.
- Anywhere else, the program has no use for esc, so it calls `esc-unused` and the float closes. An open decision is still open on return. `b` is back to the list, as today.
- So from a half-typed answer it's esc twice.
- ctrl+c no longer ends the program, as that would lose what's typed.

## Notifications

The list is a `FloatPage` drawn by the window. Rows, reading and `goToNote` are today's. New: a row that's selected, which follows its entry as new ones arrive above it. Nothing inside it repeats a key. The overlay in the corner goes, with its code. Toasts don't show while the list does, as today, and never take the keys.

Going to a row closes the float unless what it's about is in it: a main harness row changes tab. A closed session says so and the list stays.

## The plugin A has today

Its manifest has a popover and no tab. It works as it does now: `ctrl+shift+d` and the ◆ row open the popover over the session, prefix `D` the panel. There's no Decisions tab until A updates the plugin. With no plugin there's no tab either, and no ◆ row.

## Not in scope

- Saving half-typed answers to disk. They're lost if the program ends or the Mac restarts, as today.
- Several plugins' tabs being reordered by A.
