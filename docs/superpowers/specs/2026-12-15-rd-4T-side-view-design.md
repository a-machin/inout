# 4T side view: design

This outlines how an agent opens something beside its own session for A to look at. It answers point 12 of A's first try: "agents should have tools to open a side-by-side view, which can display whatever they choose - for instance, they might use this to display a flowchart or a project overview. The user can switch to it and close it with 'x' and then it confirms to close it."

A is away, so the calls here are Claude's, recorded in the decisions pane for A to overrule.

## What A sees

At 200 columns, the main area is 131 wide. The session keeps 80 columns inside its border and the view gets the rest:

```
╭ inout › Redesign › 4T1 Side view ── keys go to the program ╮╭ ◫ How sign-in works ─ from the agent, 14:02 ╮
│ > draw me how sign-in works                                ││ ## Sign-in                                  │
│ ● I've put a flowchart beside this.                        ││ ┌─────────┐    ┌─────────┐                  │
│                                                            ││ │ browser │───▶│ console │                  │
╰────────────────────────────────────────────────────────────╯╰─────────────────────────────────────────────╯
```

With no room for both, the session stays as it is and its title shows `◫ How sign-in works` with the prefix key. The view takes turns with the session when A asks for it.

## Goals

- One tool call opens it, replaces it or closes it.
- It never takes the keys, moves A, covers the session by itself, or ends a selection or scrollback A is in.
- A can reach it, read all of it, make it bigger and close it with the keyboard alone or the mouse alone.
- It's still there after InOut restarts.

Not in this: a program A types into, live updates, Mermaid or images, editing the view, side views in a float, two terminals side by side.

## Approaches

1. **The window draws it from text the server holds.** Chosen. Keys can't go astray because there's no program to take them, badly formed input is cleaned in one place, and a restart only has to read a file. It means drawing markdown ourselves.
2. **A second tab in a PTY running `inout view`.** The forum and board work this way. It would give commands a live screen, but a tab brings sizes for each window, a place in the lists, and a program that can take A's keys.
3. **A plugin panel.** These are floats now, so it would cover the session.

## The view

- **One per session.** A call replaces what's there. An agent with a plan and a diagram puts both in one markdown text under two headings, and A scrolls. Tabs would need their own keys and their own `x`, for something a heading does.
- The same title keeps A's place in the text, as it's a refresh. A new title starts at the top.
- **It's a snapshot.** A file or a command's output is read when the tool is called, and the title shows when. The agent calls again to refresh it.
- Content is text, a file or a command, exactly one of them.
  - A command runs in `inout mcp`, in the agent's folder, with no input and no terminal, for at most 30 seconds. Its process group is stopped at the limit. Standard output and error are shown together, with the exit code on the last line when it isn't 0.
  - `format` is `markdown` or `text`. Text given directly and `.md` files default to markdown, everything else to text.
- At most 256 KB. Longer text is refused with the limit in the message. A longer file or output is cut there, and the last line says so. A file with a NUL byte in its first 8 KB is refused as not text.
- The text is cleaned by the server whoever sent it: bad UTF-8 replaced, escape sequences, control and bidi characters dropped, tabs as 4 spaces, line endings as `\n`, indentation kept. The title is cleaned to one line of at most 80 characters, and an empty one is refused.
- No colours from the agent, as InOut's own colours mean things (purple is A).

## Drawing

- Markdown: headings, paragraphs, nested and numbered lists, task boxes, quotes, rules, code, tables, bold, italic, inline code, and links as their text with the address after. Parsed with `github.com/yuin/goldmark` 1.8.2 (pure Go, MIT, no dependencies of its own) and drawn by us. Nothing in the repo draws markdown beyond the help page's few lines, and nested lists and tables are where a hand-written parser goes wrong.
- Prose wraps to the view. Code blocks, tables and `text` never wrap, because wrapping breaks a diagram. They're cut at the edge with `…`, and `h`/`l` moves sideways.
- Boxes and arrows drawn in text look right. Mermaid, HTML and images show as their source, and the tool's description says so.
- Nesting is indented for at most 8 levels.
- A table's last column has no spaces after its text. A table whose rows would be far longer than what was sent (over 4 MB for the view's tables together, or many more cells than the text has bytes) shows as its source. An address given once and used by many links (`[a]: https://...`) shows until it comes to 256 KB in all, then those links show without it.
- A text is read once (parsed and styled) and kept, and a new width only wraps it again. The lines for a width are kept too, so typing in the session doesn't draw them again.
- Some short markdown takes the parser many seconds: 244 KB of `[a](b` takes 24, and some would take hours. So only markdown of at most 3 KB is formatted as the window draws it. The slowest found at that size takes just under 50 ms, and at 8 KB it was 276 ms.
- Longer markdown is formatted beside the window, one text at a time, and shows as it was sent until then, wrapped. For nearly all of it that's a few milliseconds. After a second it's stopped and the text stays like that, with `Plain text: formatting took too long` as its first line. goldmark has no way to be stopped, so what it calls as it works (its reader, the inline parsers, the pairing of emphasis) checks the time. A text that breaks the formatting some other way says `Plain text: this couldn't be formatted`, and the app's log has why. A text that waits for another to finish gets its own second. What comes for a view that has been replaced or closed is dropped.
- A refresh with the same title keeps the one before on screen until the new one is formatted or its time is up, so it doesn't flicker.
- A stays on the part of the text they were reading when plain becomes formatted, and at the same row when the same text is sent again.

## Where it goes

`layout.SplitMain(main, big)` divides the main area:

| Main area | Session | View |
|---|---|---|
| 124 columns or more (a 193-column window, or 124 zoomed) | at least 82, border included | the rest, at most half |
| under 124 | all of it | all of it, when A switches to it |
| any, made bigger | keeps its size underneath | all of it |

42 columns, border included, is the least the view gets beside a session. The numbers are constants, to be checked in the real run.

While the view covers the session, the window tells the server the session is covered (`Covered`, as the settings page does), so a question from it still notifies A. The session isn't resized.

Floats, toasts and pop-ups keep being placed by the whole main area, as now.

**When a view opens where there was none, or goes, while A is scrolled back, selecting or in copy mode**, it waits until that ends, because resizing the session would end it. Until then the title of one that waits to open shows `◫`. A view in place of the one that's drawn shows at once, with the same title or a new one, as the session keeps its size. A close followed by a new view while it waits is one in place of another too. Anything A does themselves happens at once, and A closing a view is only about the one they were asked about: a later one is the agent's. When the agent refreshes the view just as A closes it, that close waits too, and the bottom bar says "The side view closes once you scroll back down", or "once you leave copy mode" there.

**While the session is scrolled back and the keys aren't in it**, its title says `12 lines back` at the right, as the bottom bar has other hints then. The titles are cut first.

## Keys

| Where | Key | What it does |
|---|---|---|
| Anywhere | prefix `v` | Goes to the view, and back to the session from it. With no view it says "This session has no side view" |
| Session | `ctrl+shift+l`, or a click on the view | Goes to the view when it's beside the session |
| Session, no room | a click on `◫` in the title | Goes to the view |
| View | `j` `k`, half page, `gg` `G`, wheel | Scrolls |
| View | `h` `l`, arrows | Moves sideways |
| View | `z` | Makes it fill the main area, and back, until A goes back to the session. With no room beside the session it does nothing and has no button |
| View | `x` | Asks `Close "How sign-in works"?`, then closes it |
| View | `esc` | Back to the session |
| View | `ctrl+shift+h` | Left: the session, or column 2 when the view covers the session |

- A project's harness can have one, seen when it's in the main area. With a float open on that harness, prefix `v` closes the float and goes to the harness in the main area with its view. The float's title shows `◫`, the view's name and the key, and the bottom bar has a `side view` button.
- A shell in a float can't, and the tool says so.
- A key with no meaning in the view is dropped. It never reaches the session.
- No key, click, drag or button of the view moves a session A has scrolled back, nor does going to the view, as reading the two side by side is the point. Going back to the session leaves it where it was. A view the agent opens or closes still waits for the session to be live again, and A closing it doesn't. A press in the view ends copy mode, with the session left on the lines A was reading.
- Going back to the session when there's no room, or when the view was made bigger, shows the session again. The next visit is beside the session, when there's room. From column 2 a view that covers the session stays as it is.
- Switching session leaves the view and gives the new session's terminal the keys.
- If the view goes while it has the keys, the keys go to the session's terminal.
- The close question names the view. If the agent has replaced it with a different title by the time A says yes, the new one stays. Closing stops nothing running, so the question says "The agent can open it again."
- The hints show in the bottom bar only, and they're buttons, so the mouse can do all of it. They go: scroll, close, bigger or smaller, left and right when a line is cut off, then back. A narrow bar keeps the first and the last, so there's always a way back.

## When it goes

- The agent or A closes it.
- The tab closes.
- A ends the Claude session (exit, log out). `/clear` keeps it, because A often clears and then builds from the plan on screen.
- A Claude that stops without A ending it keeps its view, as InOut may resume it. A can still close it.

## The tools

```
open_side_view(title, text | path | argv, format?)
close_side_view()
```

Both act on the caller's own session only. `open_side_view` answers with whether A has the session on screen, and whether it replaced something.

## Server

- A view is `<state>/side/<tab id>.json`, written with `store.WriteFile` and read at start. Files for tabs that no longer exist are removed. A file that can't be read is logged and removed. It isn't in `tabs.json`, which is written often.
- Each tab's entry in the tab list has the view's title and revision. The text goes only to windows on that tab, once for each revision per connection.
- Only additions to the protocol, so its version doesn't change. Sessions already running get the tools when they next start.

## From others

- 4R: the prefix letter `v` and the `◫` row mark (agreed, p311), and a fifth place for focus: `BlockSide` in `block.go`, `focus.go`, `mouse.go` and the hints.
- 4Q: two lines in `float.go` (`termArea`, `termOrigin`), and `◫` on a float's harness tab.
- 4S: a tool that reads as a pair with these.

## Tests

A view opening while A types, the session ending, `/clear`, a restart, 256 KB on one line, 100,000 short lines, deep nesting, links never closed, a table with one very wide cell or thousands of columns, a key typed while a text is being formatted, bad UTF-8, escape sequences, a ragged table, wide characters and emoji, a command that hangs, a window resized across 124 columns with the view focused, two windows on one session.
