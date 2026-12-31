# Using plugins

Installing plugins and looking after them. To write one, see [plugins.md](plugins.md).

## Plugins

`inout plugin install <folder>` links a plugin's folder into InOut and runs its build. `inout plugin install <git url>@<tag>` clones that tag instead (there is no "latest", so a tag is always needed; `git@host:repo.git@v0.1.0` works), builds it in a temporary folder and only then moves it into place. Either way it shows what the plugin asks to do, the keys it wants and the build command it will run, then InOut's window asks whether to install it, and nothing else can say yes for you: not an agent, and not `--yes`, which only skips the questions about keys. With no InOut window open it asks in the terminal instead, if that isn't one of InOut's tabs, and with `--yes` it stops there. Installing a plugin that's already installed updates it: it asks only about permissions it wasn't granted before, commands it newly says agents may run without asking you, a different source if the folder or URL has changed, and turning it on when it's off. A build that fails records nothing and prints the build's output.

**Permissions are not a sandbox.** They limit what a plugin does through InOut, not what it can do on your computer. A plugin is an ordinary program running as you, so it can read your files, use the network and run anything, InOut's own commands included. Installing one means trusting its code the way you would any program's.

| Permission | Lets a plugin |
| --- | --- |
| `tabs.read` | See tab records (name, kind, folder, project, group, Claude's state and session id), hear tab and window events, and Claude state changes |
| `tabs.read-screen` | Read a tab's screen and scrollback as text |
| `tabs.write` | Open tabs, rename and move any tab, and close tabs it opened |
| `tabs.input` | Type into a tab, only while answering a Claude's tool call and only into a tab that Claude could type into itself |
| `tabs.type` | Ask to type into any tab. You're taken to the tab and say yes or no first |
| `tabs.decorate` | Write text on a session's row in the sessions list, in the Session block and in the bottom bar |
| `claude.events` | Hear Claude Code's hook events with their payloads (prompts included), and say that a question a session asked in chat is settled, or is one of the plugin's own |
| `claude.tools` | Add tools to `inout mcp` and be called by Claude |
| `claude.deliver` | Leave text for a tab's Claude, which gets it at its next hook |
| `claude.hooks` | Run its own Claude Code hooks, which can stop a tool or send Claude back to work |
| `ui.notify` | Show toasts, flag tabs and say a line in the bottom bar |
| `ui.popup` | Show a pop-up that takes an answer, or ask for a line of text |

Panels, spaces, lists, selections, settings, commands and keys need no permission: a plugin always has its own.

If a key the plugin wants is already taken, by InOut or by a plugin installed earlier, the install doesn't stop. It says what holds it (`Tally wants ctrl+shift+g for Show panel, which is Go to what needs you.`) and asks `Another key for it, or Enter for none: `. If the command has another key that is free, it keeps that and nothing is asked. The answer goes into your `keys` setting under the command's id, so you can change it later like any other rebind; Enter, or `--yes`, leaves it with no key and writes nothing. A key you give works straight away, in windows already open too. A command or tool name that clashes, or a manifest that doesn't pass its checks, does stop the install.

`inout plugin install` with no argument installs every plugin in `plugins.lock` that isn't installed, at the commit recorded there (for a new computer). `inout plugin remove <id>` asks, then deletes the plugin's folder or link, its entry in `plugins.json` and its lock entry. Its data folder stays unless you give `--data`, and so do any entries it has in your `keys` setting (remove says which). Both tell a running InOut to pick up the change, and never start one.

`inout plugin list` shows each plugin's id and version, where it came from, the permissions it has, and, with InOut running, whether it's running, not started yet, stopped after crashes, or refused and why. `inout plugin doctor [<id>]` checks each plugin: its manifest, its API level, that its permissions are granted, clashes with InOut and other plugins (a key it lost is noted, not failed), its input schemas, that a git install is still at the commit in `plugins.lock`, and that it starts and answers within 10 s. It runs the plugin on its own with an empty temporary data folder, prints a line per check and exits 1 if any fails.

A plugin's commands show in the palette under their titles ("Tally: reset this tab"). A plugin's keys are changed in Settings, under Keys, like InOut's own. In `settings.json` a command's id is its name in `keys` (`{"tally.reset": "ctrl+shift+r"}`, or `""` for none). When two plugins want the same key, the one installed first has it, after your `keys` setting is applied: moving the first one's command to another key frees it for the second. A plugin's direct key always has ctrl, alt or cmd in it, so a plugin never takes ordinary typing. A plugin's panel opens as a float over the terminal and takes every key but the window's own while it's up, Esc included. A plugin's badges show at the right of its sessions' rows in the sessions list, and its text and counts at the right of the bottom bar. When a plugin crashes three times in five minutes it's stopped until InOut next starts, and the bottom bar says so once.

InOut comes with four plugins built in: Decisions, Notes, Links and the weekly suggestions. They're compiled into `inout` and run as `inout builtin <id>`. They're granted their permissions without asking, `inout plugin list` shows them as built in, and they can't be removed, only turned off.

`inout plugin off <id>` turns any plugin off and `inout plugin on <id>` turns it on again. Its settings and data stay. When a session runs either, InOut's window asks you first.

You can ask an agent to run a plugin's command ("which links has this session printed?"). InOut's window asks you each time, unless the plugin marks the command as one agents may run. Installing or updating the plugin says which those are and asks. An agent reads a list as text, without opening it in your window, and choosing a row in it always asks.

What's installed is in `plugins.json` and `plugins.lock` beside `settings.json` (so a dotfiles repo can carry them). The plugin folders and data are under `~/.local/share/inout/` in `plugins/` and `plugin-data/`, and each plugin's log is `plugin-<id>.log` there. Writing a plugin is covered in `docs/plugins.md`, with `plugins/tally/` as the example.
