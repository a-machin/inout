# Writing InOut plugins

This document is for anyone writing a plugin for InOut. It covers what a plugin is and how it runs, the manifest, the API a plugin speaks and its levels, and what each permission allows. The example plugin, tally (`plugins/tally/`), is used throughout and is worth reading alongside it.

## What a plugin is

A plugin is a separate program that InOut's server starts and talks to over the program's stdin and stdout, in JSON-RPC 2.0. It is described by a manifest, `inout-plugin.toml`, at the root of its folder, which InOut reads without running anything. A plugin can add commands to the palette, keys, a panel that opens as a float over the screen, text on a session's row, in the Session block and in the bottom bar, tools for Claude through `inout mcp`, toasts and popups, and it can hear tab, window and Claude events. None of that needs InOut to change. Below, "in the bar" means a tab in its own right, which the sessions list has, and not a float, a panel or a space tab. "The strip" is the bottom bar. The API uses both names.

Each plugin runs in its own process, so a crash in one never takes the server down. The server is its only connection to InOut: it gets no socket and no `INOUT_*` variables of a tab. If it finds InOut's socket another way, it can ask for the projects (`projects-list`, with `tabs.read`). It's in no tab, so a call that gives a tab as its `caller` and does or reads anything as that tab is refused, with a reason. So is one that gives none, which InOut would otherwise take for the person running a command outside it, and it can't connect as a window. The same goes for what it starts, unless that runs apart from it, as in tmux. A program in the plugin's panel, in its page, or in a tab it opened can't connect as a window either, as what's typed and answered in one counts as the person's. None of this is a wall: a plugin's program runs as the person, and one that cuts itself off from InOut looks like any other program of theirs.

A key the person using InOut presses for a plugin goes from the app (which looks the key up) to the server (a `command` message) to the plugin (a `command/run` notification). A Claude tool call goes from Claude to `inout mcp` to the server to the plugin (an `mcp/call` request) and back the same way.

A plugin's panel is a separate program again: a hidden tab the server opens through a holder, like a shell in a float, so it survives the window closing and a server restart. The panel and the plugin's main process talk to each other however the plugin likes. Tally uses a socket in its data folder.

## The manifest

`inout-plugin.toml` at the root of the plugin's folder. Every path in it is relative to that folder. Tally's, without its popover:

```toml
schema = 1
id = "tally"
name = "Tally"
version = "0.1.0"
description = "Counts Claude's turns on each tab"
api = 1

activation = ["event:claude/stop"]
permissions = [
  "tabs.read",
  "tabs.read-screen",
  "tabs.write",
  "tabs.input",
  "tabs.decorate",
  "claude.events",
  "claude.tools",
  "ui.notify",
  "ui.popup",
]

[run]
command = ["bin/tally", "serve"]

[build]
command = ["go", "build", "-o", "bin/tally", "."]

[[commands]]
id = "tally.reset"
title = "Tally: reset this tab"
when = "tab.claude"

[[commands]]
id = "tally.panel"
title = "Tally: show panel"
panel = "tally"

[[keys]]
key = "prefix T"
command = "tally.reset"

[[keys]]
key = "ctrl+shift+y"
command = "tally.panel"

[[panels]]
id = "tally"
title = "Tally"
command = ["bin/tally", "pane"]

[[decorations]]
slot = "tab.badge"

[[decorations]]
slot = "strip"

[[mcpTools]]
name = "tally_get"
description = "How many turns this tab's Claude has had"
inputSchema = "schemas/tally_get.json"

[[mcpTools]]
name = "tally_send"
description = "Types this tab's turn count into a tab this session opened"
inputSchema = "schemas/tally_send.json"
```

`activation` and `permissions` sit above `[run]` on purpose: in TOML anything after a table heading belongs to that table, so they would end up inside `[run]` and the manifest would be refused.

| Field | Type | Required | What |
| --- | --- | --- | --- |
| `schema` | integer | yes | The manifest format's version, `1` for now. A schema InOut doesn't know is refused, saying which it knows |
| `id` | string | yes | Lowercase letters, digits and `-`, starting with a letter, at most 32 characters. Unique across installed plugins. Ids starting `builtin-` are kept for InOut's own plugins |
| `name` | string | yes | Shown in `inout plugin list`, the palette and errors |
| `version` | string | yes | The plugin's own version, semver. InOut shows it but never compares it |
| `description` | string | no | One line |
| `authors` | list of strings | no | |
| `repository` | string | no | Where it lives. Information only |
| `api` | integer | yes | The lowest plugin API level it needs (see API levels) |
| `activation` | list of strings | no | What starts it: `startup`, `command:<id>`, `panel:<id>`, `tool:<name>` or `event:<name>`. Its own commands, panels and tools start it without being listed. Left out, it starts only for those |
| `permissions` | list of strings | no | What it may do through InOut (see Permissions). Each is asked about at install |
| `run.command` | list of strings | yes | The program and its arguments. A relative first element is looked up in the plugin's folder, anything else on `PATH` |
| `run.env` | table of strings | no | Extra environment for the process |
| `build.command` | list of strings | no | Run in the plugin's folder at install and on update, after the person installing it agrees |
| `instructions` | string | no | A text file in the plugin's folder (at most 8 KiB), read when the manifest loads. Its text reaches Claude under a heading with the plugin's name (see Instructions for Claude) |
| `[[commands]]` | array | no | Commands it adds to the palette |
| `commands.id` | string | yes | The plugin's `id`, or `<id>.<name>`. Also the command's name in the `keys` setting |
| `commands.title` | string | yes | What the palette shows. Start it with the plugin's name ("Tally: reset this tab") |
| `commands.when` | string or list | no | Contexts that must all hold for it to show in the palette and for its keys to work. Always, when left out |
| `commands.panel` | string | no | One of its panel ids. Running the command shows or hides that panel without the plugin being asked |
| `commands.space` | string | no | One of its space ids. Running the command opens that space tab on the focused tab, or hides it if it's showing, without the plugin being asked |
| `commands.list` | string | no | One of its list ids. Running the command drops that list straight away, from rows the window already has. A command has at most one of `panel`, `space` and `list` |
| `commands.typed` | string | no | Offers the command as the palette's last row once something is typed there, as `<typed>: “what you typed”` (`"✳ Ask Claude"`). Enter on that row, or `ctrl+s` anywhere in the palette for the first such row, runs it with what was typed as `text` in `command/run`. One line, at most 30 characters. Not with `panel`, `space` or `list` |
| `commands.agents` | true or false | no | `true` says an agent may run the command without the person being asked, when they ask an agent for it. Installing the plugin, or an update that marks another command, says so and asks. Left out, InOut asks each time. Mark only what reads or is easily undone. With `list`, the agent gets the rows as text and the list doesn't open, and choosing a row always asks. Not with `panel` or `space`, which agents can't run |
| `commands.agentsText` | string | no | What an agent has to give when it runs the command (`"the line to add"`), sent as `text` in `command/run`. An agent can't run it without. One line, at most 30 characters. Not with `panel`, `space` or `list` |
| `[[keys]]` | array | no | Keys for its commands |
| `keys.key` | string | yes | A direct key in the `keys` setting's names (`ctrl+shift+y`, with the modifiers in any order) or `prefix ` and a key for after the prefix (`prefix T`). A direct key needs ctrl, alt or cmd (`super`), and can't be `ctrl+c`, so a plugin never takes ordinary typing from a tab. |
| `keys.command` | string | yes | One of its own command ids |
| `keys.when` | string or list | no | Extra contexts for this key, on top of the command's |
| `keys.group` | string | no | The group of the prefix menu a key after the prefix shows in: `Global`, `Project`, `Session` or `View`. Left out, it shows under Plugins (under Session for a plugin built into InOut). Help lists every plugin key under PLUGIN KEYS |
| `keys.label` | string | no | A short label for the key in the prefix menu, at most 16 characters on one line (`"notes"`). Left out, the command's title without the plugin's name is used, cut to 16 characters |
| `[[panels]]` | array | no | Panels it shows |
| `panels.id` | string | yes | The plugin's `id`, or `<id>.<name>` |
| `panels.title` | string | yes | Shown at the top of the panel's frame |
| `panels.command` | list of strings | yes | The panel's program, looked up like `run.command` |
| `panels.dock` | string | no | `right` (the default): a panel opens as a float. `below`: a strip in a box of its own under the session's, opened by the window itself, which needs `perWindow`; a command that names it is sent to the plugin like any other (from the lists, with no session to show the strip for, the window opens the plugin's global tab instead). If its program exits it is started again, three times a minute at most. The idle strip shows just its first row. The box's border has the plugin's name, how many decisions wait by the session's `◆ N` badge, and the key that goes in or back, so the strip needn't say them. Its program gets a focus-in when the person steps into it and a focus-out when they step out, if it asked for focus events; a float or a page over it is neither. The plugin asks for its expanded height with `dock/size` (the window gives it up to 70% of the session's box, always leaving 4 rows of chat, and never more, so what doesn't fit has to scroll; `focus` is followed only within 15s of the person running a command or using a plugin's program, with nothing typed, pasted or clicked since; `why`, a few words on what has just gone from under the person's keys, holds what they type for a second's pause once a float or box over the strip has closed, as the strip can't tell one was there), hands the keys back with `dock/leave` (with `why`, a few words on what went by itself, what's typed next goes nowhere until a second's pause and the bar says why; leave it out when the person left or answered, and an InOut from before `why` ignores it), and may show a details card over the bottom of the chat with `dock/card` (as tall as leaves the chat 6 rows). ctrl+shift+k, the key of the command that names the panel and a click on the chat always leave the strip, whatever the plugin does, and the prefix and InOut's own direct keys are always InOut's, but for the block below, copy mode and closing the tab; a float they open closes back to the strip. The strip is told of a switch of session after it happens, so `dock/size` and `dock/card` name the session tab they are for and the window drops any that isn't the one on screen; the strip stays hidden until then. A strip that always has a line to show passes `keep` true with `dock/size`: its box then stays, blank, while the window goes to another session with Claude in it, and while its program or the server is started again, so the chat isn't sized twice, and the border leaves naming the key that goes in to that line. `rows` 0 still hides it. If its program ends more than three times in a minute the box says it stopped, and stepping in tries again. It gets the keys only once it has drawn a frame with the link below for the session on screen, so it needs one. An InOut from before `keep` ignores it. To keep a frame drawn for the last session from showing, wrap a cell of each frame in an OSC 8 link to `inout://strip/<tab id>` |
| `panels.width` | string | no | Accepted and ignored: a panel's float is about 100 by 30, or nearly the whole terminal area for the decisions panel |
| `panels.perWindow` | bool | no | `true` runs the panel once for each window that opens it, so it can show what that window is on. Left out, or `false`, there is one shared by every window |
| `[[decorations]]` | array | no | The slots it writes. Writing to a slot not declared here is refused |
| `decorations.slot` | string | yes | `tab.badge`, `tab.label`, `strip` or `topbar` |
| `[[spaces]]` | array | no | Kinds of space tab it adds: its program runs as a float of a tab |
| `spaces.id` | string | yes | The plugin's `id`, or `<id>.<name>`. No panel, space or list of the plugin's has the same id |
| `spaces.title` | string | yes | Its name in the space's row, at most 20 characters |
| `spaces.kind` | string | no | `space` (the default), `popover` for a small float, or `tab` for a permanent tab of one of the two floats |
| `spaces.scope` | string | for a tab | `global` or `project`: the float it's a tab of |
| `spaces.width`, `spaces.height` | integer | for a popover | Its size in cells: 20 to 200 wide, 3 to 60 high. Not for the others |
| `spaces.icon` | string | not for a popover | One character, one or two columns wide (`✎`, `📌`), shown before the title |
| `spaces.command` | list of strings | yes | The program, looked up like `run.command` |
| `[[lists]]` | array | no | Lists its commands drop, drawn by InOut like its own lists |
| `lists.id` | string | yes | The plugin's `id`, or `<id>.<name>`. No panel, space or list of the plugin's has the same id |
| `lists.title` | string | yes | Shown at the top of the list |
| `lists.empty` | string | no | What the list says when it has no rows |
| `lists.keys` | array | no | Its keys besides Enter, which is always there. Each has `key` (a name the `keys` setting accepts, and not one the list moves or closes with: not `enter`, `esc`, the arrows, `j`, `k` or the other vim moves), `label` (shown in the list's footer) and `stay` (`true` keeps the list open after it) |
| `lists.mark_key` | string | no | One of the list's `keys`: a click on a row's mark picks the row with that key instead of Enter. Left out, a click on a mark is Enter |
| `lists.filter` | bool | no | `true` makes typing filter the rows as you go, on their text, ignoring case. Backspace widens it, Esc clears it before it closes the list, and the arrows, `ctrl+n` and `ctrl+p` move. None of the list's `keys` may then be one that types (one character, or `space`) or deletes (`backspace`, `ctrl+w`, `alt+backspace`), and one of them may be `ctrl+p`, which then no longer moves up (the links list pins with it) |
| `lists.groups` | array | no | Groups the list's rows can belong to, each with `id` and `label`. `tab` and `shift+tab` cycle All, then each group, shown in the box's bottom edge, so neither may be one of the list's `keys` |
| `[[selections]]` | array | no | Keys in copy mode that send one of its commands the selection |
| `selections.key` | string | yes | One character copy mode doesn't use itself: not `q`, `v`, `V`, `o`, `y`, `p`, `/`, `[`, `]`, `n`, `N`, `i`, a digit, or a key copy mode moves with: `h`, `j`, `k`, `l`, `w`, `b`, `e`, `G`, `H`, `M`, `L`, `g`, `0`, `$`, `{`, `}`, `:`, `f`, `F`, `t` or `T` |
| `selections.command` | string | yes | One of its own command ids. That command isn't listed in the palette |
| `selections.label` | string | no | A short label for the key in copy mode's strip, at most 16 characters on one line (`"add to notes"`). Left out, the command's title in lower case is used |
| `[[settings]]` | array | no | Rows it adds to the settings page, saved in `settings.json` under `plugins.<id>` |
| `settings.key` | string | yes | Letters and digits, starting with a letter (`askHours`). Its name under `plugins.<id>` |
| `settings.title` | string | yes | The row's name |
| `settings.about` | string | no | The sentence under the row saying what it does |
| `settings.type` | string | yes | `bool`, `choice`, `number` or `text` |
| `settings.choices` | list of strings | no | A `choice`'s values, at least two. A `bool` may give two, its off and on words |
| `settings.min`, `settings.max` | integer | no | A `number`'s range. `min` must be less than `max` |
| `settings.default` | bool, string or integer | no | What the row shows when it isn't set: `true` or `false` for a `bool`, one of the `choices` for a `choice`, a whole number from `min` to `max` for a `number`, a string for a `text` |
| `settings.shown` | bool | no | Only for a `text`. `true` says its value may be shown, kept in the list of changes and undone. Left out, the person sees "set, not shown", as any text could be a password |
| `settings.runs` | bool | no | Only for a `text`. `true` says it's a program or command the plugin runs, so a person asked to approve a change to it is shown all of it |
| `[[claudeHooks]]` | array | no | Claude Code hooks it runs itself (see Claude Code hooks). Needs `claude.hooks` |
| `claudeHooks.event` | string | yes | `PreToolUse`, `Stop` or `SessionStart` |
| `claudeHooks.matcher` | string | no | The tool's name, as Claude Code gives it in `tool_name` (`AskUserQuestion`). The hook runs only for that tool. Left out, it runs for every tool. Only a PreToolUse has a tool, so a matcher on the others never matches |
| `claudeHooks.command` | list of strings | yes | The program and its arguments, looked up like `run.command` and run in the plugin's folder |
| `claudeHooks.timeout` | integer | no | Seconds it gets before it is killed, 1 to 30. 10 when left out |
| `[[mcpTools]]` | array | no | Tools it adds to `inout mcp` |
| `mcpTools.name` | string | yes | Starts with the plugin's id and `_` (`tally_get`), is made of `a-z`, `0-9`, `_` and `-`, and isn't one of `inout mcp`'s own tools |
| `mcpTools.description` | string | yes | What Claude reads to decide when to use it |
| `mcpTools.inputSchema` | string | yes | A JSON Schema file for its arguments, whose top level is `"type": "object"` (MCP requires it). Read at install and server start, so `inout mcp` can list the tool without starting the plugin. With a character that doesn't show in a property's name or an allowed value, the tool is listed as turned off |

Anything else in the file is a mistake, and the manifest is refused with the unknown field named, so a typo (`permisions`) doesn't quietly do nothing. A manifest is also refused when its parts don't fit together:

- a key or selection naming a command that isn't its own, or a `commands.panel`, `commands.space` or `commands.list` naming a panel, space or list that isn't, or a command with more than one of them;
- two commands, panels, spaces, lists, tools, selections or settings with the same id, name or key, or a panel, space or list with the same id as another;
- `[[mcpTools]]` without `claude.tools`, `[[decorations]]` without `tabs.decorate`, or `[[claudeHooks]]` without `claude.hooks`;
- a `claudeHooks` entry with an event other than `PreToolUse`, `Stop` or `SessionStart`, no command, or a timeout outside 1 to 30;
- a permission, slot, `when` context or activation that isn't in this document;
- a key name the `keys` setting wouldn't accept, or a direct key without ctrl, alt or cmd (`enter`, `a`, `shift+a`, `f5`), or `ctrl+c`;
- a selection key that isn't one character, or is one copy mode uses itself (`y`), or a `keys.group` other than `Global`, `Project`, `Session` and `View`;
- a `keys.label` or `selections.label` over 16 characters or on more than one line;
- a popover with no `width` or `height`, or a space or tab with either;
- an `event:` activation whose permission it doesn't declare, or a panel with `dock = "below"` and no `perWindow`;
- a space, not a popover, whose icon isn't one printable character one or two columns wide, whose title is over 20 characters or that has no command;
- a setting whose type isn't one of the four, a `choice` with fewer than two choices, a `number` whose `min` isn't less than its `max`, a default that doesn't fit its type, or `shown` or `runs` on one that isn't a `text`;
- a tool name with anything but `a-z`, `0-9`, `_` and `-`, or one longer than 52 characters (Claude sees it as `mcp__inout__` and the name, which can't be over 64).

## Installing it while you work on it

`inout plugin install <folder>` links `~/.local/share/inout/plugins/<id>` to your folder and runs the build there, so rebuilding in your own repo is all a change needs. A running server is told and starts the plugin afresh. `inout plugin install <git url>@<tag>` is how others install a released version: it clones the tag, builds it in a temporary folder and records the commit in `plugins.lock`.

The server reads the manifest again every time it loads plugins, because a linked folder's manifest can change without an install. A manifest that now declares a permission that wasn't granted is refused until `inout plugin install` is run again.

A key that's already taken, by InOut or a plugin installed earlier, doesn't stop an install. Install says who holds it and, if the command has no other key, asks for one, which goes into their `keys` setting under the command's id, or leaves the command with no key. `--yes` leaves it with none. The key works straight away, in windows already open too, as the server and windows read the `keys` setting again when told the plugins changed. A command or tool name that clashes does stop the install, as two of those can't both work.

`inout plugin doctor [<id>]` is the health check to run while developing. For each plugin it checks the manifest, the API level, that every permission is granted, clashes, the input schemas, that a git install is still at its locked commit, and that the program starts and answers `initialize` within 10 s. It runs the plugin on its own with an empty temporary data folder, so it never disturbs the real one. `inout plugin off <id>` and `on <id>` turn one off and on, and `remove <id>` takes it out (`--data` its data folder too). `inout plugin install` with no source installs what `plugins.lock` names. `inout plugin list` shows what's installed and, with a server running, whether each is running, not started yet, stopped after crashes, or refused and why.

| Path | What |
| --- | --- |
| `~/.local/share/inout/plugins/<id>/` | The plugin's folder: a link to a local folder, or a clone |
| `~/.local/share/inout/plugin-data/<id>/` | Its data folder. Outside its folder, so a linked dev folder never gets data written into it |
| `~/.local/share/inout/plugin-<id>.log` | Its stderr, plus the server's lines about it (started, crashed, restarted) |
| `~/.config/inout/plugins.json` | What's installed: source, permissions granted, and whether it's enabled |
| `~/.config/inout/plugins.lock` | Each git install's URL, tag and commit |

These follow `$INOUT_CONFIG_DIR` and `$INOUT_STATE_DIR`. Set both to temporary folders to try a plugin without touching your own InOut. In one of InOut's tabs, clear `INOUT_SOCKET` and `INOUT_TAB_ID` too: with them left, a command is refused, as they're for your own.

## How it runs

The server reads every enabled plugin's manifest when it starts, and their commands, keys, panels and tools appear straight away whether or not the plugin is running. The process starts the first time something on its activation list happens: the server starting (`startup`), one of its commands or keys, one of its panels being shown, Claude calling one of its tools, or an event it lists (`event:claude/stop`). Whatever started it is held and delivered once `initialize` is done. Once started it runs until the server stops.

The process is started in its folder with the server's environment, less every `INOUT_*` variable but `INOUT_DECISIONS_DIR` (where decisions are kept, when that isn't `~/.claude/decisions`, as in a trial InOut), plus:

| Variable | What |
| --- | --- |
| `INOUT_PLUGIN_ID` | Its id |
| `INOUT_PLUGIN_DIR` | Its folder |
| `INOUT_PLUGIN_DATA` | Its data folder |
| `INOUT_PLUGIN_API` | The API level the server speaks |
| `INOUT_SETTINGS` | InOut's settings file, for panels and space tabs, to read a setting such as `vim` as it stands. Read it, never write it |

A plugin's own settings live in InOut's `settings.json` under `plugins.<id>`, passed through untouched in `initialize` as `settings` (`{}` when there are none). The ones it declares in `[[settings]]` are rows on InOut's settings page, and each change there is saved straight away. Whenever `settings.json` changes (from the settings page or by hand), a running plugin whose `plugins.<id>` object changed is sent `settings/changed` with the whole object again, so a change applies without a restart.

What a person sees of a `text` depends on two marks. With neither, Settings, the list of changes and `inout config` say "set, not shown", and changing it can't be undone, as InOut doesn't keep the old one. Never mark a password, key or token.

| `shown` | `runs` | In Settings | Undo | When a loaded setup changes it |
| --- | --- | --- | --- | --- |
| | | "set, not shown" | no | "set, not shown" |
| yes | | The value | yes | The value |
| | yes | "set, not shown" | no | The whole new command, before they say yes |
| yes | yes | The value | yes | The whole new command, before they say yes |

```toml
[[settings]]
key = "folder"
title = "Folder for exports"
type = "text"
shown = true

[[settings]]
key = "exporter"
title = "Program that exports"
type = "text"
runs = true

[[settings]]
key = "token"
title = "Token for the export site"
type = "text"
```

A `shown` text that looks like a password, key or token is still "set, not shown".

The server's first message is `initialize`. Until the plugin answers, nothing else is sent and its own calls are refused with `-32005`. No answer in 10 s counts as a crash.

Messages to a plugin wait in a queue of their own, so a slow plugin never holds up the server or anything else. A plugin that stops reading until 1,000 messages are waiting is stopped, and that counts as a crash. The server waits 10 s for an answer to `mcp/call` (counted from Claude's call, so starting the plugin is included) and 2 s for anything else. Past that the caller gets an error ("Tally didn't answer in time") and a late answer is dropped. A plugin isn't told when Claude cancels a tool call, so the call stays open for it until that 10 s is up: it can still answer, and still type with `tab/send` under it, into tabs that Claude session opened.

A plugin that exits when it wasn't asked to, fails `initialize` or fills its queue has crashed. The server starts it again after 1 s, then after 2 s, and a third crash within five minutes of the first stops it until the server next starts. The bottom bar says so once ("Tally stopped after 3 crashes: inout plugin doctor tally"; for a built-in, "Notes stopped working after 3 crashes", as there's nothing to doctor), and the plugin's log has the reason. While it's stopped its commands say so, its tools answer Claude with the same line, and its decorations are cleared.

When the server stops (a new build, `inout restart`, quitting, or the plugin being removed) it sends `shutdown`. The plugin answers and exits. After 2 s the server sends SIGTERM, and after another 2 s SIGKILL. A new server starts plugins from scratch, so anything a plugin needs to keep belongs in its data folder. Its panels keep running, as they're tabs, unless the plugin was removed.

### Token use

`tokenUse` is InOut's setting for what is spent of the person's plan without them asking: `high`, or `low` when they want to save it. A plugin is given it in `initialize`, and in `tokenUse/changed` each time it changes. Nothing enforces it in a plugin, so one that calls a model, queues text for Claude or wakes a session goes by it itself. On `low`:

- Don't call a model unless the person has just asked for it. End a call that's going.
- Say "Off: token use is low" where they would miss what it makes.
- Keep what guards something. A check that a model makes waits for the person rather than letting it through.

The calls and tokens a day that Settings shows beside the setting are InOut's own. A plugin's calls aren't in them, and Settings says so.

## Permissions

A plugin declares its permissions in the manifest. Install lists them and asks, and asks again when an update adds one. The server checks them on every method a plugin calls and every event it would send. A method without its permission gets `-32001` naming what's missing. An event the plugin isn't allowed is never sent, and leaving it out of what `initialize` confirms is logged in the plugin's log.

| Permission | Lets a plugin |
| --- | --- |
| `tabs.read` | See tab records (name, kind, folder, project, group, Claude's state and session id), hear tab and window events, and Claude state changes. Also ask for every project, archived ones too: its name, ticket, what it's about and the repo it's the home of |
| `tabs.read-screen` | Read a tab's screen and scrollback as text |
| `tabs.write` | Open tabs, rename and move any tab, and close tabs it opened |
| `tabs.input` | Type into a tab, under the rule below |
| `tabs.type` | Ask to type into any tab with `tab/send` without `call`: the person is taken to the tab and says yes or no first |
| `tabs.decorate` | Write text on a session's row, in the Session block and in the bottom bar, in the slots its manifest declares |
| `claude.events` | Hear Claude Code's hook events with their payloads (prompts included), and say that a question a session asked in chat is settled, or is one of the plugin's own |
| `claude.tools` | Add tools to `inout mcp` and be called by Claude |
| `claude.deliver` | Leave text for a tab's Claude, which `inout hook` gives it at its next hook (see Delivering text to Claude) |
| `claude.hooks` | Run its own Claude Code hooks, which can stop a tool or send Claude back to work (see Claude Code hooks) |
| `ui.notify` | Show toasts, flag tabs and say a line in the bottom bar |
| `ui.popup` | Show a popup that takes an answer, or ask for a line of text |

Panels, spaces, lists, selections, settings, commands and keys need no permission: a plugin always has its own.

**Permissions are not a sandbox.** A plugin is an ordinary process running as the person using InOut, so it can read and write their files, use the network and run any program, InOut's own commands included. Permissions only limit what it does through this API. Installing a plugin means trusting its code the way installing any program does.

`tab/send` types text and never presses other keys. It has one more rule. A plugin can only type into a tab while it's answering a Claude's tool call: it passes `call`, the id of an `mcp/call` it has been sent and not yet answered, and the server takes that call's tab as the caller. The server then applies the same check as Claude's own `send_to_tab`, so only a tab that Claude session opened is allowed, or any session or shell when it's the main harness or a project's main agent. Nothing is typed while a permission prompt or question is up there or, in a tab that Claude didn't open, while something is half typed or a program is running in the shell. Anything refused gets `-32003` with the reason ("tab 4 wasn't opened by this session"). So a plugin can't type into a tab because of something the person did in its panel or with one of its commands.

A plugin with `tabs.type` can also type into a tab on its own, with `tab/send` and no `call`, but only once the person says yes. The window they last used goes to the tab, which can be any tab in the bar, and a popup there shows "The <name> plugin wants to type here" and the exact text. Its edge is in the needs-you colour with "InOut asks first" on its bottom edge, which a `popup/show` popup can't have. Each line break shows as ⏎ at the end of its line (a program that doesn't take pastes reads one as Enter), other control characters as symbols (␛ for ESC, ⇥ for a tab), and characters that hide or turn the text around them as �. Nothing is cut: when the window is too small to show all of it, or too narrow for the yes row to say in full whether Enter follows, `y` does nothing and its row says to make the window bigger. The choices are `n` Don't type it, highlighted first, and `y` Type it, or "Type it, then press Enter" when `enter` is set. As with any popup the keys do nothing for its first moment, so a key the person was already pressing can't answer it. `tab/send` returns `{"popup": id}` straight away, and the answer arrives later as `popup/answered`: `y` once the text has been typed, `n` for no, and `""` for Esc, the tab closing, the tab not taking input, or no answer within 10 minutes. It works like a `popup/show` popup otherwise (the prefix gets past it, the first answer from any window wins, it closes without an answer if the plugin stops), except that it waits beside the plugin's own popup on the tab rather than replacing it, and a `popup/show` title with "wants to type" in it is refused with `-32602`. Nothing is typed while a permission prompt or question is up in the tab, nor, with `enter` or a control character in `text` (a line break, say, but not a tab), while something is half typed there or a shell waits for the rest of a command, as Enter would run that too and the popup doesn't show it: `tab/send` gets `-32003` with the reason ("tab 4 has something typed and not sent, and enter would run it"). If that happens between the popup and the yes, the bottom bar says why nothing was typed and the plugin gets `""`. A plugin can have one waiting at a time: another `tab/send` while it waits gets `-32003`. It counts towards the same allowance as toasts and popups (`-32003`, "too many notifications"). Text over 2,000 characters, or no text and no `enter`, gets `-32602`, a tab that isn't in the bar `-32002`, and with no InOut window open it's `-32003`. A built-in can pass `as`, the name the popup shows ("A quick question wants to type here", with no "plugin"); any other plugin passing it gets `-32602`. With `call` the rule above applies instead, with no popup, and needs `tabs.input` (`-32001` without it).

## What a plugin can add

### Commands and keys

Each `[[commands]]` entry shows in the palette under its title, with its key beside it. Running it, from the palette or a key, sends `command/run` to the plugin, starting it first if needed. A command with `panel` set shows or hides that panel instead, and the plugin hears `panel/opened` or `panel/closed`.

A direct key is added to InOut's keymap, and works whichever block has focus. A plugin's keys, direct and after the prefix, are listed in help under PLUGIN KEYS, labelled with the command's title, and its commands are in the palette with their keys. The prefix menu shows every key after the prefix, a plugin's in the group its `group` names, else under Plugins, with its `label`. A command's id is its name in the `keys` setting, so the person using InOut can change it in Settings, under Keys, like a built-in key. In the file, `{"tally.reset": "ctrl+shift+r"}` replaces the command's direct keys and `""` takes them away. `"prefix #"` changes its key after the prefix, and `"prefix none"` takes that away. If InOut later gains a key a plugin already uses, InOut's wins and the plugin's is dropped, with a line in `server.log`, in `inout plugin doctor` and once in the bottom bar. When two plugins want the same key, the one installed first has it, after the `keys` setting is applied (so moving the first one's command to another key frees it for the second). The later one's command keeps any other key it has, and `inout plugin doctor` notes the key it lost.

`when` is one context, or a list that must all hold. A key whose `when` doesn't hold goes to the tab, as any key InOut doesn't use does.

A `[[selections]]` key works in copy mode while something is selected: it sends its command the selection as `text` in `command/run` (lines the terminal wrapped joined, as copying joins them) and `source`, the tab's running command (its program and a plain word or two, never the rest, which can hold a password) or else its name, then leaves copy mode. InOut says nothing about it itself, so the plugin says what came of it. With nothing selected the key does nothing. Copy mode's strip lists the key after its own `p pin`, with its `label`, or else the command's title in lower case.

| Context | Holds when |
| --- | --- |
| `tab.claude` | The focused tab has a Claude running in it |
| `tab.shell` | The focused tab is a shell with no Claude |
| `tab.needs-you` | The focused tab's Claude needs the person, or the tab is flagged |
| `tab.mine` | The focused tab was opened by this plugin |
| `float` | A shell or pin in the project float or the global float, or a plugin's own space tab, is showing. Not a panel, or another tab of the two floats |
| `panel.<id>.open` | That panel's float is open in this window |
| `panel.<id>.focused` | That panel has the keys, which is the same as open: a panel's float takes every key while it's up |

### Panels

A panel is a hidden tab, kind `panel`, running the panel's command in the plugin's folder. It's opened the first time it's shown and, unless `perWindow` is set, shared by every window, like a tab. It's left out of the sessions list, `list_tabs` and `tabs/list`. If its program exits the tab closes, the window closes its float and says so in the bottom bar, and showing it again starts it again. That isn't a plugin crash.

The window opens it as a float the size of the project float and the global float. It's up at once with a starting line and shows the panel's tab when the server has made it; keys typed before then are held. While it's up every key goes to it, Esc included: Esc goes to the panel's program first, and the window closes the float if it's still open 250 ms later. The command's key closes it, and so does showing another float, which closes this one. Opened over the project float or the global float, it goes back to that when it closes. A panel that was open when the window last ran isn't opened again at start-up. Whether a panel is open belongs to each window. A command or key shows it in the window it came from, and `panel/show`, `panel/hide` and `panel/focus` act on the window the person last typed in. `panel/show` with `focus` true opens it (or leaves it open). While the person types in InOut itself (the palette, help, search, or a name in a row) it waits, and opens once they've finished. It also waits while they type in an open float, or in a session with no float up, until they've stopped for 5 seconds, and then opens, over the project float or the global float, or in place of any other. What they asked for doesn't wait: a command they run, what a plugin opens from its own float or its tab in the project float or the global float, or what a program opens after they pressed Enter in the session, once they've typed nothing for a second. With a tab they've asked for still to come, it waits until they're on it. If several panels and spaces wait, only the last to ask opens. `panel/show` with `focus` false, and `panel/focus` with `focused` false, close it if it's open. If it's shut they don't open it, as a float would take the person's keys while they type: the bottom bar says the panel wants to show itself and which key opens it. `panel/hide` closes it.

A panel with `perWindow = true` gets a panel tab of its own in each window that opens it, so it can show what that window is on. Closing it in that window, or the window closing, closes that window's tab, and opening it again starts a new one. A per-window panel usually doesn't carry over a server restart: window names are handed out afresh by each server, so once the new server has loaded the plugins it closes any per-window panel whose window isn't open, and opening it starts a new one. A window that still has it open when it reconnects has it started again at once, and the new program is told the tab the last one ran in (`INOUT_PANEL_BEFORE`), so it can go on where that one was. A window that opens the panel only later, under a name another window had it with, can be given that one's tab.

A panel's environment is a tab's (`INOUT_TAB_ID`, `INOUT_SOCKET`), plus the four plugin variables above, `INOUT_PANEL_ID`, `INOUT_PANEL_WINDOW` (the window's name, set for a per-window panel only), `INOUT_PANEL_BEFORE` (see above, set only then), and InOut's theme colours as `#rrggbb` so it can match InOut's look: `INOUT_COLOUR_BACKGROUND`, `INOUT_COLOUR_SURFACE`, `INOUT_COLOUR_RAISED`, `INOUT_COLOUR_BORDER`, `INOUT_COLOUR_MUTED`, `INOUT_COLOUR_TEXT`, `INOUT_COLOUR_ACCENT`, `INOUT_COLOUR_SELECTED`, `INOUT_COLOUR_HIGHLIGHT`, `INOUT_COLOUR_RUNNING`, `INOUT_COLOUR_NEEDS_YOU`, `INOUT_COLOUR_WORKING`, `INOUT_COLOUR_DONE`, `INOUT_COLOUR_LOOK`, `INOUT_COLOUR_RED`, `INOUT_COLOUR_BUTTON`, `INOUT_COLOUR_KEY_CAP`, `INOUT_COLOUR_HOVER` (a button or the chosen row under the pointer) and `INOUT_COLOUR_HOVER_ROW` (any other row under it). Having `INOUT_SOCKET` means a panel can make the same calls any tab's program can, such as tally's `goto`.

Every tab's program starts at 80 by 24, and is given its real size (a `SIGWINCH`) once a window shows it, which can come just as it starts. Listen for that before you read the size, or read it again once you're listening. Many drawing libraries, Bubble Tea among them, do it the other way round and can miss it. So half a second after the size last changed, InOut sends a plugin's own program (a panel, a space, or a `command` tab it opened) one more `SIGWINCH`, with the size as it was. Draw again on it even when the size is the one you have.

Those are the colours as the panel starts. To follow a change while it runs, a panel (or any program in a tab) makes the call `theme-watch` and keeps the connection open: connect to `INOUT_SOCKET` and send one line, `{"type":"call","op":"theme-watch","caller":"<INOUT_TAB_ID>"}`. InOut answers with a line straight away, and with another each time a colour changes:

```json
{"type":"theme","data":{"light":false,"colours":{"accent":"#a98bff","needs_you":"#a98bff","text":"#c8c8d0"}}}
```

`colours` has all of them, by the variable's name less `INOUT_COLOUR_` in lower case. The connection ends when InOut's server restarts, so make it again after a moment. A plugin's own process subscribes to `theme/changed` rather than doing this.

### Space tabs

A space tab is a plugin's own tab that belongs to one of the person's tabs, kind `command`, running the space's command in the plugin's folder. It opens as a float the size of the project float and the global float, with the space's title on its top border, and isn't one of their tabs. A panel opens the same way. Opened over one of those two, it goes back to it when it closes. Every key but InOut's own goes to it, Esc included: a space still showing 250ms after an Esc is hidden. Its command's key or a click outside hides it too. It closes with its tab, and is left out of the sessions list, `list_tabs` and `tabs/list`. Each tab has at most one of each space.

It's started the first time it's opened for a tab: by a command with `space`, which the window runs without asking the plugin, or by `space/open`. It keeps running while the space is hidden, and across a server restart. If the machine restarted, InOut starts its program again, as it does a tab's. If its program exits it closes, like any float. When its plugin is removed or turned off, or no longer has that space, it closes, and isn't started again after a restart.

Its environment is a panel's (a tab's, the four plugin variables and the theme colours) without `INOUT_PANEL_ID`, `INOUT_PANEL_WINDOW` and `INOUT_PANEL_BEFORE`, plus `INOUT_SPACE_OWNER` (the id of the tab it belongs to) and `INOUT_SPACE_ID` (the space's id). `INOUT_SPACE_DIR`, an addition at API level 1, is the folder that tab was in when the space tab started. The program still starts in the plugin's folder, so one that works on the tab's files changes to `INOUT_SPACE_DIR` itself.

`space/open` acts on the window the person last typed in: if that window is on the tab, it opens the space tab as a float, in place of any other that's open. While the person types in InOut itself (the palette, help, search, or a name in a row) it waits, and opens once they've finished and the window is on the tab. It waits in the same way while they type in an open float or in a session, until they've stopped for 5 seconds (Enter in the session as their last key doesn't make it wait), unless the float is the plugin's own, or on its tab, and while a tab they've asked for is still to come. While a search previews another tab, it waits for them to go back to the tab the search was opened from. If they go to the other tab instead, it's started and not shown. The call still succeeds. If several spaces and panels wait, only the last to ask opens. `space/close` closes the tab's space tab of that space, if it has one.

### Permanent tabs of a float

A space with `kind = "tab"` is a tab of one of InOut's two floats rather than of one of the person's tabs. `scope` says which: `"global"` for the global float, which has one of it, or `"project"` for each project's float, which has one for each project. It comes after InOut's own tabs and before the shells, with its `icon` and `title`, and InOut draws the frame around it. It takes no `width` or `height`.

```toml
[[spaces]]
id = "decisions.overlay"
title = "Decisions"
icon = "◆"
kind = "tab"
scope = "global"
command = ["tab"]
```

(Decisions is built into InOut, so its command is the words after `inout builtin decisions`. Another plugin's starts with its program, such as `["bin/board", "tab"]`.)

A command with this `space` opens the float on the tab, or closes the float when it's already on it. The plugin itself can't open it: `space/open`, `space/close` and `space/hide` refuse it with `-32003`. A program in one of the person's tabs still can, with the `space-open` call. So can a panel or another of the plugin's pages: it gives as `caller` its own tab or the one it's shown over. InOut takes only `space-open` and `whoami` from a page as that other tab, and refuses the rest.

Its environment is a space tab's without `INOUT_SPACE_OWNER`, plus `INOUT_SPACE_SCOPE` (`global` or `project`) and, in a project's float, `INOUT_SPACE_PROJECT` (the project's id). `INOUT_SPACE_DIR` is the project's InOut folder, or the plugin's folder for a global one. It starts when it's first shown and keeps running while it's out of sight and across a server restart. It closes when the plugin is removed, turned off or updated, or stops declaring it or changes its `command`, and a project's closes when the project is archived. Its program is started again when its file, or the script its `command` gives a shell, node, python or the like, has changed since it started: about a minute after the person leaves the tab, or ten if the last key they typed there wasn't Enter. So keep what's typed in it somewhere as it's typed: InOut can't see whether something is half written. If its program stops while it shows, InOut starts it again once. If that one stops within 10 seconds the float closes.

As it belongs to no tab, it's told which one it's over: `space/shown` goes to its plugin each time a window comes to show it, and again when the plugin starts, for any window showing it then.

Every key but InOut's own goes to the program, Esc included. When Esc has nothing to close in it, the program says so with the `esc-unused` call on `INOUT_SOCKET`, and the float closes. In a panel's float, which InOut hides shortly after Esc unless its program closes it, a program that used the Esc (to leave a text box, say) says so with `esc-used`. It closes too when the program takes you to a session with the `goto` call. Its keys go in InOut's bottom bar with the `tab-hints` call rather than in the tab. `tab-hints` takes `hints` (at most 8, each a `key` and a `label` of at most 24 characters, and `press`, the key a click sends). A tab in the global float may also send `crumb`, drawn as the float's title, and `aside`, drawn at the title's far end, each one line of at most 80 characters. `about` (`{"tab": "<id>", "project": "<id>"}`, either or both) says which session or project it's showing, and InOut then draws how much that one decides by itself in the float's bottom border. A tab that sends a `crumb` has the bottom bar to itself, without the float's own hints.

### Lists

A list is dropped from the top centre of the tab area by a command with `list`, and drawn by InOut exactly like its own lists (Closed tabs, the notification list): the same box, colours and footer, moved through with the same keys (`j`/`k` or the arrows, counts, `gg`/`G`, `ctrl+u`/`ctrl+d`), and closed with Esc, a click outside it, or the prefix then the command's key again. The window drops it straight away from rows it already has, without asking the plugin.

The plugin gives the rows with `list/set`, and gives them all again whenever they change. The server keeps the latest rows of each list and sends them to every window, and to a window that connects. Each row has an `id`, `text`, `detail` (drawn muted after the text), `when` (unix seconds, drawn as InOut's lists draw times, or 0 for none), `style` (one of the decoration styles, for the text, or empty) and `project` (when set, the row shows only on that project's tabs). `new`, an addition at API level 1, draws the whole row (its time, text and detail) in the text colour, as the notifications list draws an entry not yet seen. Give the read rows of such a list `style` `muted` and they're muted whole, as seen entries are. Text and detail are cut to one line, with escape codes taken out, cut to 200 characters. `note`, an addition at API level 1, goes after the list's title the way the notifications list shows its count (`Quick questions · 2 new`): one line, escape codes taken out, at most 30 characters. Each `list/set` gives it again, and leaving it out or `""` shows the title alone. A list has at most 500 rows, each with an id of its own; anything else is refused with `-32602`. Rows are cleared when the plugin stops or is removed.

Three row fields are an addition at API level 1. `tab` (a tab id) shows the row only when the list is dropped on that tab, or on a plugin's space that belongs to it. `mark` is up to 2 cells (`📌`) drawn at the row's right edge, with escape codes taken out and anything wider cut. `markStyle` is one of the decoration styles for it, or empty for the text colour; another is refused with `-32602`. When any row that shows has a mark, every row keeps a column for one, so the marks line up. With the list's `mark_key`, a click on a row's mark picks the row with that key (and keeps the list open if the key has `stay`), while a click on the rest of the row is Enter as before.

`group`, an addition at API level 1, is one of the list's `groups` ids, and the row shows under All and that group. A row with no `group` shows only under All, and an id the list doesn't declare is refused with `-32602`. Filtering and groups happen in the window, from the rows it already has, so the plugin hears nothing until a row is picked. With nothing left showing, the list says `Nothing matches "…"` (and `in <group>`) instead of its `empty`, which is kept for a list with no rows at all.

Dropping the list sends the plugin `list/opened`, an addition at API level 1, with the tab it was dropped on, so a plugin whose rows depend on the tab can bring them up to date. The list shows the rows it already has straight away and redraws when new ones arrive. A plugin that isn't running isn't started for it.

Enter or a click on a row, or one of the list's keys, sends the plugin `list/chosen` with the row's id and the key (`enter` for Enter and a click), and closes the list unless the key has `stay`. A row that updates while the list shows keeps the highlight. `list/close` closes the list in every window showing it.

### Decorations

A plugin pushes text into a slot with `tab/decorate`, and the server keeps it and sends it to windows with the tab list.

| Slot | Where it shows | Room |
| --- | --- | --- |
| `tab.badge` | On the session's row in the sessions list, before its state and time | 6 columns per plugin |
| `tab.label` | A word after the session's state in the Session block, while its Claude isn't working. One per tab: a later plugin's label replaces an earlier one's, and clearing only clears a label the plugin still has | 8 columns |
| `strip` | At the right of the bottom bar while the tab is the open one | 40 columns per plugin |
| `topbar` | At the right of the bottom bar, whichever tab is open. The decisions plugin's is the projects list's ◆ row instead. It belongs to the window, so `tab/decorate` takes no `tab` for it | 8 columns per plugin |

Empty text clears a slot. Text is cut to one line, with escape codes taken out, then to the slot's room. The style is one of `muted`, `accent`, `needs-you`, `working`, `done` and `running`, drawn in the theme's colour of that name, so a plugin can't clash with InOut's look. Several plugins' items show in install order. Only tabs in the bar take decorations, so a float or a panel gets `-32003`. A decoration is cleared when its tab closes, or when its plugin stops or is removed.

A `topbar` item can also name `command`, one of the plugin's own commands, which runs when the item is clicked. When the bottom bar hasn't room for every plugin's text, the leftmost go first.

### Toasts, flags, popups and inputs

`toast/show` with a `tab` shows a toast in every window that isn't on that tab, titled with the tab's emoji and name and the plugin's name. Without a `tab` it shows in every window, titled with the plugin's name. A built-in's toast is titled as InOut's own are: with the tab's emoji and name alone, or "InOut" without a `tab`. `tab/flag` lights a tab up purple with the text, exactly as `inout look` does. `tab/attention` is how a plugin says a tab needs the person: with `tab` and `text` it sets it, with an empty `text` it clears it. A tab needs attention while any source has one set (the agent's look flag counts as the source `agent`, each plugin by its id), and each source clears only its own, so a plugin can't clear a flag the agent set. ctrl+shift+g, the bottom bar's waiting count and the session rows all read that one answer. A plugin's attention goes when the plugin does.

`popup/show` shows a box in every window on that tab, over the dimmed screen, and returns the popup's id straight away. Their answer arrives later as `popup/answered`, with the key they picked, or `""` for Esc. If no window is on the tab it shows when one goes there. The prefix key always gets past a popup, so the person can leave the tab without answering; the popup waits and shows again when they come back. The first answer from any window wins. At most one plugin popup waits per tab: showing another replaces it, and the replaced one is answered `""`. A popup whose plugin stops is closed without an answer.

`input/show` asks for a line of text in InOut's own text field, the one renaming a tab uses (with vim's insert and normal modes when vim mode is on), in a box dropped from the top centre of the tab area as the lists are, with the `title` on it and the field starting with `text`. It returns the input's id straight away. It shows in the window the person last typed in, if that window is on the tab; otherwise it shows when a window goes to the tab. It waits while they're typing in the session or in another plugin's float, until they've stopped for 5 seconds, or for a second after Enter. A popup waits the same way. Their answer arrives later as `input/answered`, with the `text`, or `cancelled` true (and no text) for Esc or a blank line. The prefix key always gets past it, as it does a popup; the input waits, keeping what was typed, and shows again when they come back. `command`, an addition at API level 1, is the plugin's command that asked for the input (one of its own; another is refused with `-32602`). The prefix then that command's key closes the box instead of running the command again, answered cancelled as Esc would, as the prefix then a list's key closes the list. The first answer from any window wins, and it closes in the others. Each plugin has at most one input waiting per tab: showing another replaces it, and the replaced one is answered cancelled. An input on a tab that closes is answered cancelled; one whose plugin stops is closed without an answer.

`strip/say` is InOut's own one-off line in the bottom bar, the kind that says "Pinned 1 line": in each window on the tab it shows at the bar's left end in the text colour, until the next key. A window not on the tab doesn't show it, then or later. Use it to say what came of something the person just did, such as a selection key; use the `strip` decoration for something that stays.

`toast/show`, `tab/flag`, `popup/show`, `input/show`, `strip/say` and `tab/send` without `call` share one allowance per plugin: 10 at once, then 5 a second. A call past it gets `-32003` ("too many notifications") and shows nothing, so a plugin stuck in a loop can't flood the windows, and takes minutes rather than a moment to push older entries out of the notification list. Toast, flag and strip line text is one line, with escape codes taken out, cut to 200 characters. A popup's title is one line cut to 80 characters, and its body keeps its line breaks and is cut to 2,000. A popup has at most 9 choices; more is refused with `-32602`. An input's title is one line cut to 80 characters, and its text is made one line; text over 2,000 characters is refused with `-32602`.

### Claude tools

When `inout mcp` starts it asks the server for the plugins' tools and lists them beside its own, so Claude sees tally's as `mcp__inout__tally_get`. A call goes to the plugin as `mcp/call` with the tab it came from, that tab's Claude session id (from a shell in a float it's the tab that stands in for it, with the float's own session id, so text for that session is handed back; from an agent another session started where no plugin is told of it, it's that session's tab and id), `project` (the git root's path), `projectId` (the InOut project's id, empty at the top level) and folder. The plugin's answer (MCP content, or a JSON-RPC error, or `isError: true`) reaches Claude as the tool's result. `inout mcp` reads the tool list when it starts, so a plugin installed later shows up in Claude sessions started after it, or after `/mcp` reconnects.

### Instructions for Claude

A plugin's `instructions` file is read when its manifest loads, and its text is given to Claude under a heading with the plugin's name (`## Tally`), plugins in install order. It goes one of two ways, so that a session isn't sent it twice. A Claude in a tab gets it at the start of the context `inout hook` adds on SessionStart, ahead of any delivered text, or with its next prompt or tool call if that didn't get through. Any other agent, and a Claude without that hook, gets it in the server instructions `inout mcp` sends when it starts (it asks the server through `plugin-instructions`), where Claude Code can cut it short. A Claude typed into a shell can get both. A subagent gets neither, though it can call the tools, and nor does a `claude -p` that a Claude runs in its own tab, so put a rule that has to hold for one in the tool's description or its refusal. A manifest whose file is missing, outside the plugin's folder or over 8 KiB is refused.

### Delivering text to Claude

A plugin with `claude.deliver` calls `claude/deliver` to leave text for a tab's Claude. The server holds it in memory (a restart of InOut forgets it) until `inout hook` next runs in that tab, and `inout hook` hands it to Claude at the hook it is running for. PostToolUse, UserPromptSubmit and SessionStart add it to Claude's context (`additionalContext`), after the instructions on a SessionStart. Stop doesn't take context, so there it keeps Claude going instead: the text is the reason of a block. Any other hook takes nothing, and text stays queued until one of those four comes. Several entries go out together, oldest first, separated by a blank line.

A tab holds at most 64 entries and 64 KiB of text between them. Queuing the same `id` again from the same plugin replaces the first, so a plugin can keep one entry up to date. The very same entry again (`id`, `session` and `text`, with nothing else given under that `id` since) is not handed over twice: while InOut's mod (the small add-on InOut loads into each Claude it starts in a tab) has it nothing is added, and once it has gone the reply is `"queued": false` and the plugin is sent `claude/delivered` again, with the event `again`. So a plugin that restarted can queue what it isn't sure of, and one that wants to say the same thing twice gives it a new `id`. InOut remembers the last 256 handed over for each tab, until the tab closes or InOut restarts. When a Claude session is given, only that session gets the text. Once it has been handed over the plugin is sent `claude/delivered`, and when it can't be, `claude/undelivered`. Both need no permission and go only to the plugin whose text it was.

With `visible` true the text goes to Claude as a prompt the user can see, once no turn runs, when InOut's mod is watching in that session, and by a hook as above when it isn't (not in the first 45 seconds after InOut starts, while the mod may be on its way back). The mod asks InOut for it just before giving it to Claude.

`claude/takeBack` takes an entry back. `"takenBack": true` means it was waiting and Claude won't be given it, and no `claude/undelivered` follows. `"given": true` means Claude has been given an entry with that `id`, or is being given it right now, so it can't be taken back; `claude/delivered` or `claude/undelivered` says what came of it. Both are true when newer text was waiting under an `id` whose older text went. One queued in the first 45 seconds after InOut starts counts as given, as Claude may have had it before the restart. Both false means InOut knows of none. A session whose mod is older than this counts what it has as given.

### Claude Code hooks

A plugin with `claude.hooks` can run its own program for three Claude Code events: PreToolUse, Stop and SessionStart. `inout setup` registers `inout plugin-hook` for those events beside `inout hook` (`inout setup --uninstall` takes both out), and it does the work. When the server starts it re-points both at the running `inout` if the one they name has gone, and adds `plugin-hook` where the settings have `inout hook` but not `plugin-hook` (set up before plugins had hooks), so `inout setup` needn't be run again. Where `inout hook` only hands the event to the server and never waits on a plugin, `plugin-hook` runs the plugins' programs and waits for them, up to each one's timeout.

In an InOut tab (`INOUT_TAB_ID` is set), `inout plugin-hook` reads `plugins.json` and each manifest from disk, without calling the server. It takes the plugins that are turned on and were granted `claude.hooks`, and from them each `[[claudeHooks]]` entry for the event whose `matcher` is empty or equals `tool_name`. It runs the commands at the same time, in the plugin's folder, with Claude Code's event JSON on stdin, and with `INOUT_PLUGIN_ID`, `INOUT_PLUGIN_DIR`, `INOUT_PLUGIN_DATA` (the plugin's data folder) and `INOUT_TAB_ID` set. A command still running at its timeout is killed, along with anything it started, and gives nothing. Anything it prints that isn't one JSON object is dropped, and so is the output of a command that exits with an error.

What a command may print is Claude Code's own hook output, and `plugin-hook` merges the plugins' into one:

| Event | What it uses |
| --- | --- |
| PreToolUse | `hookSpecificOutput.additionalContext` and `hookSpecificOutput.permissionDecision` of `"deny"`, with `permissionDecisionReason`, which stops the tool and gives Claude the reason |
| SessionStart | `hookSpecificOutput.additionalContext` |
| Stop | `decision` of `"block"` with `reason`, which sends Claude back to work with the reason |

The `additionalContext` of every plugin is joined with a blank line, in install order. Where two plugins deny or block, the first one in install order wins, with its reason. Anything an event doesn't use in this table is left out. `inout plugin-hook` always exits 0 and prints nothing when no plugin says anything, so a plugin that fails never holds Claude up beyond its timeout.

## The API

Plugins speak JSON-RPC 2.0 over stdin and stdout, one JSON object per line, UTF-8, with no batches. A line longer than 16 MiB is refused, and a line that isn't JSON-RPC is logged and skipped. stderr is the plugin's log.

Both sides send requests and notifications. The server's request ids are integers counting up from 1; a plugin's can be any JSON-RPC id. Tab ids are InOut's tab ids, the same as `INOUT_TAB_ID` and `list_tabs`. A `window` is an opaque name for an attached window. Wherever a param says "the tab the person was on", it's the tab in the bar that window had focused, never a float or a panel. Times are unix seconds.

Every method answers straight away and none waits on the person. A plugin may send requests before it hears the answers to earlier ones.

### Errors

The usual JSON-RPC codes (`-32700` parse error, `-32600` invalid request, `-32601` no such method, `-32602` bad params, `-32603` internal error), plus:

| Code | Means |
| --- | --- |
| `-32001` | Not permitted: the plugin lacks the permission the message names |
| `-32002` | No tab, panel, space, list, popup or input with that id |
| `-32003` | Refused by a rule: typing into a tab the session may not type into, or that has a question up, asking to type while already waiting on an answer or with no window open, closing a tab it didn't open, decorating a tab that isn't in the bar, a slot its manifest doesn't declare, too many toasts, flags, strip lines, popups and inputs at once, or a call from a plugin that isn't running |
| `-32004` | Timed out |
| `-32005` | Not initialised yet, or the API level isn't supported |

### Requests InOut sends

| Method | Params | Result |
| --- | --- | --- |
| `initialize` | `api` (the level the server speaks), `apiCompatible` (the oldest it still supports), `inout` (the build's version), `plugin` (its id), `granted` (permissions), `pluginDir`, `dataDir`, `settings` (`plugins.<id>` from `settings.json`, or `{}`), `tokenUse` (`low` or `high`, see [Token use](#token-use)), `asks` (the requests a plugin can say it answers: `claude/question`), `placed` (`true`: a tab record says who put the tab where it is, told by `placed` in it), `theme` (the panel colours, keyed by the variable's name less `INOUT_COLOUR_`, in lower case: `accent`, `needs_you`) | `api` (the level it'll speak), `subscribe` (event names), `answers` (optional: those of `asks` it answers) |
| `mcp/call` | `tool`, `args`, `tab`, `session` (the Claude session id), `project`, `projectId`, `cwd` | `content` (MCP content items, as in a `tools/call` result), `isError` |
| `claude/question` | `tab`, `session`, `cwd`, `transcriptPath`, `promptId` (Claude Code's id for the turn's prompt, left out when it gave none), `question` (what was found), `replyEnd` (the reply's last 4,000 characters), `float` | `taken` (true when the question is the plugin's own, so InOut doesn't count the session as needing the person for it) |
| `shutdown` | none | `null`, then the plugin exits |

`claude/question` goes only to a running plugin that listed it in `answers` and has `claude.events`. InOut sends it when the reply that ended a turn [asks the person something](sessions.md#a-question-in-a-reply), once every plugin's Stop hook has run and only if none sent Claude back. The plugin has 2 seconds. No answer by then, or an error, counts as `false`.

### Notifications InOut sends

The first thirteen are about the plugin's own commands, panels, popups, lists, inputs, delivered text and settings, the token use setting, and how much sessions decide. They need no permission, aren't subscribed to, and only go to the plugin they're about. The rest are events: a plugin names the ones it wants in its `initialize` answer, and gets them only with the permission (`theme/changed` needs none).

| Method | Params | Needs |
| --- | --- | --- |
| `command/run` | `command`, `tab` (the tab the person was on), `window`, from a selection key `text` (the selection) and `source` (where it came from), and from the palette's typed row `text` (what was typed) and `ask` (as in `list/chosen`: today only for a quick question). When an agent runs it, `tab` is that agent's tab, `window` is empty and `text` is what `agentsText` asked for | none |
| `panel/opened` | `panel`, `tab` (the tab they are on in that window, under any float), `window` | none |
| `panel/closed` | `panel`, `window` | none |
| `panel/focused` | `panel`, `window`, `focused` (true or false) | none |
| `popup/answered` | `popup`, `choice` (the key they picked, or `""` for Esc), `tab` | none |
| `list/chosen` | `list`, `row` (the row's id), `key` (`enter` for Enter or a click, or one of the list's keys), `tab` (the tab the person was on, or a float's own tab when the list was opened from that), `window`, `ask` (only when the window is waiting for a tab, which today it is for InOut's own list of quick questions: give it back in `tab/goto`) | none |
| `list/opened` | `list`, `tab` (as in `list/chosen`), `window` (empty when an agent is reading the list) | none |
| `input/answered` | `input`, `text` (what they typed, or `""`), `cancelled` (true for Esc or a blank line, and when replaced or its tab closed), `tab`, `ask` (as in `list/chosen`: today only for a quick question) | none |
| `claude/delivered` | `tab`, `session` (the Claude session that got it), `ids` (this plugin's entries that went), `event` (the hook: `postToolUse`, `userPromptSubmit`, `sessionStart` or `stop`; `prompt` when it went as a prompt; `again` when it had gone before and was queued again) | none |
| `claude/undelivered` | `tab`, `ids`, `reason` (`closed`: the tab closed with them waiting. `session`: they were queued for a different Claude session than the one now in the tab, so they are handed back and dropped. `dropped`: Claude didn't take them, so they can be queued again) | none |
| `settings/changed` | `settings` (its whole `plugins.<id>` object from `settings.json`, as in `initialize`) | none |
| `tokenUse/changed` | `tokenUse` (`low` or `high`) | none |
| `decides/set` | `project` or `tab` (one of them), `step` (1 to 4, or 0 for the project's or the default again) | none |
| `theme/changed` | `theme` (every colour, as in `initialize`), `light` (true for dark words on a light background) | none |
| `tab/opened` | `tab` (a tab record) | `tabs.read` |
| `tab/changed` | `tab` (a tab record) | `tabs.read` |
| `tab/closed` | `id` | `tabs.read` |
| `window/focus` | `window`, `tab` (the tab the window moved to, under any float) | `tabs.read` |
| `space/shown` | `space`, `window`, `tab` (the tab under the float, `""` with nothing open), `projectId` (`""` for a global one), and `arg`, `argProject` and `argRepo` when it was opened on something | `tabs.read` |
| `claude/state` | `tab`, `session`, `state` (`working`, `needs_you`, `done`, `error` for a turn that stopped without finishing, `paused` for one the user stopped), `since`, `float` | `tabs.read` |
| `claude/sessionStart`, `claude/userPromptSubmit`, `claude/notification`, `claude/postToolUse`, `claude/stop`, `claude/sessionEnd` | `tab`, `session`, `cwd`, `transcriptPath`, `float`, and the hook's own fields (`prompt`, `message`, `reason`, `model`, `toolName`, `toolSummary` (a file's name, or for a command what Claude says it does, else only the name of the program it starts), and `source` on `claude/sessionStart`: `startup`, `resume`, `clear` or `compact`) | `claude.events` |

Events come in the order they happen for each tab, with no promise of order between tabs. `tab/changed` can come often, so treat it as "look again", not something to count. Screen output is never an event: a plugin that wants a tab's text asks with `tab/read`. A Claude in a shell in a float is reported as its tab's, with `float` the shell's id (left out for the tab's own Claude), and a Claude in a panel isn't reported at all. A float's own shell belongs to no tab: its Claude is reported as the project's main agent's, or the main harness's for a global shell, with `float` the shell's id, and isn't reported at all when there's neither. A tool call from a shell with neither is refused before it reaches the plugin.

### Methods a plugin calls

| Method | Params | Result | Needs |
| --- | --- | --- | --- |
| `tabs/list` | none | tab records, in bar order | `tabs.read` |
| `tab/get` | `tab` | a tab record | `tabs.read` |
| `tab/read` | `tab`, `lines` (50 unless given, at most 500) | `text` | `tabs.read-screen` |
| `tab/links` | `tab` | `links`: a list of `{text, kind, line, row}` for every link in the tab's scrollback and screen, oldest first, each once at its last appearance (text links and OSC 8 hyperlink targets are placed by the row they were last seen on). Of the OSC 8 targets, `http` and `https` come as they are and a `file://` target on this machine (no host, or `localhost`) comes as its decoded path with `kind` `file`; any other target is left out. `kind` is `pull request`, `artifact`, `web` or `file`; `line` is the number after a file path (0 when none); `row` is the line it was found on, counting from the top of the scrollback, with wrapped rows joined | `tabs.read-screen` |
| `tab/open` | `kind` (`shell`, `claude`, `command`), `cwd`, `name`, `argv` (for `command`), `prompt` (for `claude`), `resume` (for `claude`: a session id, letters, digits and `-`; the tab runs `claude --resume <id>`, then `-- <prompt>` when `prompt` is given too), `claude` (for `claude`: `appendSystemPrompt`, `addDirs`, absolute folders, and `model`, letters, digits, `-` and `.`; the tab runs `claude --append-system-prompt=<s> --add-dir <d>... --model <m> -- <prompt>`, and gets them again whenever its Claude is resumed after a reload or a restart), `group`, `after` (a tab id: the new tab goes right after it, in its project), `first` (`true` keeps the tab first among its project's tabs, at the root, after the project's forum; several such tabs go by their places in the bar, so `tab/update` `position` 1 puts one first of them) | `tab` (its id) | `tabs.write` |
| `tab/update` | `tab`, and any of `name`, `group`, `position` (1-based in the bar), `note` (a note id, `YYYYMMDD-xxxx`, which another tab with it loses, or `""` for none) | `null` | `tabs.write` |
| `tab/goto` | `tab`, `ask` (optional, from `list/chosen`, `input/answered` or `command/run`) | `null` | `tabs.write` |
| `tab/notes` | `tab` | `path` (its notes file, made if it isn't there, as `notes_path` does) | `tabs.read` |
| `tab/close` | `tab` (one this plugin opened) | `null` | `tabs.write` |
| `tab/send` | `tab`, `text`, `enter` (press Enter after it), `call` (the id of the `mcp/call` it's answering), `as` (a built-in only: the name its popup shows) | `null`, or without `call` `popup` (the id of the popup asking the person) | `tabs.input`, or `tabs.type` without `call` |
| `tab/decorate` | `tab` (left out for `topbar`), `slot`, `text`, `style`, `command` (`topbar` only, optional) | `null` | `tabs.decorate` |
| `toast/show` | `tab` (what it's about, optional), `text` | `null` | `ui.notify` |
| `tab/flag` | `tab`, `text` | `null` | `ui.notify` |
| `tab/attention` | `tab`, `text` (empty clears), `mark` (optional: one character for its row, `◇` when left out), `about` (optional: what the tab's session can't go on without, oldest first, each an `id` and a `title`. A card says so until the person dismisses it. An `id` is the same for the same thing and never used again, and the list can change while `text` stays) | `null` | `ui.notify` |
| `decides/steps` | `projects` and `tabs` (each a map of an id to its own step), `default` (the step of the rest), `kept` (a map of a tab's id to `moved` or `started`, for one whose step was kept because an agent put it where it is, or `unknown` when nobody knows who did). All of it each time. Steps are 1 (decides nothing) to 4 (everything it can). Only the Decisions plugin may | `null` | `ui.notify` |
| `strip/say` | `tab`, `text` | `null` | `ui.notify` |
| `claude/deliver` | `tab`, `id`, `text`, `session` (optional: only that Claude session gets it), `visible` (optional: as a prompt) | `{"queued": true, "watching": false}`. `queued` is `false` when Claude had it already, and `watching` is `true` when InOut's mod in that session has it | `claude.deliver` |
| `claude/takeBack` | `tab`, `id` | `{"takenBack": true, "given": false}` | `claude.deliver` |
| `claude/questionSettled` | `tab`, `session` (optional: only what that Claude session asked) | `{}` | `claude.events` |
| `popup/show` | `tab`, `title`, `body`, `choices` (one or more, each a `key` of its own and a `label`) | `popup` (its id) | `ui.popup` |
| `input/show` | `tab`, `title`, `text` (what the field starts with), `command` (optional: the command whose key closes it) | `input` (its id) | `ui.popup` |
| `panel/show` | `panel`, `focus` (true to give it the keys) | `null` | none (its own) |
| `panel/hide` | `panel` | `null` | none (its own) |
| `panel/focus` | `panel`, `focused` | `null` | none (its own) |
| `dock/size` | `panel`, `window`, `rows`, `tab` (the session tab they are for), optional `focus` (enter after a jump the person asked for; ignored otherwise), `keep` (it always has a line, so its box stays while the plugin is asked or started again) and `why` (what has just gone from under the person's keys) | `null` | none (its own) |
| `dock/leave` | `panel`, `window`, `why` (optional) | `null` | none (its own) |
| `dock/card` | `panel`, `window`, `tab`, `text` (one line to a row, empty for none) | `null` | none (its own) |
| `space/open` | `tab`, `space` | `null` | none (its own) |
| `space/close` | `tab`, `space` | `null` | none (its own) |
| `space/hide` | `tab`, `space` | `null` | none (its own) |
| `list/set` | `list`, `rows` (each `id`, `text`, `detail`, `when`, `style`, `project`, `new`, `tab`, `mark`, `markStyle`, `group`), `note` (optional: shown after the list's title) | `null` | none (its own) |
| `list/close` | `list` | `null` | none (its own) |
| `log` | `level` (`info`, `warn`, `error`), `text` | `null` | none |

`list/set` and `list/close` fail with `-32002` for a list that isn't the plugin's.

`space/open` and `space/close` take a tab in the bar, not a float. `space/open` fails with `-32002` for a tab that isn't in the bar or a space that isn't the plugin's, and `-32003` when its program can't be started.

`space/hide` hides a popover that shows and gives the keys back to the tab it was opened over. Its program keeps running, and gets a focus-out. It fails with `-32002` for a space that isn't the plugin's own popover, or a popover that isn't open on that tab.

`claude/deliver` takes a float's id to mean its tab. A shell in a float that belongs to no tab has none, so its id is refused. It fails with `-32002` (`no tab <tab>`), `-32602` (`give an id`, `give some text`, or the text is a command, starting with `/` or `!`, with characters in it that don't show; `tab/open` refuses such a `prompt` too) or `-32003` (`<tab>'s queue is full`, past 64 entries or 64 KiB for the tab).

Characters that don't show are taken out of everything else a plugin says to a session, with a note of how many. What the person typed in the plugin's own box (`input/show`) goes as they typed it. ["Words that don't show"](commands.md#words-that-dont-show) says which characters those are.

`tab/goto` takes the window the person last typed in to the tab, as `inout goto` does, and fails with `-32003` when no window is open. With the `ask` that a `list/chosen`, `input/answered` or `command/run` gave, it takes the window that came from, and what the person has typed there since goes to that tab. The window waits up to 10 seconds for it, so when no tab comes of it, call it with that `ask` and an empty `tab`. `tab/notes` takes a float's id to mean its tab.

A tab record, in the events and methods above, is `id`, `number` (the number the window shows for it: its place in its own project's list, or the top level's, so it repeats across projects; 0 when the window shows none for it, as for a harness, a forum, a board and notes, which are told by `role`, `key` and `kind`, or when it isn't in the bar), `order` (its place among all the bar's tabs, unique, for sorting by; 0 when it isn't in the bar), `name`, `kind`, `cwd`, `project`, `group`, `parent`, `state` (Claude's, or empty), `session` (Claude's session id), `since`, `floatOf`, `panelOf`, `note` (its note's id, or empty), `look` (the text its purple flag shows, or empty) and `mine` (this plugin opened it), then `projectId`, `projectName`, `repo`, `role` and `key`, then `asked`, `shown` and `spaces`.

`placed` and `reopened` are an addition at API level 1 too. `placed` says who put the tab in its project: `how`, `by`, `was` (for `moved`, the project it was moved from) and `at` (in milliseconds, and always later for a later one). `how` is `user` when the person opened, reopened or moved it, or typed `claude` in a shell; `moved` or `started` when an agent did, with its session's tab in `by`, or a shell's when its Claude has ended or InOut knows only that somebody else typed there; and `plugin` when a plugin opened it, with the plugin's id in `by`. An `at` of 1 is a tab from before InOut kept this, so nobody has just done it. With no `placed`, InOut doesn't know who did, so don't take it for the person. An older InOut left it out when the person did, and doesn't send `placed` in `initialize`. It comes in the same `tab/changed` as the new `projectId`. `reopened` is the id of the closed tab this one was brought back from.

InOut sends `decides/set` only when the person moved the slider or said yes to an agent asking. The plugin keeps the step and says it again with `decides/steps`, which is what the slider shows.

`projectId`, `projectName`, `repo`, `role` and `key` are an addition at API level 1 (an older plugin ignores them). `projectId` and `projectName` are the InOut project the tab belongs to, both empty for a tab at the top level, and `role` and `key` are the tab's role and key within that project, empty outside one. `repo` is the git root's path. `project` is that same path, as it always was, and wasn't renamed to the InOut project because plugins already read it as the git root. To group by InOut project use `projectId`.

`asked` is an addition at API level 1 too: what the session [asked the person in its reply](sessions.md#a-question-in-a-reply) and nobody has answered, or empty. Its `state` is still what Claude itself is doing: `done` as a rule, as it's at its prompt, or `working` in a turn it started by itself.

`shown` is an addition at API level 1 too: `true` while a window is on the tab, or on a float over it, in `tabs/list`, `tab/get` and the tab events. In a split, only the pane with the keys counts. It changes without a `tab/changed`: `window/focus` says when a window moves.

`spaces` is an addition at API level 1 too: the ids of the plugin's own space tabs the tab has open (`["notes.notes"]`), or `[]`. Another plugin's space tabs aren't in it. A space tab opening or closing sends `tab/changed` for its tab.

What a few messages look like:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"api":1,"apiCompatible":1,"inout":"0.1.0","plugin":"tally","granted":["tabs.read","tabs.decorate","claude.events"],"pluginDir":"/home/sam/.local/share/inout/plugins/tally","dataDir":"/home/sam/.local/share/inout/plugin-data/tally","settings":{},"theme":{"accent":"#a98bff"}}}
{"jsonrpc":"2.0","id":1,"result":{"api":1,"subscribe":["claude/stop","tab/closed"]}}
{"jsonrpc":"2.0","method":"claude/stop","params":{"tab":"3f9a1c2e7b4d6a08","session":"<id>","cwd":"/home/sam/inout"}}
{"jsonrpc":"2.0","id":7,"method":"tab/decorate","params":{"tab":"3f9a1c2e7b4d6a08","slot":"tab.badge","text":"#4","style":"muted"}}
{"jsonrpc":"2.0","id":7,"result":null}
```

## API levels

The API has an integer level, the way Neovim's `api_level` works. A manifest's `api` is the lowest level the plugin needs. The server supports a range, from `apiCompatible` to `api` in `initialize` (both 1 for now), and refuses a plugin outside it, saying which levels it supports. InOut's own version has nothing to do with it.

Adding a method, a notification, a field or a permission doesn't raise the level, so a plugin must ignore fields and notifications it doesn't know. Removing anything, or changing what something means, raises it. A test checks the table below against what the server serves and sends, both ways.

### Level 1

| Name | Kind | Needs |
| --- | --- | --- |
| `initialize` | request InOut sends | |
| `claude/question` | request InOut sends | `claude.events`, and to be in `answers` |
| `mcp/call` | request InOut sends | `claude.tools` (for it to have tools) |
| `shutdown` | request InOut sends | |
| `command/run` | notification about its own | none |
| `panel/opened` | notification about its own | none |
| `panel/closed` | notification about its own | none |
| `panel/focused` | notification about its own | none |
| `popup/answered` | notification about its own | none |
| `list/chosen` | notification about its own | none |
| `list/opened` | notification about its own | none |
| `input/answered` | notification about its own | none |
| `claude/delivered` | notification about its own | none |
| `claude/undelivered` | notification about its own | none |
| `settings/changed` | notification about its own | none |
| `tokenUse/changed` | notification about its own | none |
| `decides/set` | notification about its own | none |
| `theme/changed` | event | none |
| `tab/opened` | event | `tabs.read` |
| `tab/changed` | event | `tabs.read` |
| `tab/closed` | event | `tabs.read` |
| `window/focus` | event | `tabs.read` |
| `space/shown` | event about its own | `tabs.read` |
| `claude/state` | event | `tabs.read` |
| `claude/sessionStart` | event | `claude.events` |
| `claude/userPromptSubmit` | event | `claude.events` |
| `claude/notification` | event | `claude.events` |
| `claude/postToolUse` | event | `claude.events` |
| `claude/stop` | event | `claude.events` |
| `claude/sessionEnd` | event | `claude.events` |
| `tabs/list` | method | `tabs.read` |
| `tab/get` | method | `tabs.read` |
| `tab/read` | method | `tabs.read-screen` |
| `tab/links` | method | `tabs.read-screen` |
| `tab/open` | method | `tabs.write` |
| `tab/update` | method | `tabs.write` |
| `tab/goto` | method | `tabs.write` |
| `tab/notes` | method | `tabs.read` |
| `tab/close` | method | `tabs.write` |
| `tab/send` | method | `tabs.input` (or `tabs.type`) |
| `tab/decorate` | method | `tabs.decorate` |
| `toast/show` | method | `ui.notify` |
| `tab/flag` | method | `ui.notify` |
| `decides/steps` | method | `ui.notify` |
| `tab/attention` | method | `ui.notify` |
| `strip/say` | method | `ui.notify` |
| `claude/deliver` | method | `claude.deliver` |
| `claude/takeBack` | method | `claude.deliver` |
| `claude/questionSettled` | method | `claude.events` |
| `popup/show` | method | `ui.popup` |
| `input/show` | method | `ui.popup` |
| `panel/show` | method | none |
| `panel/hide` | method | none |
| `panel/focus` | method | none |
| `dock/size` | method | none |
| `dock/leave` | method | none |
| `dock/card` | method | none |
| `space/open` | method | none |
| `space/close` | method | none |
| `space/hide` | method | none |
| `list/set` | method | none |
| `list/close` | method | none |
| `log` | method | none |

The slots (`tab.badge`, `tab.label`, `strip`, `topbar`), the styles, the `when` contexts and the permissions in this document are also level 1.

## Built-in plugins

InOut can carry plugins of its own, compiled into the binary. Their manifest is embedded, with no `[run]` table, and their process is the `inout` binary itself started as `inout builtin <id>`. They go through the same host, the same JSON-RPC and the same permission checks as any plugin, so a crash in one still can't take the server down. Their permissions are granted without asking, `inout plugin list` shows them as built in, and they can't be removed, only turned off, with `inout plugin off <id>`. A built-in can have other programs besides its main process, each run as `inout builtin <id> <program> [args]`. In its manifest, a space's or panel's `command` is the words after `inout builtin <id>`: `["record"]` runs `inout builtin <id> record`. Ids starting `builtin-` are kept for them, so a plugin can't be installed under one, and nor can a plugin take a built-in's id. The first is `notes`: a project's notes, Claude's record of each session, and quick questions. Its manifest, `internal/builtin/notes/inout-plugin.toml`, is the fullest example of lists, selections, settings and `tab.label`. The second is `links`: every link seen in a tab (web links, pull requests, artifacts and files that exist), opened from a list with the prefix then `l`, filtered by typing, split into URLs and Files with `tab`, and pinned with `ctrl+p`. It reads the tab's links with `tab/links` and, in a Claude tab, Claude's transcript. Its manifest, `internal/builtin/links/inout-plugin.toml`, is the smallest example of a list with a `mark_key`, `filter`, `groups` and a space tab. The third is `improvements` (Weekly suggestions): what the latest weekly run suggests changing in your instruction files, to accept or reject, opened with the prefix then `I`. Its manifest, `internal/builtin/improvements/inout-plugin.toml`, is the smallest example of a tab in the global float. The fourth is `decisions`: Claude's questions and decisions, for you to answer in a strip under the session or in the global float. Its manifest, `internal/builtin/decisions/inout-plugin.toml`, is the fullest example of Claude tools, Claude hooks and `instructions`.

A built-in's Claude hooks are commands of its own in the same way: `["hook"]` runs `inout builtin <id> hook`. The files its manifest names, its tools' `inputSchema`s and its `instructions`, are embedded beside the manifest.

When a plugin that was installed becomes a built-in with the same id, the built-in runs in its place and the installed copy never starts, whatever `plugins.json` still says of it. Its data folder is the same, and one that was off stays off.

## Tally, the worked example

Tally counts Claude's turns on each tab. It's small enough to read in one sitting and uses most kinds of contribution, so it's the place to start a new plugin from. It's its own Go module (`go test ./...` at the root doesn't reach it), and `make build` and `make test` build and test it too. To try it: `inout plugin install ./plugins/tally`.

| What | How tally uses it |
| --- | --- |
| Activation | `event:claude/stop`, so it starts the first time any Claude finishes a turn |
| Events | `claude/stop` adds one to the tab's count, `tab/closed` forgets the tab, and `window/focus` and `panel/opened` tell its panel which tab the person is on |
| Decorations | `tab.badge` shows `#4` on Claude tabs, and `strip` shows "4 turns · prefix T resets" on the focused one ("1 turn" for one) |
| Commands | "Tally: reset this tab" (`when = "tab.claude"`), "Tally: show panel" (`panel = "tally"`) and "Peek at turn counts" (`space = "tally.peek"`) |
| Keys | `prefix T` resets, `ctrl+shift+y` shows the panel and `ctrl+alt+y` shows the counts in a popover |
| Popup | Reset asks "Reset the count for this tab?" with `y` and `n` |
| Claude tools | `tally_get` answers how many turns this tab has had. `tally_send` types "4 turns so far" into a tab, which the server allows only for a tab that Claude could type into itself |
| Toast | When a tab reaches 20 turns |
| Panel | `tally pane`, a Bubble Tea list of every Claude tab and its count in InOut's colours, `j`/`k` to move and Enter to go to the tab through `INOUT_SOCKET`'s `goto` call |
| Space | `tally.peek`, a popover with the counts, 40 columns by 8 rows |
| Permissions | Nine of the twelve: not `tabs.type`, `claude.deliver` or `claude.hooks` |
| Data on disk | Counts in `counts.json` in its data folder, so they survive a server restart. At start it puts back the badges of tabs that are still open and forgets the rest |

`serve.go` is the plugin's main process. Its `handle` never waits on InOut: events go through a queue handled in order, and tool calls each get a goroutine, as `tally_send` makes a request of its own (`tab/send`) while it answers one. That pattern is worth copying, since a plugin that blocks its reading loop on a request to InOut will never read the answer.
