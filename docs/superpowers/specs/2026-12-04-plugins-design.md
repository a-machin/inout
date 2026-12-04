# InOut plugins design

This document outlines InOut's plugin system, the stage that sits between stage 2 (Claude-aware) and stage 3 (Finding your way around) in `docs/roadmap.md`. It covers the plugin host in the server, the manifest, installing, how a plugin is started and restarted, the API a plugin talks to InOut through, permissions, everything a plugin can add, the `inout plugin` commands and one example plugin in the repo. It's written for a builder to plan from.

The research behind it is `docs/superpowers/research/2026-12-04-plugin-systems.md`. Its option A is the architecture used here: the server starts each plugin as its own process and talks JSON-RPC 2.0 to it over the plugin's stdin and stdout. Read the research for why, and for how VS Code, Zed, WezTerm, Neovim, Zellij, tmux and kitty do it.

The decisions plugin itself, and its redesign, are not part of this stage. A wants to redesign it together. This stage makes sure the host can carry it, checked on paper against the research's draft manifest (see "The decisions plugin on paper").

## Why

The roadmap moved plugins ahead of stage 3 so decisions, notes and Asks get built once as plugins rather than moved out later. A asked for InOut to be "highly pluggable", with plugins "described by manifest files" following common practice, each running in its own process. The decisions mod (today a Claude Code mod in `~/claude-decisions`) is the first real plugin, so the host has to be able to give it a pane, counts on tabs, Claude tools and a way to hear what Claude is doing.

## Goals

- A plugin can add commands to the palette, keys (direct, and after the prefix), a panel docked down the right, text on tab-bar rows and the strip, Claude tools through `inout mcp`, toasts and popups, and hear tab, window and Claude events, without InOut changing.
- What a plugin adds is known from its manifest before it runs, so the palette, key popup and help list it, and clashes are found at install rather than at runtime.
- A broken plugin can't take InOut down, freeze a window or hold up a Claude.
- A plugin can be written in any language. JSON-RPC over stdio is what LSP and MCP use, so A and Claude already read it daily.
- Built-in features that later become plugins (Notes, Asks) use the same API.

## Non-goals

- A registry or anything like a marketplace. InOut is A's own tool. Plugins install from a folder or a git URL at a tag.
- A sandbox. A plugin is an ordinary process with A's rights (see Permissions).
- Plugins drawing inside InOut's own screen areas (the tab bar, the strip) beyond the text slots below. A plugin's own UI is a terminal program in its panel.
- The decisions plugin and its redesign.
- Answers going back to Claude through anything other than typing into its tab (see Decided, call 6).

## Decided

A decided on 3 December that the plugin system comes before stage 3, that plugins run in their own process, that each is described by a manifest file, and that the decisions mod moves in as the first plugin and gets redesigned on the way. The research's option A (the server as the only host, JSON-RPC 2.0 over each plugin's stdio, an integer API level, permissions declared in the manifest and enforced by the server) is the chosen architecture.

The research left seven open questions. A was away, so these are Claude's calls, for A to confirm:

| Question | Answer | Why |
| --- | --- | --- |
| 1. Manifest format | TOML, in `inout-plugin.toml` at the plugin's root. Claude's call, A to confirm | Manifests are written by hand and want comments, and Zed (`extension.toml`) and Cargo do the same |
| 2. Do plugins outlive a server restart? | No. Plugins restart with the server, and anything a plugin needs to keep goes on disk in its data folder. Claude's call, A to confirm | Surviving would mean holder-style processes and reconnecting, which is a lot of work for plugins that keep their state in files anyway |
| 3. Terminal panels or host-drawn ones? | Terminal panels first: a panel is a hidden holder-backed tab, like a floating terminal, and InOut passes its theme colours in the panel's environment. Claude's call, A to confirm | Far less to build, a Bubble Tea UI just works, and the colours in the environment let it match InOut's look |
| 4. How far does `when` go? | A small fixed set of contexts, not an expression language. Claude's call, A to confirm | The decisions plugin needs two or three; VS Code's language is a lot to build and test |
| 5. Can plugins add keys after the prefix? | Yes, shown in a "Plugins" group of the key popup. A plugin's key never takes one InOut or another plugin already uses: install asks A for a different key (see Installing). A, 4 December: plugins say which keys they want, and where one overlaps A's, A reassigns it | The prefix is where InOut's less common actions live, and a plugin's are the same kind of thing |
| 6. Answers back to Claude | Left to the decisions plugin's redesign. The host offers typing into a tab, under A's existing `mayTouch` rule, and nothing more yet. Claude's call, A to confirm | Anything more direct (through the hook, say) depends on what the redesign wants |
| 7. Built-ins as plugins | Built-ins (Notes, Asks in later stages) run through the same plugin API from the same binary, like Zellij's built-ins. Claude's call, A to confirm | One API to keep honest, and the built-ins prove it works |

Also Claude's calls, for A to confirm (each one is "Claude's call, A to confirm"):

| What | Answer | Why |
| --- | --- | --- |
| Where plugins come from | No registry. `inout plugin install` takes a folder or a git URL at a tag, and a lockfile records the exact commit of each | InOut is A's own tool, and a pinned commit means an update never arrives unasked |
| Crashes | A crashed plugin restarts with backoff. Three crashes in five minutes stops it until the server next starts, with a line in the strip and the reason in `server.log` | A plugin that keeps dying shouldn't fill the log or the strip forever |
| Permissions | Declared, granted at install and enforced on every call and event. They are not a sandbox: the process has A's rights, and the README says so plainly | The server is the one place every call passes through, and calling it a sandbox would be untrue |
| The draw path | Nothing a window draws waits on a plugin. Plugins push values (decorations, strip text) which the server keeps and sends with the tab list | WezTerm's synchronous tab-title hook freezes its window when a plugin is slow |
| Typing into a tab | `tab/send` only reaches tabs A's `mayTouch` rule already allows, for a Claude whose tool call the plugin is answering. The rule stays exactly as it is. Typing into the tab A was on when A acted is not built this stage; it's written up under Open Questions as a proposal for the decisions plugin's redesign | It widens a rule A set, so it's A's to decide, with the redesign in front of them |
| Building at install | Yes: `build.command` runs at install, after a y/n that shows the exact command, as Zed and vim-plug do. A plugin may ship a prebuilt binary instead and leave `build.command` out | A git-URL install on another Mac needs a binary for that Mac, and showing the command first means nothing runs unseen |
| The TOML library | `github.com/BurntSushi/toml` | It's the standard Go TOML library, and InOut's dependencies are InOut's to choose |
| Docking | One thing docked down the right at a time: docked help or one plugin panel, each replacing the other. Side by side is a later change | Keeps the app's layout as it is today, and the decisions pane only needs one |

## How it fits together

InOut is one binary that runs as holders, the server, the app and commands (see the overall spec). Plugins add a fifth kind of process, started and watched by the server:

- **The plugin host** is new code in the server (`internal/plugin`): it reads manifests, keeps the contribution lists, starts and restarts plugin processes, speaks JSON-RPC to each one, and checks permissions on every message.
- **A plugin process** is whatever the manifest's `run.command` names, started in the plugin's folder with stdin and stdout piped to the server and stderr going to its own log file. One process per plugin. The server is its only connection to InOut.
- **A plugin panel** is a hidden tab the server opens through a holder, the same as a floating terminal, running the command the manifest's panel names. It's a terminal program like any other tab's, so it survives the app closing and a server restart (the plugin's main process doesn't, see Lifecycle). The panel and its plugin's main process talk to each other however the plugin likes, typically a socket in the plugin's data folder.
- **The app** gets each plugin's commands, keys and panels from the server, and decoration text with each tab in the tab list. It sends a command to the server when A runs one and moves on. It never waits on a plugin.
- **`inout mcp`** asks the server for the plugins' Claude tools when it starts, lists them beside its own, and passes a call to the server, which hands it to the plugin.

So a key A presses for a plugin goes: app (keymap lookup) to server (`command` message) to plugin (`command/run` notification). A Claude tool call goes: Claude to `inout mcp` to server (`plugin-tool` call) to plugin (`mcp/call` request) and back the same way.

## The manifest

`inout-plugin.toml` at the root of the plugin's folder. The server reads it without running the plugin. Every path in it is relative to the plugin's folder.

A cut-down version of the example plugin's (the full one adds the panel, the other commands and keys, and all ten permissions):

```toml
# inout-plugin.toml
schema = 1                          # this file's format
id = "tally"
name = "Tally"
version = "0.1.0"                   # the plugin's own version, semver
description = "Counts Claude's turns on each tab"
api = 1                             # lowest plugin API level it needs

activation = ["event:claude/stop"]  # start the first time any Claude finishes a turn
permissions = ["tabs.read", "tabs.decorate", "claude.events", "claude.tools", "ui.notify"]

[run]
command = ["bin/tally", "serve"]

[build]
command = ["go", "build", "-o", "bin/tally", "."]

[[commands]]
id = "tally.reset"
title = "Tally: reset this tab"
when = "tab.claude"

[[keys]]
key = "prefix T"
command = "tally.reset"

[[decorations]]
slot = "tab.badge"
```

### Schema

| Field | Type | Required | What |
| --- | --- | --- | --- |
| `schema` | integer | yes | The manifest format's version. `1` for now. A manifest with a schema the server doesn't know is refused, saying which it knows |
| `id` | string | yes | Lowercase letters, digits and `-`, starting with a letter, at most 32 characters. Unique across installed plugins. Used in paths, command ids and tool names |
| `name` | string | yes | Shown in `inout plugin list`, the palette and errors |
| `version` | string | yes | The plugin's own version, semver. InOut shows it but doesn't compare it to anything |
| `description` | string | no | One line, shown in `inout plugin list` |
| `authors` | list of strings | no | |
| `repository` | string | no | Where it lives. Information only |
| `api` | integer | yes | The lowest plugin API level it needs (see API levels) |
| `activation` | list of strings | no | What starts it: `startup`, `command:<id>`, `panel:<id>`, `tool:<name>`, `event:<name>`. Its own commands, panels and tools start it without being listed. Leaving it out means it starts only for those |
| `permissions` | list of strings | no | What it may do through InOut (see Permissions). Each one is asked about at install |
| `run.command` | list of strings | yes | The program and its arguments. A relative first element is looked up in the plugin's folder, anything else on `PATH` |
| `run.env` | table of strings | no | Extra environment for the process |
| `build.command` | list of strings | no | Run once in the plugin's folder at install and on update, after A agrees to it. Its output goes to the install's output |
| `[[commands]]` | array | no | Commands it adds to the palette |
| `commands.id` | string | yes | The plugin's `id`, or `<id>.<name>`. Also the name A uses for it in the `keys` setting |
| `commands.title` | string | yes | What the palette shows. Start it with the plugin's name ("Tally: reset this tab") |
| `commands.when` | string or list | no | Contexts that must all hold for it to show in the palette and for its keys to work (see Keys). Always, when left out |
| `commands.panel` | string | no | A panel id. Running the command shows or hides that panel, handled by the host without asking the plugin |
| `[[keys]]` | array | no | Keys for its commands |
| `keys.key` | string | yes | A direct key in the same names as the `keys` setting (`ctrl+shift+d`), or `prefix ` and a key for after the prefix (`prefix D`). A direct key needs ctrl, alt or cmd and can't be `ctrl+c` (added in the final fix wave, so a plugin can't take ordinary typing) |
| `keys.command` | string | yes | One of its own command ids |
| `keys.when` | string or list | no | Extra contexts for this key only, on top of the command's |
| `[[panels]]` | array | no | Panels it shows |
| `panels.id` | string | yes | The plugin's `id`, or `<id>.<name>` |
| `panels.title` | string | yes | Shown at the top of the panel's frame |
| `panels.command` | list of strings | yes | The panel's program, looked up like `run.command` |
| `panels.dock` | string | no | `right`, the only place for now. `right` when left out |
| `panels.width` | string | no | Columns (`48`) or a share of the window (`40%`). `40%` when left out. Never narrower than 30 columns or wider than 60% |
| `panels.perWindow` | bool | no | `true` runs the panel once for each window that docks it, so it can show what that window is on. `false` (one shared by every window) when left out |
| `[[decorations]]` | array | no | The slots it writes (see Decorations). Writing to a slot not declared here is refused |
| `decorations.slot` | string | yes | `tab.badge` or `strip` |
| `instructions` | string | no | Path to a text file (at most 8 KiB) inside the plugin's folder, read when the manifest loads. Its text reaches Claude under a heading with the plugin's name, in `inout mcp`'s server instructions (the new `plugin-instructions` call) and at the start of the SessionStart hook's context |
| `[[mcpTools]]` | array | no | Tools it adds to `inout mcp` |
| `mcpTools.name` | string | yes | Starts with the plugin's id and `_` (`tally_get`), so two plugins can't clash. Must not be one of `inout mcp`'s own tools |
| `mcpTools.description` | string | yes | What Claude reads to decide when to use it |
| `mcpTools.inputSchema` | string | yes | Path to a JSON Schema file for its arguments, whose top level is `"type": "object"` (MCP requires it). Read at install and server start, so `inout mcp` lists the tool without starting the plugin |

Anything else in the file is a mistake, and the manifest is refused with the unknown field named, so a typo (`permisions`) doesn't quietly do nothing.

The checks also refuse a manifest whose parts don't fit together, naming what's wrong:

- a `[[keys]]` entry naming a command that isn't its own, or a `commands.panel` naming a panel that isn't;
- two commands, panels or tools with the same id or name;
- `[[mcpTools]]` without the `claude.tools` permission, or `[[decorations]]` without `tabs.decorate`;
- a permission, slot, `when` context or activation that isn't in this document's lists;
- a key name the `keys` setting wouldn't accept.

## Installing

Plugins are installed with `inout plugin`:

| Command | What it does |
| --- | --- |
| `inout plugin install <folder>` | Reads the folder's manifest, checks it (the same checks as doctor, less starting it), lists the permissions and the exact build command if there is one, and asks y/n. On yes it links `~/.local/share/inout/plugins/<id>` to the folder, runs the build command and records the grant. A linked folder means rebuilding in the plugin's own repo is all that's needed while developing it |
| `inout plugin install <git url>@<tag>` | The same, but clones the repo at the tag (`git clone --depth 1 --branch <tag>`, with `git` from `PATH`) into a temporary folder, checks and builds it there, then moves it to `~/.local/share/inout/plugins/<id>/` and records the commit in the lockfile. A tag is required: there's no "latest". The tag is whatever follows the last `@`, so `git@host:repo.git@v0.1.0` works |
| `inout plugin install` | With no argument: installs every plugin in `plugins.lock` that isn't installed, at its recorded commit (for a new Mac, or after deleting the folders). Asks about each one's permissions as a normal install does |
| `inout plugin list` | Each plugin's id, version, where it came from (folder, or URL and tag), its permissions, and whether it's running, stopped after crashes, or refused (and why). Without a server, it shows what's installed and says nothing is running |
| `inout plugin remove <id>` | Stops it, closes its panels, takes away its decorations, and deletes its folder (or the link), its grant and its lockfile entry. Asks first. Its data folder stays unless `--data` is given |
| `inout plugin doctor [<id>]` | A health check, like Neovim's `:checkhealth`. For each plugin: the manifest passes its checks; the API level is one this build supports; every permission it declares is granted; its keys, commands, panels and tools don't clash with InOut's or another plugin's; each `inputSchema` file is valid; a git install's folder is still at the lockfile's commit; and the program starts and answers `initialize` within 5 s. Doctor runs it on its own, not through the server, with an empty temporary data folder so it can't disturb the real one, then sends `shutdown`. Prints a line per check and exits 1 if any fails |

Keys are the one clash install doesn't refuse (A, 4 December). A plugin says which keys it wants; where one is already taken, by InOut (its default or A's own setting) or by a plugin installed earlier, install names both ("tally wants ctrl+shift+y for Show panel, which is Go to what needs me") and asks A for another key for the plugin's command, or Enter to leave it with none. The answer goes into A's `keys` setting under the command's id, so it's an ordinary rebind A can change later. With `--yes` a taken key is left with none and the line is printed. A clashing command id or Claude tool is still refused, as those can't be renamed by A. A plugin key never displaces InOut's: to give a plugin a key InOut uses, A moves InOut's action off it first.

An argument that's an existing folder is a folder install; anything else is a git URL. `install` and `remove` take `--yes` to skip the question, printing the same list (for tests and scripts).

Installing an id that's already installed is an update. It asks again only about permissions the installed one wasn't granted, and the build runs again. A git update builds in a temporary folder and only replaces the installed one if that succeeds. If the new source is different from the installed one (a folder replacing a git install, say), it says so and asks before replacing it. A build that fails stops the install: nothing is recorded, a clone is deleted, and the build's output is printed.

Where things live:

| Path | What |
| --- | --- |
| `~/.local/share/inout/plugins/<id>/` | The plugin's folder: a link to a local folder, or a clone |
| `~/.local/share/inout/plugin-data/<id>/` | The plugin's own data folder, made for it. Outside the plugin's folder, so a linked dev folder never gets data written into it |
| `~/.local/share/inout/plugin-<id>.log` | The plugin's stderr, plus the host's lines about it (started, crashed, restarted) |
| `~/.config/inout/plugins.json` | What's installed: each id, its source (folder, or URL and tag), the permissions granted, and whether it's enabled |
| `~/.config/inout/plugins.lock` | Each git-installed id's URL, tag and exact commit. Folder installs aren't in it, as a folder on one Mac can't be installed on another. Beside `settings.json` so a dotfiles repo can carry both |

All of these follow `$INOUT_CONFIG_DIR` and `$INOUT_STATE_DIR`, through new functions in `internal/paths`.

What the two files look like:

`plugins.json`:

```json
{
  "tally":     {"source": "/Users/<user>/inout/plugins/tally", "granted": ["tabs.read", "tabs.decorate"], "enabled": true},
  "decisions": {"source": "git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git", "tag": "v0.1.0", "granted": ["tabs.read"], "enabled": true}
}
```

`plugins.lock`:

```json
{
  "decisions": {"url": "git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git", "tag": "v0.1.0", "commit": "<sha>"}
}
```

When a server is running, `install` and `remove` tell it with a `plugins-changed` call, and it reads `plugins.json` again: an updated plugin is stopped and started again, a new plugin's contributions appear in open windows, and a removed one's go. Without a running server, the next one to start reads it.

The server runs the manifest checks again every time it reads the plugins, because a linked folder's manifest can change without an install. A manifest that now declares a permission that wasn't granted is refused until `inout plugin install` is run again to grant it. A key, command or tool that now clashes with another plugin's is dropped from the later-installed plugin, with a line in `server.log` and `inout plugin doctor`, and the rest of that plugin carries on.

If InOut gains a built-in key, command or tool that an installed plugin already uses, the built-in wins. The plugin's clashing contribution is dropped when the server starts, with a line in `server.log`, in `inout plugin doctor` and once in the strip.

## Lifecycle

### Starting

When the server starts it reads `plugins.json` and each enabled plugin's manifest. A manifest that fails the checks is refused with the reason in `server.log` (and `inout plugin list`), and the rest carry on. The contributions of every accepted plugin go into the server's lists straight away, whether or not the plugin is running, so the palette, the key popup and `inout mcp` know them.

A plugin's process starts the first time one of these happens:

- the server starts, for `startup`;
- A runs one of its commands, or presses one of its keys (`command:<id>`, implied for its own commands);
- one of its panels is shown (`panel:<id>`, implied);
- Claude calls one of its tools (`tool:<name>`, implied);
- an event it lists happens (`event:<name>`, where the name is one of the notifications under The API, such as `event:claude/stop`).

Whatever started it (the command, the tool call, the event) is held and delivered once `initialize` is done, as long as the plugin has the permission and, for an event, subscribed to it. Anything else meant for it while it starts waits in its queue the same way.

Once started, it runs until the server stops. There's no stopping it for being idle in this stage.

The process gets the server's environment minus every `INOUT_*` variable (so it doesn't look like it's in a tab, and doesn't get the socket), plus:

| Variable | What |
| --- | --- |
| `INOUT_PLUGIN_ID` | Its id |
| `INOUT_PLUGIN_DIR` | Its folder |
| `INOUT_PLUGIN_DATA` | Its data folder |
| `INOUT_PLUGIN_API` | The API level the server speaks |

### initialize

The server's first message is the `initialize` request (see The API). The plugin answers with the API level it'll speak and the events it wants. Until it answers, nothing else is sent to it and its calls are refused. No answer in 5 s counts as a crash.

### While it runs

Messages to a plugin go through a queue of their own, so a slow plugin never holds up the server, another plugin or a window. If a plugin stops reading and its queue reaches 1,000 messages, the server stops it and counts that as a crash.

A request the server makes of a plugin has a time limit: 10 s for `mcp/call`, counted from Claude's call so starting the plugin is included, and 2 s for anything else. Past it, the caller gets an error ("Tally didn't answer in time"), never a hang, and a late answer is dropped. A Claude calling a plugin's tool gets that error as the tool's answer. `inout mcp`'s own wait on the server (`callWait` in `internal/mcp`) has to be longer than 10 s for plugin tools.

### Crashes

A plugin that exits when it wasn't asked to, fails `initialize` or fills its queue has crashed. After a first crash the server starts it again in 1 s, after a second in 2 s, and a third within five minutes of the first stops it. Crashes more than five minutes old don't count, so a plugin that crashes once a day always comes back. A stopped plugin stays stopped until the server next starts (`inout restart`, or installing it again). The strip says so once ("Tally stopped after 3 crashes: inout plugin doctor tally") and `server.log` and the plugin's log have the reason, including the last lines of its stderr.

While a plugin is stopped, its commands stay in the palette but say "stopped" beside them, running one shows that line in the strip, its tools answer Claude with the same line, and its decorations are cleared.

### Stopping

When the server stops (a new build, `inout restart`, quitting InOut, or the plugin being removed) it sends `shutdown`. The plugin answers and exits. After 2 s the server sends SIGTERM, and after another 2 s SIGKILL. Its decorations are cleared. Its panels keep running, as they're holder-backed tabs, except when the plugin is removed, which closes them.

A new server starts plugins again from scratch, and the plugin rebuilds anything it needs from its data folder. A panel that kept running finds the new main process however it found the old one.

## Permissions

Declared in the manifest, listed at install and granted with a y/n, stored in `plugins.json`, asked about again when an update adds one. The server checks them on every method a plugin calls and every event it would send. A method without its permission gets error `-32001` naming what's missing. An event a plugin isn't allowed is never sent, and asking for it in `initialize` is left out of what the server confirms, with a line in the plugin's log.

| Permission | Lets a plugin |
| --- | --- |
| `tabs.read` | See tab records (name, kind, folder, project, group, Claude's state and session id), hear tab and window events, and Claude state changes |
| `tabs.read-screen` | Read a tab's screen and scrollback as text |
| `tabs.write` | Open tabs, rename and move any tab, and close tabs it opened |
| `tabs.input` | Type into a tab, under the rule in "Typing into a tab" |
| `tabs.decorate` | Write text on tab-bar rows, in the strip and in the top bar, in the slots its manifest declares |
| `claude.events` | Hear Claude Code's hook events with their payloads (prompts included) |
| `claude.tools` | Add tools to `inout mcp` and be called by Claude |
| `claude.deliver` | Leave text for a tab's Claude, which `inout hook` gives it at its next hook |
| `ui.notify` | Show toasts and flag tabs |
| `ui.popup` | Show a popup that takes an answer |

Panels, commands and keys need no permission: a plugin always has its own.

**These are not a sandbox.** A plugin is an ordinary process running as A, so it can read and write A's files, use the network and run any program, InOut's own commands included. Permissions only limit what it can do through InOut's plugin API. Installing a plugin means trusting its code the way installing any program does. The README says this in so many words next to `inout plugin install`, so nobody takes a granted permission list as a safety guarantee.

### Typing into a tab

`tab/send` follows A's existing `mayTouch` rule (`internal/server/scope.go`) exactly as it is, and nothing else. A plugin can only type into a tab while it's answering a Claude's tool call:

- The plugin passes `call`, the id of an `mcp/call` request the server sent it and it hasn't answered yet. The server takes that call's tab as the caller, so a plugin can't name a caller it was never called from.
- The server then applies `mayTouch("send-tab", caller, target)`, the same check as Claude's own `send_to_tab`: only a tab that Claude session opened.

A `tab/send` with no open `call`, or one `mayTouch` refuses, gets `-32003` with `mayTouch`'s reason ("tab 4 wasn't opened by this session"). A tab that isn't taking input gets `-32003` too, with the reason `send-tab` gives today.

So in this stage a plugin can't type into a tab because of something A did in its panel or with one of its commands. The decisions pane would need that to send A's answers into the Claude tab beside it, which no Claude session "opened" in the `mayTouch` sense. It's written up under Open Questions as a proposal for the decisions plugin's redesign.

## What a plugin can add

### Commands and the palette

Each `[[commands]]` entry shows in the palette under its title, with its key beside it, like InOut's own actions. Its `when` decides whether it shows. Running it (from the palette or a key) sends `command/run` to the plugin, starting the plugin first if needed. A command with `panel` set shows or hides that panel without the plugin being asked, and the plugin hears `panel/opened` or `panel/closed`.

A command's id is also its name in the `keys` setting, so A can rebind a plugin's direct key the same way as a built-in one (`{"tally.reset": "ctrl+shift+y"}`), or set it to `""` to leave it without one.

### Keys

A `[[keys]]` entry is either a direct key or a key after the prefix:

- **Direct keys** are added to the keymap beside InOut's. They're shown in the strip in a "Plugins" group after InOut's own.
- **Keys after the prefix** show in the key popup in a "Plugins" group after InOut's groups, labelled with the command's title less the plugin's name.

A command may have several `[[keys]]` entries (a direct key and one after the prefix, say), each with its own extra `when`. At install, a key that's already one of InOut's (direct or after the prefix, defaults and A's `keys` setting both) or another installed plugin's doesn't stop the install. Install names who holds it and asks for another key, saved in A's `keys` setting under the command's id, or leaves the command with none; `--yes` leaves it with none. Only a command or tool name that clashes refuses the install. `inout keys` is the way to find a free one. A's `keys` setting for a command replaces its direct keys with the one given (or none with `""`); its keys after the prefix stay.

`when` is one context, or a list that must all hold:

| Context | Holds when |
| --- | --- |
| `tab.claude` | The focused tab has a Claude running in it |
| `tab.shell` | The focused tab is a shell with no Claude |
| `tab.needs-you` | The focused tab's Claude needs A, or flagged the tab |
| `float` | The floating terminal is showing |
| `panel.<id>.open` | That panel is docked in this window |
| `panel.<id>.focused` | That panel has the keys |

That's the whole list for API level 1. The app works each one out from what it already knows, so checking a key never asks the server. A key whose `when` doesn't hold goes to the tab, as any key InOut doesn't use does.

### Panels

A panel is a hidden tab the server opens through a holder the first time it's shown, running the panel's command in the plugin's folder. Its tab record has kind `panel` and a new `PanelOf` field (`<plugin id>/<panel id>`), alongside `FloatOf`, so the tab bar, the rail, `list_tabs`, restore and plugins' `tabs/list` leave it out the same way they leave out floating terminals. A panel isn't brought back after the Mac restarts; it starts again the next time it's shown. There's one panel tab per panel, shared by every window, like a tab.

A panel with `perWindow = true` gets a panel tab of its own in each window that docks it instead, with `@<window>` added to its `PanelOf` (`<plugin id>/<panel id>@client-2`). Undocking it in that window, or the window closing, closes that window's tab; docking it again starts a new one. A per-window panel usually doesn't carry over a server restart. Window names are handed out afresh by each server, so once the new server has loaded the plugins it closes any per-window panel whose window isn't open, and docking it starts a new one. A window that reconnects under the same name before then (not always the window that had it before) keeps that tab, which works because the panel's program goes by its window's name.

If the panel's program exits, its tab closes as any tab's does, the app undocks it and says so in the strip ("Tally's panel exited"), and showing it again starts it again. A panel's program exiting isn't a plugin crash.

The app docks it down the right, where docked help goes today. One thing is docked at a time: showing a panel replaces docked help or another panel, and its frame title says which it is. Whether it's docked is remembered in `app.json`, like help.

Keys go to the panel while it has focus, and everything goes to it then, Esc included, so the panel's program can use any key. Showing a panel from a command gives it focus. A new built-in action, `focus-panel` (prefix then `tab`), moves the keys between the tab and the docked panel; clicking either does too. The panel's program can also give focus back with `panel/focus` through its plugin.

The panel's environment is a tab's (`INOUT_TAB_ID`, `INOUT_SOCKET`), plus the plugin's variables above, `INOUT_PANEL_ID`, `INOUT_PANEL_WINDOW` (the window's name, for a per-window panel only), and InOut's theme colours as `#rrggbb`, one variable per colour in `internal/theme`:

`INOUT_COLOUR_BACKGROUND`, `INOUT_COLOUR_SURFACE`, `INOUT_COLOUR_RAISED`, `INOUT_COLOUR_BORDER`, `INOUT_COLOUR_MUTED`, `INOUT_COLOUR_TEXT`, `INOUT_COLOUR_ACCENT`, `INOUT_COLOUR_SELECTED`, `INOUT_COLOUR_HIGHLIGHT`, `INOUT_COLOUR_RUNNING`, `INOUT_COLOUR_NEEDS_YOU`, `INOUT_COLOUR_WORKING`, `INOUT_COLOUR_DONE`, `INOUT_COLOUR_LOOK`.

A shared panel is sized to the window that last used it, like any tab shown in two windows.

Whether a panel is docked belongs to each window, like help. A command or key shows it in the window it came from. A plugin's `panel/show`, `panel/hide` and `panel/focus` act on the window A last typed in (the one `goto` uses today).

### Decorations

Two slots, both pushed by the plugin and kept by the server:

| Slot | Where it shows | Room |
| --- | --- | --- |
| `tab.badge` | At the right end of the tab's first row in the bar, and its first character in the rail | 6 columns per plugin |
| `strip` | In the key strip while the tab is focused, before the key hints (for example "2 decisions waiting · prefix D") | 40 columns per plugin |

`tab/decorate` sets a tab's text in a slot, and empty text clears it. The style is one of `muted`, `accent`, `needs-you`, `working`, `done` and `running`, which the app draws in the theme's colour of the same name, so a plugin can't clash with InOut's look. Several plugins' badges on one tab show in install order, cut to fit. Text is one line: newlines and escape codes are taken out, as `claude.OneLine` does for tab names. Only tabs in the bar take decorations; a float or a panel gets `-32003`.

Where exactly the badge and the strip text sit, and how they're cut when the bar is narrow, is drawn as a mockup for A before it's built, as the rest of InOut's look was.

The server sends decorations to windows with each tab in the tab list (a new `Decorations` field on `protocol.TabInfo`), so drawing the bar is the same as today: from the last list the window got. A decoration is cleared when its tab closes, or when its plugin stops or is removed.

### Events

A plugin names the events it wants in its `initialize` answer. The server sends each as a notification (see The API), and only if the plugin has the permission. Events come in the order they happen for each tab, with no promise of order between tabs. Screen output is never an event: the server's `output` events (`EventOutput` in `internal/server/tabs.go`) stay inside the server, and a plugin that wants a tab's text asks for it with `tab/read`. `tab/changed` follows the server's `changed` events and Claude state and record changes, so it can come often; a plugin should treat it as "look again", not count it.

### Toasts, flags and popups

- `toast/show` with a `tab` shows the toast in every window that isn't on that tab, with the usual "go there" key, as Claude's toasts do. Without a `tab` it shows in every window. It lasts as long as InOut's own (4 s).
- `tab/flag` lights the tab up purple with the text, exactly like `inout look`: the same row, rail symbol and "Claude found" box, cleared the same way.
- `popup/show` shows the popup in every window on that tab, dimming the screen behind it, with the same 0.4 s where keys do nothing as an offer's pop-up. If no window is on the tab, it shows when one goes there. The first answer from any window wins and closes it in the others, as picks do today. Esc answers `""`. A popup whose plugin stops is closed without an answer. At most one plugin popup waits per tab; showing another replaces it, and the replaced one is answered `""`.

### Claude tools

When `inout mcp` starts, it asks the server for the plugins' tools (a new `plugin-tools` call) and lists them beside its own, with the descriptions and input schemas from the manifests. A call to one goes to the server as a `plugin-tool` call, and the server sends `mcp/call` to the plugin with the tab it came from, that tab's Claude session id, project and folder. The plugin's answer (MCP content, or an error) goes back to Claude as the tool's result.

Claude sees a plugin's tools under the `inout` server, as `mcp__inout__tally_get`. `inout mcp` can only ask for them from inside an InOut tab with a server running, so outside a tab, or with no server when it starts, it lists only its own tools. A plugin tool called after the server goes away says so, like `inout mcp`'s own tools. A stopped plugin's tool answers with the "stopped" line. A JSON-RPC error from the plugin, or `isError: true`, reaches Claude as a tool error with the message's text.

`plugin-tools` answers with each tool's `name`, `description` and `inputSchema` (the parsed JSON). `plugin-tool` takes `tool` and `args`, and its caller is the tab `inout mcp` runs in, as for every other call.

## The API

Plugins speak JSON-RPC 2.0 over stdin and stdout, one JSON object per line, UTF-8, with no batches. A line longer than 16 MiB (`protocol.MaxLine`) is refused. A line that isn't JSON-RPC is logged and skipped. stderr is the plugin's log.

Both sides send requests and notifications. The server's request ids are integers counting up from 1; a plugin's can be any JSON-RPC id. Tab ids are InOut's tab ids, the same as `INOUT_TAB_ID` and `list_tabs`. A `window` is the server's name for an attached window (its `client.name`, what `Tab.LastUser` records), an opaque string. Wherever a param says "the tab A was on", it's the tab in the bar that window had focused, never a float or a panel; with the floating terminal showing, it's the tab the float belongs to. Times are unix seconds.

### Errors

The usual JSON-RPC codes (`-32700` parse error, `-32600` invalid request, `-32601` no such method, `-32602` bad params, `-32603` internal error), plus:

| Code | Means |
| --- | --- |
| `-32001` | Not permitted: the plugin lacks the permission, which the message names |
| `-32002` | No tab (or panel, or popup) with that id |
| `-32003` | Refused by a rule: `mayTouch`, typing with no open `mcp/call`, closing a tab it didn't open, decorating a tab that isn't in the bar, a slot its manifest doesn't declare |
| `-32004` | Timed out |
| `-32005` | Not initialised yet, or the API level isn't supported |

### Requests InOut sends

| Method | Params | Result |
| --- | --- | --- |
| `initialize` | `api` (the level the server speaks), `apiCompatible` (the oldest it still supports), `inout` (the build's version string), `plugin` (its id), `granted` (permissions), `pluginDir`, `dataDir`, `settings` (the plugin's entry under `plugins.<id>` in `settings.json`, or `{}`), `theme` (the same colours as the panel environment, keyed by the variable's name less `INOUT_COLOUR_`, in lower case: `accent`, `needs_you`) | `api` (the level it'll speak), `subscribe` (event names) |
| `mcp/call` | `tool`, `args`, `tab`, `session` (the Claude session id), `project`, `cwd` | `content` (MCP content items, as in a `tools/call` result), `isError` |
| `shutdown` | none | `null`, then the plugin exits |

### Notifications InOut sends

| Method | Params | Needs |
| --- | --- | --- |
| `command/run` | `command`, `tab` (the tab A was on), `window` | none |
| `panel/opened` | `panel`, `tab` (A's tab in that window), `window` | none |
| `panel/closed` | `panel`, `window` | none |
| `panel/focused` | `panel`, `window`, `focused` (true or false) | none |
| `popup/answered` | `popup`, `choice` (the key A picked, or `""` for Esc), `tab` | none (its own popups) |
| `tab/opened` | `tab` (a tab record, below) | `tabs.read` |
| `tab/changed` | `tab` (a tab record) | `tabs.read` |
| `tab/closed` | `id` | `tabs.read` |
| `window/focus` | `window`, `tab` (the tab the window moved to) | `tabs.read` |
| `claude/state` | `tab`, `session`, `state` (`working`, `needs_you`, `done`), `since` | `tabs.read` |
| `claude/sessionStart`, `claude/userPromptSubmit`, `claude/notification`, `claude/postToolUse`, `claude/stop`, `claude/sessionEnd` | `tab`, `session`, `cwd`, `transcriptPath`, and the event's own fields as `inout hook` reads them (`prompt`, `message`, `reason`, `model`, `toolName`, `toolSummary`) | `claude.events` |

A tab record is `id`, `number` (its place in the bar, or 0), `name`, `kind`, `cwd`, `project`, `group`, `parent`, `state`, `session`, `since`, `floatOf`, `panelOf`. It is `listedTab` from `internal/server/calls.go` with the fields a plugin needs added, not the whole `TabInfo`.

### Methods a plugin calls

| Method | Params | Result | Needs |
| --- | --- | --- | --- |
| `tabs/list` | none | tab records, in bar order | `tabs.read` |
| `tab/get` | `tab` | a tab record | `tabs.read` |
| `tab/read` | `tab`, `lines` (50 unless given, at most 500) | `text` | `tabs.read-screen` |
| `tab/open` | `kind` (`shell`, `claude`, `command`), `cwd`, `name`, `argv`, `prompt`, `group`, `after` (a tab id) | `tab` (its id) | `tabs.write` |
| `tab/update` | `tab`, and any of `name`, `group`, `position` | `null` | `tabs.write` |
| `tab/close` | `tab` (one this plugin opened) | `null` | `tabs.write` |
| `tab/send` | `tab`, `text`, `enter` (press Enter after it), `call` (the id of the `mcp/call` it's answering, still unanswered) | `null` | `tabs.input` |
| `tab/decorate` | `tab`, `slot`, `text`, `style` | `null` | `tabs.decorate` |
| `toast/show` | `tab` (what it's about, optional), `text` | `null` | `ui.notify` |
| `tab/flag` | `tab`, `text` (lights it up purple, like `inout look`) | `null` | `ui.notify` |
| `claude/deliver` | `tab`, `id`, `text`, `session` (optional: only that Claude session gets it) | `{"queued": true}` | `claude.deliver` |
| `popup/show` | `tab` (the window on that tab shows it), `title`, `body`, `choices` (each `key` and `label`) | `popup` (its id; the answer comes as `popup/answered`) | `ui.popup` |
| `panel/show` | `panel`, `focus` (true to give it the keys) | `null` | none (its own) |
| `panel/hide` | `panel` | `null` | none (its own) |
| `panel/focus` | `panel`, `focused` | `null` | none (its own) |
| `log` | `level` (`info`, `warn`, `error`), `text` | `null` | none |

`claude/deliver` queues text in memory for a tab (a float's id means its tab), at most 64 entries and 64 KiB per tab. The same plugin queuing the same `id` again replaces the first. Errors are `no tab <tab>`, `give an id`, `give some text` and `<tab>'s queue is full`. When a tab closes with text still queued, each owning plugin is sent a `claude/undelivered` notification (no permission, only to that plugin) with `tab`, `ids` and `reason` (`closed`, or `session` when it was for a session that has ended).

A tab a plugin opens with `tab/open` records the plugin as its opener (a new `Plugin` field on `store.Opener`), which is how `tab/close` knows it may close it. `kind` `command` runs `argv`; `prompt` is only for `claude`. `tab/update`'s `position` is 1-based in the bar, as in `update_tab`.

Every method answers straight away. None of them waits on A: `popup/show` returns the popup's id, and A's answer arrives later as a notification. A plugin may send requests before it hears the answers to earlier ones.

What a few messages look like:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"api":1,"apiCompatible":1,"inout":"0.6.0","plugin":"tally","granted":["tabs.read","tabs.decorate","claude.events","claude.tools","ui.notify"],"pluginDir":"/Users/<user>/.local/share/inout/plugins/tally","dataDir":"/Users/<user>/.local/share/inout/plugin-data/tally","settings":{},"theme":{"accent":"#a98bff"}}}
{"jsonrpc":"2.0","id":1,"result":{"api":1,"subscribe":["claude/stop","tab/closed"]}}
{"jsonrpc":"2.0","method":"claude/stop","params":{"tab":"3f9a1c2e7b4d6a08","session":"<id>","cwd":"/Users/<user>/inout"}}
{"jsonrpc":"2.0","id":7,"method":"tab/decorate","params":{"tab":"3f9a1c2e7b4d6a08","slot":"tab.badge","text":"#4","style":"muted"}}
{"jsonrpc":"2.0","id":7,"result":null}
```

### API levels

The API has an integer level, the way Neovim's `api_level` works. This stage ships level 1. The server supports a range, from `apiCompatible` to `api` (both 1 for now), and refuses to start a plugin whose manifest `api` is outside it, saying which levels it supports. InOut's own version string stays out of it.

Adding a method, a notification, a field or a permission doesn't raise the level, so plugins must ignore fields and notifications they don't know. Removing anything, or changing what an existing one means, raises it. The level and what each level holds are listed in `docs/plugins.md` (written in this stage, for plugin authors), and a test checks that list against the methods the host serves.

## Between the server and the app

Three new messages on the app's socket (`internal/protocol`), using `Message`'s existing fields where they fit:

- **`plugins`**, server to app, after `welcome` and whenever plugins change. A new `Plugins` field carrying every accepted plugin's commands (`id`, `title`, `when`, `panel`, `plugin`, `stopped`), keys (`key`, `command`, `when`) and panels (`id`, `title`, `width`, `tab`, the panel tab's id once it has one). The app builds its palette entries, keymap additions and `when` checks from it.
- **`command`**, app to server, when A runs a plugin command from the palette or a key: `Name` (the command id) and `Tab` (the tab A was on). The app sends it and carries on.
- **`panel`**, both ways. App to server: `Name` (the panel id) and a new `Open` field (true or false) when the window docks or undocks it, and the server starts the panel's tab if it isn't running and tells the plugin. Server to app: the same fields plus `Tab`, to dock or undock it in that window, for a `panel/show` or `panel/hide`, or with `Tab` set once the panel's tab exists. The app adds the panel's tab to its `show` message like any tab it displays.

A command with `panel` set never goes to the server as a `command`: the app treats it as a `panel` message for that panel.

## Built-in plugins

Built-ins (Notes and Asks, in later stages) are plugins whose manifest is compiled into the binary and whose process is the same binary, started as `inout builtin <id>`. They go through the same host, the same JSON-RPC and the same permission checks, so they keep the rule that a plugin runs in its own process and a crash in one doesn't take the server down. Their permissions are granted without asking, and `inout plugin list` shows them as built in. They can't be removed, only turned off in `plugins.json`.

This stage builds the support for built-ins (the `inout builtin` entry point, embedded manifests, listing them) but ships none. The example plugin is an ordinary plugin installed from a folder, so it tests the install path too.

## The example plugin

`plugins/tally/` in the repo: a small Go program in its own module, with its own `inout-plugin.toml`, installed with `inout plugin install ./plugins/tally`. It counts Claude's turns on each tab, which is small enough to read in one sitting and touches every contribution type:

| What | How tally uses it |
| --- | --- |
| Activation | `event:claude/stop`, so it starts the first time any Claude finishes a turn |
| Events | `claude/stop` adds one to the tab's count; `tab/closed` forgets the tab; `window/focus` tells its panel which tab A is on |
| Decorations | `tab.badge` shows `#4` on Claude tabs; `strip` shows "4 turns · prefix T resets" on the focused one |
| Commands | "Tally: reset this tab" (`when = "tab.claude"`), and "Tally: show panel" (`panel = "tally"`) |
| Keys | `prefix T` resets, `ctrl+shift+y` shows the panel |
| Popup | Reset asks "Reset the count for this tab?" with `y` and `n` first |
| Typing into a tab | The Claude tool `tally_send` (`tab` argument) types "4 turns so far" into a tab, so the tests can show `mayTouch` letting it into a tab that Claude session opened and refusing any other |
| Toast | A toast when a tab reaches 20 turns |
| Panel | A Bubble Tea list of every Claude tab and its count, in InOut's colours from the environment, `j`/`k` to move and Enter to go to the tab (through `INOUT_SOCKET`'s `goto` call, as any tab can) |
| Claude tools | `tally_get`: how many turns this tab has had. `tally_send`, above |
| Permissions | All ten, so each one's check is exercised |
| Data on disk | Counts saved to `counts.json` in its data folder, so they survive a server restart |

It's its own Go module, so `go test ./...` at the root doesn't reach it: `make build` and `make test` run in its folder too.

## Changes to InOut's own code

| Where | Change |
| --- | --- |
| `internal/plugin` (new) | Manifest parsing and checks, `plugins.json` and `plugins.lock`, the contribution lists and clash checks, the supervisor (start, queue, time limits, backoff), the JSON-RPC peer, and permission checks |
| `internal/server` | Starts the host, feeds it tab and Claude events from `Tabs.Events()` and the hook call, handles `command` messages and the `plugin-tools`, `plugin-tool` and `plugins-changed` calls, opens panel tabs, keeps decorations, and sends contributions to windows. `mayTouch` in `scope.go` doesn't change; `tab/send` calls it |
| `internal/store` | `PanelOf` on `TabRecord`, and `Plugin` on `Opener` (so `tab/close` knows which tabs a plugin opened) |
| `internal/protocol` | The `plugins`, `command` and `panel` messages (see "Between the server and the app"); `Decorations` and `PanelOf` on `TabInfo` |
| `internal/keys` | Plugin keys in the `Keymap`, the "Plugins" groups in the strip and the popup, the `focus-panel` action, and plugin command ids as names in the `keys` setting |
| `internal/app` | Plugin commands in the palette, the docked panel generalised from docked help, the `when` contexts, badges and strip text from `Decorations`, popups from plugins |
| `internal/mcp` | Fetches plugin tools at start and passes calls on |
| `internal/cli` and `cmd/inout` | `inout plugin install`, `list`, `remove`, `doctor`, and `inout builtin <id>` |
| `internal/paths` | `Plugins()`, `PluginDir(id)`, `PluginData(id)`, `PluginLog(id)`, `PluginsFile()`, `PluginsLock()` |
| `internal/settings` | A `plugins` setting, an object keyed by plugin id (default `{}`), each entry passed through untouched to that plugin |
| `go.mod` | `github.com/BurntSushi/toml` |
| `README.md` | A Plugins section: installing, the commands, the permissions table, and that permissions are not a sandbox. `plugins` in the settings table, and `focus-panel` in the keys tables and the `keys` names |
| `docs/plugins.md` (new) | For plugin authors: the manifest schema, the API and its levels, the example plugin |

## The decisions plugin on paper

The research's draft manifest for the decisions plugin, checked against this design. What the decisions mod does today comes from `~/claude-decisions/README.md`.

| The mod needs | In this design |
| --- | --- |
| A pane beside Claude that doesn't take the prompt's keys | A panel docked right. `focus-panel` and `panel/focus` move the keys in and out, so Esc can stay the pane's own |
| The pane follows the session in the tab A is on | `window/focus` and `panel/opened` say which tab; `tabs.read` gives its Claude session id |
| Counts on tabs, and "3 decisions waiting" above the prompt | `tab.badge` and `strip` |
| `decisions_add`, `_list`, `_answer`, `_update`, `_session` for Claude | `mcpTools`, each knowing the tab and session it came from. Claude sees them as `mcp__inout__decisions_add` rather than `mcp__decisions__decisions_add`, so Claude's instructions change with the redesign |
| A toast when a decision arrives on another tab | `toast/show` |
| Session ids, resumes, `/clear` | `claude/sessionStart` with its fields |
| Sending A's answers into Claude's prompt | **Not carried in this stage.** `tab/send` only works inside a Claude's tool call, under `mayTouch`, and A answering in the pane isn't one. See the proposal under Open Questions. A half-typed draft in the prompt is a problem either way, left to the redesign |
| Its settings (discussion replies, focus key) | `plugins.decisions` in `settings.json` |
| Its files under `~/.claude/decisions/`, small-model and fork replies, `gh pr view` | The plugin's own business: its process has A's rights |
| Sending AskUserQuestion to the pane, and the note at session start telling Claude about the pane | **Not carried.** These are answers a hook gives back to Claude Code, and plugins only hear hook events. Left to the redesign (call 6) |

Changes the draft manifest needs to fit:

- `[run]` sits before `activation` and `permissions` in the draft, which in TOML puts those two inside the `[run]` table, so the manifest would be refused for unknown fields. They move above it.
- `key = "prefix D"` moves off the command into a `[[keys]]` entry.
- `when = "tab.kind == 'claude'"` becomes `when = "tab.claude"`.
- `[[panels]]` loses `toggle`; a command gets `panel = "decisions"` instead.
- `tabs.input` comes out of its permissions for now, as nothing in it can type into a tab yet (see Open Questions).

The draft with those changes, which parses and passes this design's checks:

```toml
# inout-plugin.toml
schema = 1                      # this file's format
id = "decisions"
name = "Decisions"
version = "0.1.0"               # the plugin's own version, semver
description = "Claude's questions and decisions in a pane, answered by number"
repository = "git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git"
api = 1                         # lowest InOut plugin API level it needs

activation = ["startup"]        # needed to count waiting decisions on every tab

permissions = [
  "tabs.read",                  # which tab is which Claude session and project
  "tabs.decorate",              # the waiting count on tab rows and the strip
  "claude.events",              # session ids from SessionStart, prompts, Stop
  "claude.tools",               # decisions_add and the rest in inout mcp
  "ui.notify",                  # a toast when a decision arrives on another tab
]

[run]
command = ["bin/decisions-plugin", "serve"]   # relative to the plugin folder

[[commands]]
id = "decisions.open"
title = "Decisions: show or hide the pane"
panel = "decisions"

[[commands]]
id = "decisions.send"
title = "Decisions: send answers to Claude"
when = "tab.claude"

[[keys]]
key = "prefix D"
command = "decisions.open"

[[keys]]
key = "ctrl+shift+d"
command = "decisions.open"

[[panels]]
id = "decisions"
title = "Decisions"
command = ["bin/decisions-plugin", "pane"]
dock = "right"
width = "40%"

[[decorations]]
slot = "tab.badge"              # e.g. "◆ 2" on the tab's row and in the rail

[[decorations]]
slot = "strip"                  # "3 decisions waiting · prefix D"

[[mcpTools]]
name = "decisions_add"
description = "Adds one decision to the decisions pane"
inputSchema = "schemas/decisions_add.json"

[[mcpTools]]
name = "decisions_list"
description = "Lists open, answered and parked decisions"
inputSchema = "schemas/decisions_list.json"

[[mcpTools]]
name = "decisions_answer"
description = "Records an answer given in chat"
inputSchema = "schemas/decisions_answer.json"

[[mcpTools]]
name = "decisions_update"
description = "Revises a decision already in the pane"
inputSchema = "schemas/decisions_update.json"

[[mcpTools]]
name = "decisions_session"
description = "Keeps the session's title, summary, plan and links"
inputSchema = "schemas/decisions_session.json"
```

`decisions.send` is in the manifest but has nothing to do in this stage, for the reason above. Apart from that and the two hook answers in the table, nothing in the draft is missing from the host.

## Testing

Every behaviour gets a Go test, run by `make test`. The host's tests drive a fake plugin (a small program in `internal/testprocs`, as the holder tests do) through every method, notification, refusal, time limit, crash and restart.

Nothing runs against A's live InOut. Every test, and any trying out by hand while building, sets `INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` to a temporary folder, so it gets its own socket, `plugins.json` and plugin folders. `inout plugin install` in a test never touches `~/.config/inout`.

## Limitations

- Permissions limit what a plugin does through InOut, not what it does on the Mac.
- Plugins restart when the server does, so a plugin mid-way through something loses it unless it wrote it down.
- `inout mcp` reads the plugins' tools when it starts. A plugin installed later shows up in Claude sessions started after it, or after `/mcp` reconnects.
- Plugins can't answer Claude Code's hooks, only hear them.
- A plugin can only type into a tab inside a Claude's tool call, under `mayTouch`, never because of something A did.
- A plugin's tool call can outlive Claude cancelling it, for up to 10 s (the server's own limit on `mcp/call`): the plugin isn't told, and can still answer and type into a tab with `tab/send` under that call until then. `mayTouch` still applies, so it only reaches tabs that Claude session opened. Added in the final fix wave, no code change.
- One thing docked at a time: docked help or one panel.
- A plugin's settings are read when it starts, so changing them takes `inout restart`.

## Left to the builder

- Package layout inside `internal/plugin`.
- Which JSON-RPC code to use: hand-written on `encoding/json` is fine, as the framing is the same as `internal/protocol`.
- How the app shows a stopped plugin's commands and a refused key, as long as it says why.
- The tally plugin's exact look.
- How `inout builtin <id>` finds its code inside the binary.

## Open Questions

- **Typing into the tab A was on when A acted (a proposal for the decisions plugin's redesign, not built this stage).** Today `mayTouch` only lets a Claude session type into tabs it opened. The decisions pane needs something else: A answers three decisions in the pane, presses `s`, and the answers should be typed into the Claude tab beside the pane, which that Claude didn't "open". The proposal is a second case beside `mayTouch`: while a plugin handles something A just did (a command A ran, a key A pressed, a popup A answered, from `command/run`, `popup/answered` or `panel/opened`), it may type into the tab A was on at that moment, which the notification names, and into no other tab. `tab/send` would take an `action` param naming that notification instead of `call`. It widens a rule A set, so it waits for A and the redesign. Is that the right shape, or should A's answers reach Claude some other way (through the hook, say, so a half-typed draft isn't disturbed)?
