# Notes and Asks

This document is the design for stage 4: each tab's notes, Claude's record of each session, and Asks, built as plugins that come with InOut. It also covers what the plugin API gains so they can be built that way without looking any different from InOut's own features.

## Why

A asked on 4 December for notes and Asks to be built as plugins rather than into InOut. They're the last big things A used every day in the floatterm that InOut doesn't have yet.

A added on 5 December: "plugins should be highly integrated, seamless. Notes and Asks must feel built in: no visible seam between them and InOut's own features." That's the main goal of this stage, and it's checked in every review (see "Feels built in" below). Where the plugin API can't make something look and behave like InOut's own, the API is extended until it can, rather than accepting something that looks different.

## Goals

- A tab's notes in its floating space, as a tab of their own, in the same files the floatterm uses (`<project>/.nvim/fterm/notes/`), so notes carry straight over.
- Claude's record of each session, written by a small Claude after each turn, readable in the floating space, with the Workstreams section for a tab with tabs under it.
- Adding to the notes from a selection in copy mode, and adding a one-line note.
- The notes picker: every note in the project, newest first, to attach to the tab.
- Claude's label for each tab after a turn (done, review, blocked, parked), and the purple flag when Claude should have flagged and didn't.
- A palette entry to refresh Claude's record now.
- Asks: a question for a Claude in a tab of its own, its answer card, follow-ups, closing itself a set time after its last answer, and finding earlier Asks again.

## Non-goals

- Links. Claude's record keeps the floatterm's links section (tickets and pull requests Claude worked on), but collecting every link in a tab is the stage 3 links plugin and separate work.
- `ctrl+enter` typing a line of the notes into the tab's prompt. The notes are nvim, where InOut can't see the line under the cursor. It stays on stage 5's list.
- The notes pane down the side and the floatterm's "box under the tab bar" for Claude's summary. A decided notes live in the floating space.
- An Ask offering a closed session as a pop-up (the floatterm's `floatterm-offer-tab`). An Ask can take you to an open tab, and the Asks list reopens earlier Asks.

## Anti-goals

These would make it a failure even if everything works:

- Anything that tells A it's a plugin: an install step, a plugin's name in a row, toast or message, a "Plugins" group in the key popup, a slower start.
- A list, text box or popup that looks or moves differently from InOut's own (the notification list, pins, rename).
- Keys that work in a different way from InOut's own: vim keys must work wherever they work in InOut, and the prefix then the same key closes what it opened.
- The small Claude's run showing up anywhere: as a tab, a session to resume, a hook event, or a toast.

## Feels built in

Every review of this stage checks each line of this list, for notes and Asks alike:

| Check | What it means here |
| --- | --- |
| No install | Both come with the `inout` binary, start with InOut, and are on by default |
| No plugin name | No row, title, toast, strip text or message names a plugin. Palette entries read like InOut's ("Notes for this tab", "Ask a question") |
| Same lists | The notes picker and the Asks list are dropped from the top centre, drawn by InOut with the same box, colours, footer, moves (`j`/`k`, `gg`/`G`, `ctrl+u`/`ctrl+d`, counts, arrows), clicks and closing (Esc, a click outside, the prefix then the same key) as the pins list |
| Same text box | Asking a question and adding a line use InOut's own text field (the rename field's), in a box dropped from the top centre like the lists, with vim editing when vim mode is on |
| Same keys | Keys show in the key popup's own groups (Claude, View) and the strip's, can be changed in the `keys` setting like any action, and are listed in help |
| Same floating space | Notes and Claude's record are space tabs like terminals and pins: `ctrl+shift+n`/`p` move between them, the prefix then `x` closes one, they survive restarts |
| Same toasts and top bar | Toasts are titled with the tab's emoji and name, as InOut's are. Counts in the top bar look like InOut's |
| Same settings page | Their settings are rows on the settings page, applying straight away |
| No lag | Opening a list or a space tab doesn't wait on the plugin's process. InOut starts no slower |

## What A gets

### Notes

- `ctrl+shift+e` (or the prefix then `e`) opens the tab's floating space on its **✎ Notes** tab, starting one if there isn't one. Pressed again while Notes is showing, it hides the space. The Notes tab is A's notes file open in the edit program (nvim), so editing, saving and A's own nvim keys work as they do anywhere. A new note is made the first time, headed `# <tab name>`, exactly as `inout notes-path` does today.
- `ctrl+shift+o` (or the prefix then `C`) does the same for the **✳ Claude** tab: Claude's record of the session, drawn by InOut in its own colours (below). On a tab with no record yet it says "Claude's record appears after its next turn", as the floatterm did.
- The prefix then `E` adds one line: a text box asks "Note for <tab name>", and the line is added as `- 14:05 <text>`, straight under a previous line like it, so a run of them forms one list.
- `Y` in copy mode, with a selection, adds it to the notes as a block, under `### 14:05 · <where from>` (the tab's running command or name), fenced in three backticks or more than the text has in a row. The strip says "Added to notes for <tab name>". Lines the terminal wrapped are joined, as copying does.
- The prefix then `O` drops the **notes picker**: every note in the tab's project that has something in it, newest first, each row its title (the note's first `# ` heading), when it last changed, and Claude's title for it, with `●` and the tab's name when a tab has it now. Enter attaches that note to the tab you're on and moves it off any other tab that had it, so two Claudes never write one record. While the tab's ✎ Notes tab is open the picker won't swap the note under it (nvim could have unsaved changes): the strip says "Close the Notes tab first (prefix x)". `d` deletes a note, asking first with InOut's yes/no popup, and is refused the same way for a note open in a Notes tab.
- The tab's row in the bar shows `✎` when its notes have more than their heading.

Notes are the floatterm's files, read and written the same way, so the floatterm and InOut can both use them while A still has both.

### Claude's record of each session

After each turn of the tab's own Claude (the Stop hook; a Claude in the tab's floating terminal is left out, so a quick question there never rewrites the tab's record), a small Claude reads the turn and updates the tab's record: a title, a line or two on what the session is about, what it's doing now, hashtags, the plan as tasks with their states, links to the tickets and pull requests it worked on, decisions, details, a line for A when it's stuck on them, and a label for the tab. It's the floatterm's run, with its prompt and schema word for word (see "The small Claude" below).

The ✳ Claude tab draws it the way the floatterm's large view did: a ticket key badge and title, "part of <parent>" for a tab under another, the state (needs you, working, done) and what it's doing now with a progress bar, hashtags, then Links, Workstreams, Plan, Decisions and Details. Decisions and Details fold (`d` and `t`). Tab and Shift+Tab move between links and workstream rows, Enter opens a link in the browser or goes to the workstream's tab, `y` copies the whole record, and `j`/`k` and the other moves scroll. It redraws when the record changes.

The **Workstreams** section is for a tab with tabs under it (its `parent` children): a row per child with its state, its name, what it's doing or asking, and a small progress bar from its own record, plus an overall bar. It isn't written by Claude, it's drawn from the tabs as they are.

The record also:

- Labels the tab: `done`, `review`, `blocked` or `parked`, at the right end of the tab's row in the bar in the colour of what it means (green, accent, the needs-you colour, muted), just before the badges (where `✎` is). Only the label Claude set is replaced, and "none" clears it.
- Flags the tab purple with its line for A when Claude should have flagged and didn't: the line isn't empty, the tab wasn't flagged during the turn, and it isn't the same line as last time.
- Has "Refresh Claude's record" in the palette, for the tab you're on.

Settings, on the settings page: "Claude's record" (on or off, on by default) and "Claude's record model" (haiku or sonnet, haiku by default).

### Asks

- The prefix then `a` opens a text box, "Ask a question". Enter starts a Claude in a new tab in the folder of the tab you were on, with the question as its first prompt and a system prompt listing every open tab (number, name, folder, and its record's title and summary) and where closed sessions and decisions are kept. It's the floatterm's Ask prompt, with InOut's `goto_tab` tool in place of `floatterm-goto`. The tab opens in the same project as the tab you asked from, first among its tabs, labelled with the group "Asks", and you're taken to it.
- An Ask's ✳ Claude tab is its **answer card**: its latest question, a one-line answer ("Yes: …", "No: …", "Here: …"), up to two follow-ups and when it closes. Tab to a follow-up and Enter types it into the Ask as your next question, once it has finished answering.
- On an Ask, the strip shows its one-line answer.
- An Ask that has answered since you last looked has `●` on its row, until you go to it.
- An Ask closes itself 4 hours (the "Asks close after" setting) after its last answer, unless its Claude is working or waiting on you, it's the tab you're on, or you kept it: `p` on it in the tab bar keeps it, and `p` again lets it close again from then.
- The prefix then `A` drops the **Asks list**: open Asks first, each with `●` if unread, its question, its answer and when it closes, then earlier ones, newest first. Enter goes to an open Ask or reopens an earlier one as an Ask again, resuming its conversation. `p` keeps or lets go of an open one, `x` closes it.
- Asks from the floatterm (`~/.local/share/nvim/floatterm-asks.json`) are read once, the first time, into the Asks list's earlier ones. The file is only read.

## How it's built

One built-in plugin, compiled into `inout` and run as `inout builtin notes` through the plugin host like any plugin, with id `notes`. It covers notes, Claude's record and Asks, because an Ask's answer card is that tab's record in another shape: with two plugins both would hear the Ask's Stop and write the same file. Inside, notes, the record and Asks are separate Go packages. It also has small programs of its own for its space tabs (`inout builtin notes edit`, `inout builtin notes record`), which run as the floats' programs.

Where notes or Asks need something the plugin API can't do, the API gains it, for every plugin, at level 1 (adding never raises the level). Built-ins get no private shortcuts, except the two places third-party plugins are deliberately marked as plugins (below).

### What the plugin API gains

| Addition | What it does | Used for |
| --- | --- | --- |
| `[[spaces]]` in the manifest | A kind of space tab: `id`, `title` (its name in the space's row), `icon` (one symbol, like `⌗` and `📌`) and `command`. The program runs as a float of the tab, with a panel's environment plus `INOUT_SPACE_OWNER` (the tab it belongs to) | ✎ Notes and ✳ Claude |
| `commands.space` | Like `commands.panel`: the window opens the space on that space tab, starting it if the tab has none, or hides the space if it's showing. Nothing waits on the plugin | `ctrl+shift+e`, `ctrl+shift+o` |
| `space/open`, `space/close` methods | Open or close a plugin's space tab for a tab from the plugin | Opening the record after a refresh |
| `[[lists]]` in the manifest | A dropped list: `id`, `title`, `empty` (what it says with no rows), and its `keys` (each `key`, `label`, and `stay` to keep the list open). Enter is always there | Notes picker, Asks list |
| `commands.list` | The window drops that list straight away from rows it already has | prefix `O`, prefix `A` |
| `list/set` method | The rows a list shows, each `id`, `text`, `detail` (muted, after it), `when` (a time, drawn as InOut's lists draw times), `style`, and optionally `project` (shown only on that project's tabs). The server keeps them and sends them to windows, as decorations | Both lists |
| `list/chosen` notification | `list`, `row`, `key`, `tab`, `window`: a row was picked with Enter, a click or one of the list's keys | Both lists |
| `input/show` method, `input/answered` notification | InOut's own text box, with a `title` and starting `text`. The answer is the text, or `cancelled` for Esc | Ask a question, add a line |
| `[[selections]]` in the manifest | A key in copy mode (`Y`) that sends a command the selection: `command/run` gains `text` and `source` | Add selection to notes |
| `keys.group` | Which of the key popup's and strip's groups a key shows in (`Tabs`, `Claude`, `View`). Left out, it's "Plugins" as now | Every notes and Asks key |
| `bar ` keys | A key in the tab bar (`bar p`), for the highlighted tab, with `tab` set to it | `p` keeps an Ask |
| `tab.mine` context | The focused (or highlighted) tab was opened by this plugin | `p` only on an Ask |
| `[[settings]]` in the manifest | Rows on the settings page: `key`, `title`, `about`, `type` (`bool`, `choice`, `number`, `text`), `choices`, `min`, `max`, `default`. Saved under `plugins.<id>`. A new `settings/changed` notification gives the plugin its settings again, so they apply without a restart | Record on/off and model, Asks' hours |
| `tab/open` gains `claude` | `appendSystemPrompt`, `addDirs` and `model` for a Claude tab | Starting an Ask |
| `tab/goto` method | Takes the window the person last typed in to a tab. Needs `tabs.write` | Asks list, workstream rows |
| `tabs.type` permission | `tab/send` without `call`, into a tab the plugin opened itself (A to confirm in the decisions pane, d69) | Follow-ups |
| `tab/notes` method | The tab's notes file, made if it isn't there (what `notes_path` does). `tab/update` gains `note` to attach another note | Every notes feature |
| Tab record gains `note`, `look` and `mine` | Its note id, its purple flag's text, and whether this plugin opened it | Record, flag, Asks |
| `tab.label` slot | A word at the right end of the tab's first row, before the badges, up to 8 columns. One per tab: a later plugin's label replaces an earlier one's | done, review, blocked, parked |
| `float` in Claude events | The float's id when the Claude is in the tab's floating terminal, so a plugin can tell it from the tab's own | The record skips float Claudes |

The two places a plugin is deliberately marked as one stay for third-party plugins and go for built-ins: a toast is titled with the tab's emoji and name (InOut's own toasts' title) rather than the plugin's name, and a built-in that keeps crashing is reported in InOut's words ("Notes stopped working after 3 crashes"), with no `inout plugin doctor` hint.

Built-ins start with InOut (`activation = ["startup"]`). That's a process started in the background after the server is up, so InOut starts no slower, and the first key never waits on a process starting. Lists and space tabs don't wait on the plugin at all: the rows are already in the window, and the space tab's program is started by the server.

### The ✎ Notes tab's program

`inout builtin notes edit` asks the server for its tab's notes file (`notes-path`, through `INOUT_SOCKET`, as `inout notes-path` does), then replaces itself with the edit program on that file. So the float is nvim, and when nvim quits the tab closes like any float. A note attached from the picker restarts the Notes tab on the new file.

### The ✳ Claude tab's program

`inout builtin notes record` is a Bubble Tea program in InOut's colours (the theme comes in the environment, as for panels), using InOut's own key handling for moves, so vim keys behave as in every InOut list. It reads `<note>.claude.json` and `<note>.claude.folds.json`, and checks them for changes every 1.5 s as the floatterm did. It reads the tab list through `INOUT_SOCKET` for the Workstreams section and goes to a tab the same way. It opens links with `open` (macOS) or `xdg-open` (Linux), http and https only.

For an Ask it draws the answer card instead. A follow-up is sent by telling the plugin's main process over a socket in its data folder, as tally's panel does, and the main process types it with `tab/send`.

### The small Claude

The notes plugin hears `claude/stop`. It waits 1 s (Stop can come before the last reply is in the transcript), then runs one record update per tab at a time. A turn that ends during a run gives one more run afterwards, not one per turn. Nothing is written for a tab that closed, or whose note changed, during the run.

It reads the last 4 MB of the transcript (all of it if there's no prompt in that), walks back to the latest real prompt of A's (not a meta, sidechain, peer or task-notification entry, a tool result or an interruption), and writes the turn as the floatterm did: the branch, the prompt, Claude's text, commands with short results, files edited, other tools with short inputs and results, cut to 20,000 characters. Secrets are redacted first with the floatterm's rules (private keys, bearer and authorisation values, password, secret, token and API key values, AWS keys, GitHub and Slack tokens, JWTs and long random strings, with URLs kept but their secret query values redacted).

It runs:

```
claude -p "Update the dossier from the turn below." --model <haiku|sonnet> --system-prompt <the floatterm's dossier instructions> --tools "" --safe-mode --no-session-persistence --output-format json --json-schema <the floatterm's schema>
```

with the current record and the turn on stdin, in the tab's folder, with `INOUT_TAB_ID`, `INOUT_SOCKET` and `FLOATTERM_TAB_ID` emptied so the run never reaches InOut or the floatterm, and a 2 minute limit. `--safe-mode` keeps hooks, CLAUDE.md, plugins and MCP servers out of it, and `--no-session-persistence` keeps it out of `claude --resume`. An Ask uses the floatterm's answer card instructions and schema in the same way.

The result is written, each through a temporary file and a rename, to `<note>.claude.json` and to `<note>.claude.md` as the floatterm's plain text, which Claude in the tab can read. A failure (no `claude`, an error, bad output) leaves the record as it was and logs it; it shows nothing on screen. Tests point the plugin at a fake `claude` through a setting, never the real one.

### Asks

The plugin opens an Ask with `tab/open` (kind `claude`, the question as `prompt`, the system prompt and `--add-dir ~/.claude/projects` and the decisions folder through `claude`, group "Asks", then `tab/update` to position 1). It keeps its own record of each Ask in `asks.json` in its data folder: the tab, session, question, when it was asked, last answered, last seen, and whether it's kept. A 30 s timer closes Asks whose time is up. Its run of the small Claude is the same as any tab's, with the Ask instructions and schema, writing to the Ask's own note. History keeps the newest 500.

## Approaches

How notes look in the floating space (d68, my call, A can overrule):

| Approach | Trade-off |
| --- | --- |
| **Two space tabs: ✎ Notes in nvim, ✳ Claude drawn by InOut (chosen)** | A's notes are real nvim and the record keeps InOut's look, the way pins already work. The record and the notes aren't on screen together |
| One space tab, InOut draws both with its own vim editor | Both on screen at once, but a second vim editor to build, never quite A's nvim |
| One space tab, nvim with two windows | Both on screen in real nvim, but the record loses its colours and clickable rows |

How the plugins get the look of InOut's own lists:

| Approach | Trade-off |
| --- | --- |
| **InOut draws lists and text boxes from rows the plugin gives it (chosen)** | Identical to the native lists by construction, and opens with no wait |
| Plugins draw their own lists in panels or floats | Anything is possible, but every list is a copy of InOut's that drifts, and a panel is down the side, not dropped from the top |
| Notes and Asks built into InOut | Simplest, but A asked for plugins, and the API would stay too thin for the next one |

## My calls

- One plugin, `notes`, for notes, the record and Asks (two would race on an Ask's record).
- A Claude in a floating terminal doesn't update its tab's record.
- Attaching a note moves it off any other tab, and the picker won't swap or delete a note that's open in a Notes tab.
- The keys (d71): `ctrl+shift+e` and prefix `e` notes, `ctrl+shift+o` and prefix `C` the record (prefix `o` already switches project), prefix `O` the picker, prefix `E` a line, `Y` in copy mode, prefix `a` ask, prefix `A` the Asks list, `p` in the bar keeps an Ask.
- The tab label gets a new `tab.label` slot rather than the badge, whose 6 columns can't hold `✎ blocked` (d70). Stage 3's marks can take it over.
- `tabs.type` lets a plugin type into tabs it opened itself (d69).
- Notes stay in the floatterm's folder and format, as InOut's design already says.
- The record is on by default for every Claude tab, as the floatterm's default was.
- Asks close after 4 hours by default, the floatterm's default.

## Open questions

- When stage 3's parent and child tabs and group headings land, the Asks group becomes a heading folded unless you're in it, as the floatterm's was. Until then it's a label on each Ask.
- Whether the ✳ Claude tab should also show in the stage 3 tab popup ("see all of Claude's summary").
