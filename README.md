# InOut

InOut is a terminal app for working with several coding agents at once. It keeps your Claude Code sessions, other agents and shells running in the background, and shows which are working, which have finished and which are waiting for you.

![InOut's window: projects on the left, one project's sessions beside them with their state, and the open session on the right](docs/images/window.png)

*A made-up project, with sample sessions.*

It's for you if you run more than one agent at a time and lose track of which one asked you something. If you use one agent in one terminal, you probably don't need it.

- **Nothing stops when you close the window.** Sessions and shells carry on, and are there when you open it again. After a restart of the computer, Claude sessions pick up their conversations.
- **You see what needs you.** A session that asks a question or wants permission turns purple, and one key takes you to it.
- **Sessions are kept by project.** Each project has its sessions, notes, a forum its agents post to, and a board. A main agent can plan a bigger job and start sessions under it.
- **Any program works in a tab.** Claude Code gets the most from it. [Other agents](docs/agents.md), such as Codex, and plain shells work too.

## Install

You need a Mac or Linux, `git`, and [Go](https://go.dev/dl/) 1.26 or newer. [Claude Code](https://claude.com/claude-code) is optional, but projects' main agents, summaries and most of what InOut knows about a session need it. Windows isn't supported.

```
git clone https://github.com/a-machin/inout ~/.local/share/inout/source && ~/.local/share/inout/source/scripts/setup
```

This builds InOut, puts it at `~/.local/bin/inout` and connects it to Claude Code if you have it. If that folder isn't on your `PATH`, it offers to add it, and you then open a new terminal. Install Claude Code later and run `inout setup` to connect it.

## Your first five minutes

1. Run `inout`. With Claude Code installed it opens the **main harness**, a Claude that looks after everything else. With none, the window is empty and says which keys open something.
2. Press `ctrl+t` for a shell, or `ctrl+b` then `c` for a Claude. `ctrl+b` is the prefix: press it, let go, then press the next key. Wait after it and a list of every key pops up.
3. Start a few. `ctrl+shift+n` and `ctrl+shift+p` go through them, or click one in the list.
4. When one needs you, its row turns purple. `ctrl+shift+g` goes there.
5. For a bigger piece of work, tell the main harness what you want (`ctrl+shift+space` opens it). It makes a project and starts the sessions.
6. Press `ctrl+b` then `d` to close the window. Everything keeps running. `inout` opens it again.

| Key | What it does |
| --- | --- |
| `ctrl+t` | New shell |
| `ctrl+b` then `c` | New Claude |
| `ctrl+shift+g` | Go to what needs you |
| `ctrl+shift+n` / `ctrl+shift+p` | Next / previous session |
| `ctrl+shift+h` `j` `k` `l` | Move between the lists and the terminal (arrows work too) |
| `ctrl+shift+space` | The main harness |
| `ctrl+alt+p` | Find a session, a project, an action or a setting |
| `ctrl+x` | Copy mode, to scroll back and copy |
| `ctrl+shift+?` | Help |
| `ctrl+b` then `d` | Close the window and leave everything running |

Some terminals keep a few of these for themselves. Each one also has a key after `ctrl+b`, which works everywhere, and you can [change any of them](docs/settings.md#your-own-shortcuts).

## What it changes on your computer

- **Claude Code's settings.** `inout setup` adds hooks to `~/.claude/settings.json`, which tell InOut what each session is doing, and an MCP server called `inout`, which lets a session use InOut. Your other settings and hooks stay as they are.
- **Its own folders.** Settings are in `~/.config/inout`, and everything else is in `~/.local/share/inout`.
- **Updates.** It looks for a new release every six hours and installs it. "Install updates automatically" in Settings turns that off.

To take it out, run `inout setup --uninstall`, then follow [Taking InOut out](docs/install.md#taking-inout-out). [What it changes, spends and sends](docs/what-it-touches.md) has every file, notes kept in your repos among them.

## What it uses of your Claude plan

Your own sessions use what they'd use anywhere. InOut adds some of its own: a small Claude (Haiku) writes a summary after each turn of a session, and Haiku or Sonnet checks each decision a session puts to you. Once a week a session suggests changes to your instruction files. Some short notes are added to sessions, too.

To stop nearly all of it, set "InOut's token use" to low in Settings, or `"tokenUse": "low"` in `~/.config/inout/settings.json`. [The full list](docs/what-it-touches.md#what-it-uses-of-your-claude-plan) says what stops and what's left.

## What it sends

InOut has no account and no telemetry. By itself it runs `git fetch` for updates, and Claude Code for the calls above, which go to Anthropic as your own sessions do. Agents and plugins talk to whatever they talk to.

InOut runs as you, and so does every agent in it. It guards against an agent's mistakes, but it isn't a sandbox. [SECURITY.md](SECURITY.md) says what it trusts and how to report a problem.

## Known limits

- This is a first release, used mostly on a Mac so far. It's built for Linux too, but this release hasn't been fully tested there.
- Main agents, summaries, quick questions and weekly suggestions work only with Claude Code.
- It wants a wide window. Under 120 columns the lists shrink, and under 86 only the session shows.
- Codex doesn't pick up its conversation after a restart unless you [add a hook](docs/agents.md).

## More

- [The docs](docs/README.md): every key, setting and command. Help in InOut (`ctrl+shift+?`) has most of them.
- [Contributing](CONTRIBUTING.md): from a clone to a change you can see running.
- [Report a bug or suggest something](https://github.com/a-machin/inout/issues/new/choose).
