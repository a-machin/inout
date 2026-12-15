# Links plugin

This is the design for the links plugin from the roadmap's stage 3 (A asked 3 and 4 December). It is built autonomously: A asked for it to be finished without waiting, so the open choices below are Claude's calls, recorded in the decisions pane (d230-d232).

## What A asked for

"the summary links that the claude session summary captures... I'd actually want to take that out and make it a different plugin which we can do maybe ctrl+b+l or something and it just lists all the links similar to the notifications pane that has appeared in the tab we're on", and "important - you can pin links easily, too - either a mouse icon or a keyboard button".

So: the prefix then `l` drops a list from the top centre, like the tab history list (prefix then `H`) and the notes picker, of every link that has appeared in the tab you're on: web links, pull requests, artifacts and file paths, newest first. Enter opens one. `p` on the highlighted link, or clicking the pin beside it, pins it to the top until it's unpinned the same way.

It must feel native (A's standing rule): it is a plugin list, so it already drops, moves (j/k, arrows, gg/G, counts, ctrl+u/d), closes (Esc, a click outside) and looks like the other dropped lists. Where the plugin API can't do something A asked for, the API grows.

## Goals

- Prefix then `l` opens the list for the focused tab. Prefix `l` is free on main and in the redesign's key plans; `L` is reload and stays.
- Every link in the tab's whole scrollback, not just the last screenful, plus, in a Claude tab, the links in Claude's transcript (what Claude wrote and the output of its tools, such as the PR URL `gh pr create` printed).
- Kinds: pull requests (GitHub `/pull/N`, GitLab `/merge_requests/N`), artifacts (claude.ai artifact links), other web links, and files.
- Newest first; pinned links above everything, newest pin first.
- Enter opens: web links in the browser, files in `$EDITOR` in a new tab of the tab's floating space.
- `p` pins or unpins and leaves the list open; clicking the pin glyph does the same.
- Pins survive InOut restarting.

## Non-goals

- Claude's record keeps its own links section (tickets and pull requests), as stage 4 decided and as the redesign's Session block reads it (d230). The roadmap's stage 3 line is reworded to say so.
- Showing link pins in InOut's text pins list (prefix then `P`). The roadmap marks that as a suggestion; separate work and not in scope.
- Clickable links in the terminal itself.

## Anti-goals

- A list flooded with junk: made-up paths, grep output, the same URL twenty times.
- Anything that looks or behaves unlike the other dropped lists.
- Large changes to `internal/app` while the redesign reshapes it.

## Approaches

1. **Built-in plugin plus a small API extension (chosen).** A new built-in `links` in `internal/builtin/links`, like `notes`. It reads the scrollback through a new `tab/links` method and Claude's transcript itself, keeps pins in its data folder and fills a `[[lists]]` list. The plugin list API grows a mark column for the clickable pin.
2. **Built-in plugin on today's API only.** `tab/read` is capped at 500 lines (the scrollback is 10,000), drops OSC 8 link targets, and a click anywhere on a row is Enter. Links older than a screenful or two would be missing and the pin couldn't be clicked: a visible seam, which A's rule rules out.
3. **Built into the app, like tab history.** Most native, but adds code to `internal/app` exactly where the redesign is working, and A asked for a plugin.

## How it works

### Finding links

A shared package, `internal/linkscan`, finds candidates in text: `http(s)://` URLs (trailing punctuation and unbalanced closing brackets trimmed) and path-like strings (absolute, `~/`, or relative with a `/` and an extension, with an optional `:line` or `:line:col`). It classifies a URL as pull request, artifact or web.

**Scrollback.** A new plugin method `tab/links {tab}` (needs `tabs.read-screen`, API level 1) has the server walk the tab's whole scrollback and screen with `linkscan`, joining wrapped rows first so a URL split across rows comes out whole, and also collects OSC 8 hyperlink targets from cells where the emulator kept them. It returns `{links: [{text, line}]}` oldest first, one entry per distinct text at its last appearance, so the plugin needn't ship 10,000 lines of text over the pipe.

**Transcript.** In a Claude tab (the tab has a session id) the plugin finds `~/.claude/projects/*/<session>.jsonl` and scans it line by line: text blocks, tool inputs and tool results for web links; only what Claude and A wrote (text blocks) for file paths, so grep and ls output doesn't flood the list (d231). It remembers how far it has read per transcript, so opening the list again only reads what's new. Each link takes the timestamp of the transcript entry it was last seen in.

**Files** only count if they exist when the list opens, resolved against the tab's folder, `~` or as absolute (d231). Shown relative to the tab's folder when inside it.

### Order and time

Each link gets a "last seen" time. Transcript links have their entry's time. A scrollback link the plugin hasn't seen before is given the time the list opened, earlier rows slightly earlier so the scrollback's order holds; once seen, its time is kept per tab in memory. Rows sort by pinned first, then newest. At most 500 rows (the list limit).

### The list

`[[lists]] id = "links.list"`, title "Links", empty "No links in this tab yet.", keys `p` pin (stays open). Each row: `text` is the short form (a PR as `owner/repo #41`, a URL as host and path, a file as its path with the line), `detail` its kind ("pull request", "artifact", "web", "file"), `when` the last-seen time, style `accent` for pinned rows.

### The pin mark (plugin API extension, d232)

`ListRow` gains `mark` (a glyph of one or two cells drawn in a fixed column at the row's right edge) and `markStyle`. A `[[lists]]` entry gains `mark_key`: clicking a row's mark sends `list/chosen` with that key, exactly as if the key was pressed, honouring its `stay`. The links plugin sets `mark = "📌"` with the normal style on pinned rows and a muted style on the rest, and `mark_key = "p"`. Lists without marks draw as today. The change sits in `internal/protocol` (two fields), `internal/plugin` (manifest), `internal/server/lists.go` and `internal/app/pluginlist.go`/`droplist.go`, none of which the redesign's workstreams list as theirs.

### Per-tab rows and `list/opened`

Plugin lists today hold one set of rows shared by every tab (filtered only by project), and the window drops a list without telling the plugin. A per-tab list needs two more additions: a row's `tab` (it shows only when the list is opened on that tab, the way `project` limits a row to a repo), and a `list/opened {list, tab, window}` notification when the window drops a list. The plugin refreshes a tab's links on `list/opened` and on `window/focus`, so rows are usually ready before the list opens and catch up within moments when there's new output.

### Opening

- Web: the plugin runs `open` (macOS) or `xdg-open`, http(s) only.
- File: a new floating-space tab running `$EDITOR` (`vi` if unset) on the file, with `+line` when there is one, through the plugin API's existing way of opening a command in the floating space (the plan settles which call).
- The list closes on Enter, as other lists do.

### Pins

Kept in `<dataDir>/pins.json`, keyed by the Claude session id when the tab has one (tab ids can change across restarts), else by tab id, each pin with the link and when it was pinned. A pinned link stays in the list even once it has scrolled out of the scrollback. A closed tab's pins are dropped when its key is a tab id; a session's are kept, so reopening the session brings them back.

## Constraints

- Tests never touch A's live InOut: `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` set to temp folders, `INOUT_SOCKET` and `INOUT_TAB_ID` blank. The transcript folder is injectable so tests use a temp one.
- `make build test lint` passes.
- `docs/plugins.md` documents `tab/links`, `mark`, `markStyle` and `mark_key`, and lists the new built-in.

## Left to the builder

- Exact regexes and the trim rules, tested on real Claude output.
- Whether the emulator keeps OSC 8 targets in the scrollback; if not, OSC 8 targets are collected only from the screen.
- Which existing call opens a command in the floating space.
