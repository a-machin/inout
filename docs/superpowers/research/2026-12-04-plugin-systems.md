# Plugin systems: research for InOut

This document looks at how VS Code, Zed, WezTerm and Neovim do plugins, with Zellij, tmux (tpm) and kitty's kittens as terminal precedents closer to InOut's shape, and recommends a plugin system for InOut. It feeds the "Plugins (between stages 2 and 3)" section of `docs/roadmap.md`. Nothing here is decided: the recommendation is a starting point for A to pick from.

Already decided, so treated as fixed here: plugins run in their own process, and each is described by a manifest file. The first plugin is the decisions pane (today the Claude Code mod in `~/claude-decisions`), moved into InOut and redesigned in its own repo.

Facts below come from each project's own docs or source, linked under Sources. Where a page didn't say something and I've filled it in from what I know of the project, it says so.

## Glossary

| Term | Means here |
| --- | --- |
| Host | The program plugins plug into. For InOut, the server. |
| Manifest | A file in the plugin that says what it is and what it adds, read by the host without running the plugin (VS Code's `package.json`, Zed's `extension.toml`). |
| Contribution | Something a manifest declares the plugin adds: a command, a key, a panel. VS Code calls these "contribution points". |
| Activation event | What makes the host start a plugin: a command being run, a panel being opened, startup. Lets plugins that aren't being used stay stopped. |
| Capability / permission | Something a plugin asks to be allowed to do (read pane contents, run commands), which the host can refuse. |
| Host API | What a plugin can call on the host, and the events it can hear. Its version is what a plugin says it needs. |

## What InOut needs from it

From the roadmap and A's brief, plugins should be able to add palette entries (commands), keys, a panel like the docked help, decorations on tab-bar rows, popups, and Claude tools through `inout mcp`, and react to tab and Claude events. A broken plugin can't take InOut down.

What InOut already has that shapes this:

- One binary that runs as holders, the server, the app and commands. The server owns all tab state, survives app restarts and outlives several attached windows.
- A JSON-lines protocol over `~/.config/inout/inout.sock` (`internal/protocol`), version 1, with a one-shot `call` message (`op`, `caller`, `args`) used by `inout look`, `offer` and the hook.
- Floating terminals are already holder-backed tabs the tab bar doesn't list. So "a terminal the server keeps running and the app shows somewhere other than the main area" exists.
- `inout mcp`, a stdio MCP server built on `modelcontextprotocol/go-sdk`.
- The build's version is a free-form string set at link time (`dev` by default), not semver.

## How each one does it

### VS Code extensions

**Manifest.** `package.json`. Required: `name`, `version` (semver), `publisher`, `engines`. `engines.vscode` is a semver range of VS Code versions the extension works with, and "cannot be `*`". Optional and important: `activationEvents`, `contributes`, `extensionKind` (run near the UI or near the workspace in remote setups), `capabilities` (how it behaves in untrusted or virtual workspaces) and `extensionDependencies`.

**Contributions.** Declarative JSON under `contributes`, read without running extension code: `commands` (title, category, icon; shown in the Command Palette by default), `menus` (where a command appears, including `commandPalette`), `keybindings` (key, per-platform overrides, a `when` clause), `views` and `viewsContainers` (panels in the activity bar or bottom panel), `configuration` (settings with a schema). `when` clauses are boolean expressions over context keys such as `editorTextFocus`, so a key only works where it makes sense.

**Activation.** `onCommand`, `onLanguage`, `onView`, `workspaceContains`, `onStartupFinished`, or `*` (every startup, discouraged). Since 1.74, contributed commands and views activate their extension on their own, so authors don't repeat them in `activationEvents`.

**Where it runs.** In an extension host: a separate Node.js process (local or remote) or a web worker. All extensions in one host share that process. The UI process stays responsive if an extension misbehaves, but extensions can't change the UI except through the API. Custom UI that the API can't express goes in a webview, an iframe the extension talks to with `postMessage`; the docs say to use them "sparingly", as they're "resource heavy".

**Talking to the host.** The `vscode` module, a TypeScript API typed by `@types/vscode`. Under it is an internal RPC between the extension host and the UI process that authors never see. Unstable API is held behind "proposed API" that marketplace extensions can't use (from what I know of the project; not on the pages fetched).

**Install, update, discovery.** The Visual Studio Marketplace, installed from the Extensions view or `code --install-extension`, auto-updated by default.

**Isolation and security.** None at runtime: "The extension host has the same permissions as VS Code itself", so it can read and write files, use the network and run processes. Protection is around installing: since 1.97 a prompt to trust a third-party publisher on first install, marketplace malware scanning, a block list, and publish-time signing checked at install.

**Works well.** Declarative contributions mean the palette, menus and keys are known before any extension starts, so startup is fast and lazy activation is the norm. `when` clauses keep keys contextual. The API's typed surface is the version contract.

**Pain points.** One shared extension host means one busy extension slows the rest (VS Code ships "Extension Bisect" to find the culprit, and stops restarting a host that crashes repeatedly, from what I know of the project). No runtime permissions, so the security story rests on the marketplace.

### Zed extensions

**Manifest.** `extension.toml` at the root of a git repo: `id`, `name`, `version`, `schema_version` (the manifest format's own version, `1`), `authors`, `description`, `repository`. Themes, languages, snippets and icon themes are declared as files with no code. Language servers, MCP ("context") servers and debuggers need Rust.

**Where it runs.** Rust compiled to WebAssembly (`wasm32-wasip2`) and run inside Zed in a WASM runtime. The host interface is a WIT world published as the `zed_extension_api` crate. Each Zed release supports a range of API versions (Zed 0.192 runs extensions built against 0.0.1 to 0.6.0), and "extensions created using newer versions of the Zed extension API won't be compatible with older versions of Zed".

**Capabilities.** Things outside the sandbox are named capabilities, each with a scope: `process:exec` (command and args), `download_file` (host and path), `npm:install` (package). The user narrows them in settings with `granted_extension_capabilities` (an empty list blocks them all), and a call without the capability errors.

**UI.** Narrow on purpose: Zed extensions can't add arbitrary panels. They add languages, themes, slash commands, MCP servers and so on through fixed slots.

**Install, update, discovery.** A curated registry (the `zed-industries/extensions` repo), browsed from the Extensions page, where every submission is reviewed. Dev extensions install from a local folder and override the published one.

**Works well.** WASM sandbox plus scoped capabilities is the strongest isolation of the lot. An integer-ish API version range per host release is simple and honest.

**Pain points.** Rust only for code. Not being able to add panels is a frequently raised limit (from what I know of the project). Every host change needs a new WIT version.

### WezTerm

**Manifest.** None. A plugin is a git repo with `plugin/init.lua` returning a module with `apply_to_config(config, opts)`. It's loaded with `wezterm.plugin.require 'https://github.com/owner/repo'`, cloned into WezTerm's runtime folder.

**Where it runs.** In the WezTerm GUI process, in the same Lua state as the user's config. Plugins hook events with `wezterm.on`: `format-tab-title`, `update-status` and others. `format-tab-title` "is _synchronous_ and must return as quickly as possible in order to avoid blocking the GUI thread", and can't call async functions such as `wezterm.run_child_process`. `update-status` runs on a timer, never overlaps itself, and a slow handler delays the next one.

**UI.** Through config: tab titles, the status area, key tables, command palette entries (`augment-command-palette`).

**Install, update, discovery.** Clone on first `require`, `wezterm.plugin.update_all()` to pull, delete the folder to remove. The default branch only, no pinning. Discovery is community lists.

**Isolation.** None. A plugin is config code with full access.

**Works well.** Almost no ceremony, and tab-title and status hooks are exactly InOut's "tab bar decoration" case.

**Pain points.** A slow hook freezes the window, and there's no version contract or pinning, so a plugin's `main` changing can break a config on the next update.

### Neovim

**Manifest.** None: "There's no manifest or "registration" step." Files in `plugin/` run at startup, modules in `lua/` load on `require`. Neovim's guide asks plugins to arrange their own lazy loading (keep `plugin/<name>.lua` tiny, `require` inside commands), offer `<Plug>` mappings rather than taking keys, keep `setup()` for overriding defaults, add `lua/<name>/health.lua` for `:checkhealth`, and version with semver tags.

**Where it runs.** Lua plugins run in-process. Remote plugins are separate processes ("coprocesses") talking msgpack-RPC that can "call, be called, and receive events just as if the plugin's code were executed in the main process", registered by running `:UpdateRemotePlugins`, which writes a generated manifest (`rplugin.vim`). They're rarely written now that Lua is built in, but GUIs and tools still drive Neovim through the same RPC API.

**Host API versioning.** The best-specified of the lot. `nvim --api-info` or `nvim_get_api_info()` returns metadata with an integer `api_level`, `api_compatible` (the oldest level still supported) and `api_prerelease`. Signatures don't change after release apart from additive changes, event parameters are never removed or reordered, and deprecated functions stay until 2.0.

**Install, update, discovery.** Third-party managers (lazy.nvim and others), and now `vim.pack`, a built-in manager (marked experimental): git clone, a JSON lockfile to commit, and `version` as a branch, tag, commit or semver range. Updates show a confirmation buffer first.

**Isolation.** None for Lua plugins.

**Works well.** The API contract and its discoverable metadata. Health checks. The lockfile and semver-range pinning in `vim.pack`.

**Pain points.** Without a manifest, a manager can't know what a plugin adds until it runs it, which is why lazy-loading config has been the user's problem for years. One plugin's error or slow loop is everyone's.

### Zellij (terminal multiplexer)

**Manifest.** None. A plugin is a `.wasm` file loaded by URL (`file:`, `https:`, `zellij:` for built-ins, or an alias), from a layout, a key, the command line or `load_plugins` at startup. Configuration is a key-value map passed to `load`.

**Where it runs.** WASM inside the Zellij server. The plugin implements `load(config)`, `update(event) -> bool`, `pipe(message) -> bool` and `render(rows, cols)`. `update` and `pipe` return whether to redraw, and `render` prints to stdout what should appear in its pane. Events are subscribed to in `load`, arrive asynchronously with no ordering guarantee, and a hidden plugin still gets tab, pane, mode and input events.

**Permissions.** Asked for at runtime with `request_permission`, and the user answers a prompt. Seventeen of them, including ReadApplicationState, ChangeApplicationState, RunCommands, WriteToStdin, WebAccess, ReadPaneContents (without it, pane events leave out command text), InterceptInput, Reconfigure, FullHdAccess and RunActionsAsUser. Built-in plugins get every permission. Zellij remembers a grant per plugin (from what I know of the project; the permissions page doesn't say).

**UI.** A plugin is a pane: tiled, floating or a bar. Zellij's own tab bar, status bar and session manager are plugins built on the same API, which keeps the API honest.

**Messaging.** Pipes: named messages from `zellij pipe` on the command line, from keys or from other plugins, with backpressure (`block_cli_pipe_input`). A broadcast pipe reaches every plugin.

**Works well.** The built-ins are plugins. The update/render split. Fine-grained permissions that match what a terminal plugin actually wants to do.

**Pain points.** Rust in practice. The plugin API has broken between releases: from 0.38 a plugin using permission-gated commands had to add a `request_permission` call to `load` (Zellij's 0.38 upgrade guide, found through search; the page didn't load when fetched). A plugin can only draw inside its own pane, so it can't decorate someone else's.

### tmux plugins (tpm)

A plugin is a git repo with an executable `*.tmux` file, normally a shell script that calls `tmux bind-key`, `set` and so on. tpm reads `set -g @plugin 'user/repo#branch'` from `.tmux.conf`, clones to `~/.tmux/plugins/`, and runs every `*.tmux` file. Prefix `I` installs, `U` updates, `alt+u` removes what's no longer listed. No manifest, no versions beyond a branch, no isolation: a plugin is shell with the user's rights, and talks to tmux only through the `tmux` command. Status-bar plugins work by putting `#(script)` in the status format, which tmux runs on an interval.

It works because tmux's command-line interface is the API, so any language works. The pain is that nothing is declared, so two plugins binding the same key just collide.

### kitty kittens

A kitten is a Python file. `main(args)` runs as a normal terminal program in an overlay window over the current one (a separate process), and its return value goes to `handle_result(args, answer, target_window_id, boss)`, which runs inside kitty with the `boss` object. `@result_handler(no_ui=True)` skips the overlay. Kittens are bound with `map ctrl+k kitten mykitten.py`. kitty's internal API is "neither entirely stable nor documented", so the docs point kittens at `boss.call_remote_control()`, the same commands as `kitten @`, as the stable surface. Remote control can be limited with `remote_control_password`, which lists the commands each password may run.

What's useful for InOut: the UI half of a kitten is just a terminal program in a window kitty manages, and the stable boundary is the same remote-control protocol scripts use.

## Comparison

| | Manifest | Runs | Talks to host | UI it can add | Isolation | Host API versioning |
| --- | --- | --- | --- | --- | --- | --- |
| VS Code | `package.json`, rich | Separate process, shared by all extensions | Typed JS API over internal RPC | Commands, keys, menus, views, webviews | None at runtime; trust prompt and marketplace scanning | `engines.vscode` semver range |
| Zed | `extension.toml` | WASM in-process | WIT interface | Fixed slots only | WASM sandbox plus scoped capabilities | API crate version range per Zed release |
| WezTerm | None | In-process Lua | Lua API and events | Tab titles, status, palette, keys | None | None |
| Neovim | None (generated `rplugin.vim` for remote plugins) | In-process Lua, or separate process over msgpack-RPC | Lua API or RPC | Anything | None | Integer `api_level` plus a written contract |
| Zellij | None | WASM in the server | Trait calls, events, pipes | Its own pane | WASM sandbox plus runtime permission prompts | Crate version; breaking upgrades |
| tpm | None | Shell scripts at startup | The `tmux` CLI | Keys, status segments | None | None |
| kitty | None | Overlay process plus in-process handler | Remote control protocol | Overlay window, keys | Remote-control passwords | Remote control stable, internals not |

What I'd take from them:

- **Declare contributions in the manifest** (VS Code, Zed). The palette, key popup and help can list a plugin's commands and keys before it starts, and conflicts can be found at install, not at runtime.
- **Push, don't pull, for anything drawn every frame** (WezTerm's lesson). A tab decoration should be a value the plugin sets, which the app draws from, never a function the app waits on.
- **An integer API level with a written contract** (Neovim). Fits InOut, whose version isn't semver.
- **Scoped permissions that match terminal-plugin needs** (Zellij, Zed). Zellij's list is close to what InOut needs: read tab state, read pane contents, type into a tab, change tabs.
- **Built-ins on the same API** (Zellij). The roadmap already wants Asks and notes built this way.
- **A plugin's UI can be a terminal program** (kitty, Zellij). InOut already keeps hidden holder-backed tabs, so a plugin panel can be one.
- **Lockfile and semver-range pinning** (`vim.pack`), and a health check (`:checkhealth`).
- **Avoid**: one shared host process (VS Code), synchronous hooks on the draw path (WezTerm), no manifest (tpm, WezTerm, Neovim), and calling a permission system a sandbox when the plugin is an ordinary process with A's own rights.

## Options for InOut

All three run each plugin in its own process and read a manifest. They differ in how the plugin talks to InOut.

Think of InOut's server as a building's reception desk. Option A gives each plugin a dedicated phone line to reception, and reception decides what each caller may ask for. Option B gives each plugin a key to the front door, the same one the app and commands use. Option C hands each plugin a Go-specific intercom kit.

### A. The server starts each plugin and talks to it over stdio, JSON-RPC 2.0 (recommended)

**How.** The server reads every `inout-plugin.toml`, adds its declared commands, keys, panels and Claude tools to its own lists, and starts the plugin's process when one of its activation events happens. They talk JSON-RPC 2.0 over the plugin's stdin and stdout, one message per line (the framing InOut already uses). The first exchange is `initialize`, where InOut says its API level and the permissions granted, and the plugin answers with its API level, the same pattern as MCP and LSP. After that, InOut sends events the plugin subscribed to and was allowed to see (`tab/changed`, `claude/state`, `command/run`, `key/pressed`, `panel/opened`), and the plugin calls methods (`tabs/list`, `tab/decorate`, `tab/send`, `toast/show`, `popup/show`) that the server checks against its granted permissions. A panel is a hidden holder-backed tab running a command the manifest names, which the app docks like help (see Panels below). The server restarts a crashed plugin with backoff, and stops trying after three crashes in five minutes, saying so in the strip.

**Pros.**
- One supervisor, in the process that already outlives the app, so plugins carry on across app restarts and several windows see the same state.
- Permissions are enforced in one place, the server, for every call and every event.
- JSON-RPC 2.0 is what LSP and MCP use, so A, Claude and any language can read and write it; Go has the encoding already.
- stdio means no socket, no auth token and no discovery: the pipe only exists between the server and the process it started.
- Plugins can be any language. The decisions plugin can stay TypeScript if its redesign wants that, or be Go.

**Cons.**
- A second protocol beside the app's JSON-lines one.
- When the server restarts (a new build, `inout restart`), plugins restart with it, unlike holders. A plugin has to keep its own state on disk, which the decisions plugin already does.
- A plugin can't easily be run by hand for debugging. `inout plugin run <id> --foreground` (Zed has the same idea) would cover it.

**Impact.** A new `internal/plugin` package (manifest parsing, the supervisor, the RPC peer, permission checks) and hooks in the server where tabs, Claude state, the palette, keys and `inout mcp` are built. The app needs a docked-panel slot generalised from help, decoration fields on `TabInfo`, and palette and key entries that come from the server. Roughly a stage of its own, which is where the roadmap puts it.

### B. Plugins connect to the existing Unix socket as another kind of client

**How.** The server starts each plugin (or A does) with `INOUT_SOCKET` and a per-plugin token in its environment. The plugin connects, says `hello` with its token, and from then on uses `protocol.Message` like the app does, with new message types for subscribe, decorate, register and so on. This is the tmux and kitty pattern: the plugin API is the remote-control API.

**Pros.**
- Reuses the socket, the framing and the `call` path, so the first plugin works sooner.
- A plugin isn't tied to the server's lifetime and could reconnect after `inout restart`, like the app does.
- Scripts and plugins see one API.

**Cons.**
- `protocol.Message` is one struct with every field for every message, which suits two Go programs built together but is hard to document and version for outside authors.
- A token in the environment leaks to whatever the plugin runs, so permissions become "whoever has the token".
- Lifecycle (who starts it, when it's crashed, when to restart) has to be built anyway, without a pipe to tell the server.

**Impact.** Smaller at first: new message types, a token table and a subscribe mechanism in the server. Larger later, as the shared message struct grows a field per plugin need and every change touches the app's protocol too.

### C. hashicorp/go-plugin (gRPC over a local socket)

**How.** HashiCorp's library, used by Terraform, Vault and Packer. The host starts the plugin binary, they check a handshake (a magic cookie and a protocol version), and talk gRPC over a socket the library sets up. The interface is defined in protobuf.

**Pros.**
- Proven, with crash handling, versioned handshakes and logging already done.
- Typed interface, generated for both sides.

**Cons.**
- Plugins are effectively Go (other languages can speak the gRPC but the handshake is Go-shaped), so the decisions plugin's TypeScript would be rewritten.
- Adds gRPC and protobuf to a project that has neither, and changes need code generation.
- Built for request and response, not for a plugin that mostly listens to a stream of tab and Claude events.

**Impact.** A new dependency (needs A's OK), protobuf files and generated code, and the same server hooks as option A.

Rejected without a full write-up: WASM in-process (Zed, Zellij, through `wazero` in Go) gives the best isolation but isn't a separate process, which A ruled out, and Go-to-WASM plugins are awkward; Lua in-process (WezTerm, Neovim) has the same problem plus no isolation.

## Recommendation

Option A: a manifest per plugin, the server as the only host, JSON-RPC 2.0 over each plugin's stdin and stdout, an integer API level, and permissions declared in the manifest, granted once and enforced by the server.

The deciding points: plugins should live as long as the server (not the app) so every window sees the same thing, the server is the one place that can check permissions, and stdio JSON-RPC is the same shape as MCP and LSP, which Claude and A already read daily. Option B's head start doesn't last once lifecycle and permissions are built, and C ties plugins to Go.

Details I'd go with, all open to change:

**Manifest.** `inout-plugin.toml` at the plugin's root. TOML because it takes comments and Zed and Cargo use it, at the cost of one small dependency (a TOML parser, which needs A's OK). JSON would avoid the dependency and match `settings.json`.

**API versioning.** An integer `api` in the manifest, the lowest level the plugin needs. The server supports a range (like Neovim's `api_compatible` to `api_level`) and refuses to start a plugin outside it, saying why. Additive changes (new methods, events, fields) don't raise the level; removals or changed meanings do. InOut's own version string stays out of it.

**Activation.** `startup`, `command:<id>`, `panel:<id>`, `event:<name>`, as in VS Code, with commands and panels activating their plugin without being listed (as VS Code does since 1.74).

**Permissions.** Declared in the manifest, shown at install (`inout plugin install` lists them and asks), stored in `~/.config/inout/plugins.json`, and asked about again when an update adds one. Enforced on every method and event: a plugin without `tabs.read-screen` never sees screen text. These limit what a plugin can do through InOut, not what its process can do on the Mac, since it runs as A. That needs saying in the README so nobody mistakes it for a sandbox. Starting list, modelled on Zellij's:

| Permission | Lets a plugin |
| --- | --- |
| `tabs.read` | See tab records: name, project, folder, Claude state |
| `tabs.read-screen` | Read a tab's screen and scrollback |
| `tabs.write` | Open, close, rename and move tabs |
| `tabs.input` | Type into a tab |
| `tabs.decorate` | Add text to tab-bar rows and the rail |
| `claude.events` | Hear Claude hook events (session start, prompt, stop) with their payloads |
| `claude.tools` | Add tools to `inout mcp` |
| `ui.notify` | Show toasts and flag tabs |
| `ui.popup` | Show popups that take an answer |

**Contributions.** In the manifest: `commands` (id, title, optional key), `keys` (key, command, and a `when` like VS Code's, starting with a handful of contexts: `panel.<id>.focused`, `tab.kind == "claude"`), `panels`, `decorations` (which slots it writes: a tab row's second line, a badge, the rail), and `mcpTools` (name and the input schema, so `inout mcp` lists them without starting the plugin). Keys a plugin declares are checked against InOut's and other plugins' at install, and a clash is reported rather than one silently winning. A's `keys` setting can rebind any of them, plugin commands included.

**Panels.** A panel is a hidden holder-backed tab, the same as a floating terminal, running the command the manifest names (`decisions-plugin pane`), which the app docks down the right like help. The plugin draws it as an ordinary terminal program, so a Bubble Tea UI just works, it survives app and server restarts, and keys go to it when it has focus. The pane process finds the plugin's main process through an environment variable InOut sets. The other way (the plugin sends styled lines and InOut draws them, like Zellij's `render`) keeps InOut's look but means building a UI toolkit on the wire. Terminal panels first; host-drawn panels only if the look needs it.

**Decorations.** Pushed, never asked for at draw time: `tab/decorate { tab, slot, text, style }` sets a value the server keeps and sends to the app with the tab list, cleared when the plugin stops. The app's draw never waits on a plugin.

**Install and update.** `inout plugin install <path or git url>[@<tag>]`, `inout plugin list`, `update`, `remove`, `doctor` (a health check like `:checkhealth`: manifest valid, binary runs, API level supported, permissions granted). Plugins live under `~/.local/share/inout/plugins/<id>/`, with a `plugins.lock` recording the exact commit of each. A local path is symlinked, so `make install` in the plugin's repo is enough while developing. No registry: InOut is A's own tool.

**Failure.** A plugin that doesn't answer a request in time (a second, say) gets an error back to the caller, not a hang. Crashes restart with backoff, three in five minutes stops it, with a line in the strip and the reason in `server.log`.

## Draft manifest for the decisions plugin

The decisions plugin's own redesign isn't done, so this shows the shape rather than its final contents. Tool names follow today's `decisions_*` tools.

```toml
# inout-plugin.toml
schema = 1                      # this file's format
id = "decisions"
name = "Decisions"
version = "0.1.0"               # the plugin's own version, semver
description = "Claude's questions and decisions in a pane, answered by number"
repository = "git@cssh.flashcloud.nz:amachin/inout-term-plugin-agent-decisions.git"
api = 1                         # lowest InOut plugin API level it needs

[run]
command = ["bin/decisions-plugin", "serve"]   # relative to the plugin folder

activation = ["startup"]        # needed to count waiting decisions on every tab

permissions = [
  "tabs.read",                  # which tab is which Claude session and project
  "tabs.decorate",              # the waiting count on tab rows
  "tabs.input",                 # sending answers back into Claude's prompt
  "claude.events",              # session ids from SessionStart, prompts, Stop
  "claude.tools",               # decisions_add and the rest in inout mcp
  "ui.notify",                  # a toast when a decision arrives on another tab
]

[[commands]]
id = "decisions.open"
title = "Decisions: open pane"
key = "prefix D"

[[commands]]
id = "decisions.send"
title = "Decisions: send answers to Claude"
when = "tab.kind == 'claude'"

[[panels]]
id = "decisions"
title = "Decisions"
command = ["bin/decisions-plugin", "pane"]
dock = "right"
width = "40%"
toggle = "decisions.open"

[[keys]]
key = "ctrl+shift+d"
command = "decisions.open"

[[decorations]]
slot = "tab.badge"              # e.g. "◆ 2" on the tab's row and in the rail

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

What a few messages would look like on the plugin's stdin and stdout:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"api":1,"inout":"0.5.0","granted":["tabs.read","tabs.decorate","tabs.input","claude.events","claude.tools","ui.notify"],"dataDir":"/Users/<user>/.local/share/inout/plugins/decisions/data"}}
{"jsonrpc":"2.0","id":1,"result":{"api":1,"subscribe":["claude/sessionStart","claude/stop","tab/closed"]}}
{"jsonrpc":"2.0","method":"claude/sessionStart","params":{"tab":"t7","session":"<id>","project":"/Users/<user>/inout"}}
{"jsonrpc":"2.0","id":2,"method":"mcp/call","params":{"tab":"t7","tool":"decisions_add","args":{"title":"Where the config file lives","kind":"choice"}}}
{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"Added d7"}]}}
{"jsonrpc":"2.0","id":40,"method":"tab/decorate","params":{"tab":"t7","slot":"tab.badge","text":"◆ 2","style":"accent"}}
```

## Open Questions

- TOML or JSON for the manifest? TOML needs a new dependency; JSON matches `settings.json`.
- Should plugins outlive a server restart? With option A they restart with the server. Making them survive means holder-style processes and reconnecting, which is more work and may not be worth it for plugins that keep state on disk.
- Terminal panels first, or host-drawn ones? Terminal panels are less work and let the decisions plugin use Bubble Tea, but its look won't follow InOut's theme unless InOut passes the theme to it.
- How far should `when` go? A few fixed contexts is enough for the decisions plugin; a full expression language like VS Code's is a lot to build.
- Can a plugin add to the key popup after the prefix (`prefix D` above), or only direct keys? The popup is built from InOut's own actions today.
- Does sending answers back to Claude stay "type into the prompt" (`tabs.input`), or does InOut grow something more direct, through the hook, so a draft in the prompt isn't disturbed?
- Notes and Asks as built-in plugins in the same binary, or separate binaries from day one?

## Sources

VS Code
- Extension manifest: https://code.visualstudio.com/api/references/extension-manifest
- Activation events: https://code.visualstudio.com/api/references/activation-events
- Contribution points: https://code.visualstudio.com/api/references/contribution-points
- Extension host: https://code.visualstudio.com/api/advanced-topics/extension-host
- Webviews: https://code.visualstudio.com/api/extension-guides/webview
- Extension runtime security: https://code.visualstudio.com/docs/configure/extensions/extension-runtime-security

Zed
- Developing extensions: https://zed.dev/docs/extensions/developing-extensions (source: https://github.com/zed-industries/zed/blob/main/docs/src/extensions/developing-extensions.md)
- Capabilities: https://zed.dev/docs/extensions/capabilities
- `zed_extension_api` compatibility table: https://github.com/zed-industries/zed/blob/main/crates/extension_api/README.md
- Extensions registry: https://github.com/zed-industries/extensions

WezTerm
- Plugins: https://wezterm.org/config/plugins.html
- `format-tab-title`: https://wezterm.org/config/lua/window-events/format-tab-title.html
- `update-status`: https://wezterm.org/config/lua/window-events/update-status.html

Neovim
- Lua plugin guide: https://github.com/neovim/neovim/blob/master/runtime/doc/lua-plugin.txt
- API contract and metadata: https://github.com/neovim/neovim/blob/master/runtime/doc/api.txt
- Remote plugins: https://github.com/neovim/neovim/blob/master/runtime/doc/remote_plugin.txt
- `vim.pack`: https://github.com/neovim/neovim/blob/master/runtime/doc/pack.txt

Zellij
- Plugin lifecycle: https://zellij.dev/documentation/plugin-lifecycle
- Permissions: https://zellij.dev/documentation/plugin-api-permissions
- Loading plugins: https://zellij.dev/documentation/plugin-loading
- Pipes: https://zellij.dev/documentation/plugin-pipes

tmux and kitty
- tpm: https://github.com/tmux-plugins/tpm and https://github.com/tmux-plugins/tpm/blob/master/docs/how_to_create_plugin.md
- Custom kittens: https://sw.kovidgoyal.net/kitty/kittens/custom/

Process-plugin precedents
- hashicorp/go-plugin: https://github.com/hashicorp/go-plugin
- MCP lifecycle (initialize and capability exchange): https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle
