# InOut

Say what to build. Decide what matters. InOut runs your coding agents in one terminal: a main agent plans the job with you and runs the sessions, and you're asked when it's yours to decide.

**[Try it in your browser](https://a-machin.github.io/inout/)**: a mock-up you can play with, and nothing to install.

![Four agents are working. The one called Login page turns purple because it needs permission to run a command. ctrl+shift+g goes to it, the answer is yes, and it carries on working.](docs/images/needs-you.gif)

*InOut with a made-up project and stand-in agents. In InOut `^` is ctrl, `⇧` shift and `⌥` alt. The other pictures are of a narrower window, where the lists on the left shrink to a strip of symbols.*

- **Main agents run the job.** Say what you want in a sentence. A small job gets one session. For a bigger one, a main agent shows you how it would split the work, and once you say go it starts a session for each part. They tell each other what they've settled in the project's forum, and the main agent starts the next part when the one before it is done.
- **Questions that make sense on their own.** A session's question says what it checked, gives an example, and sets out the options with the one it would pick. After you answer there are five seconds to undo it, and then the session carries on.

  ![A question waits under a session: which recipes should come first in a search. ctrl+shift+d opens it with its options, enter sends the first one, there are 5 seconds to undo it, and then the agent gets the answer and carries on.](docs/images/answer.gif)

- **You set how much they decide.** From "Nothing", where you're asked everything, to "Everything it can", where a session still asks before a push, a pull request, a deploy or a message to somebody. Set it for a project or a single session. What they settle by themselves is listed, and you can overrule it. ([How it works](docs/sessions.md#how-much-a-session-decides))
- **Themes.** 13 come with it, light and dark, or make your own from seven colours.
- **Make it yours.** Change any key, the layout, each project's colour, the roles your agents work in and how you're told about things, in Settings or by asking a session. [Plugins](docs/plugins.md) can add the rest, and one setting, [InOut's token use](docs/settings.md), turns down what it uses of your plan.
- **Nothing stops when you close the window.** Sessions and shells carry on, and are there when you open it again. After a restart of the computer, Claude sessions pick up their conversations.

  ![An agent is part-way through resizing 2400 photos. ctrl+b then d closes the window and leaves an empty shell. Typing inout opens it again: all 2400 are done, and the agent is asking to run its next command.](docs/images/close.gif)

- **One box finds the rest.** Type a few letters of a session, a project, an action or a setting.

  ![ctrl+alt+p opens a search box over the window. Typing frost leaves one session, Frost warnings in the Garden notes project, with an offer to ask Claude under it, and enter goes to the session.](docs/images/find.gif)

- **Any program works in a tab.** Claude Code gets the most from it, and main agents need it. Plain shells and [other agents](docs/agents.md) work too. Codex is set up, but hasn't been tried in a real session yet.

If you use one agent in one terminal, you probably don't need it. It's for when there are several, and you lose track of which one asked you something.

## Install

You need a Mac or Linux. [Claude Code](https://claude.com/claude-code) is optional. Without it you still get tabs and projects, but no main agents or summaries, and InOut can tell less about what a session is doing. With no agent on the computer, the install ends by saying setup isn't finished. InOut is installed all the same: run `inout`, or `~/.local/bin/inout` if your shell can't find it. Windows isn't supported.

```
curl -fsSL https://raw.githubusercontent.com/a-machin/inout/main/install.sh | sh
```

This downloads the newest release, checks it, puts it at `~/.local/bin/inout` and connects it to Claude Code if you have it. It never uses `sudo`, and you can [read the script](install.sh) first. InOut then asks GitHub every six hours whether there's a newer release, and asks you before it installs one. If that folder isn't on your `PATH`, it offers to add it, and you then open a new terminal. Install Claude Code later and run `inout setup` to connect it.

## Your first five minutes

1. Run `inout`. With Claude Code installed it opens the **main harness**: a Claude you can ask to start work, or about any session. If it asks you to sign in or to trust its folder, answer it there. With no Claude Code, the window is empty and says which keys open something.
2. Press `ctrl+t` for a shell, `cd` to a repo of yours and run `claude`, as you would anywhere.
3. `ctrl+b` is the prefix, as in tmux: press it, let go, then press another key. Try `ctrl+b` then `c`, which opens another Claude. Wait after `ctrl+b` and a list of every key pops up.
4. Go through what's open with `ctrl+b` then `n` or `p`, or click one in the list. When one needs you, its row turns purple, and `ctrl+b` then `g` goes there.
5. For a bigger piece of work, open the main harness (`ctrl+b` then `space`) and tell it what you want. It makes a project and starts the sessions.
6. Press `ctrl+b` then `d` to close the window. Everything keeps running. `inout` opens it again.

![InOut's window: projects on the left, one project's sessions beside them with their state, and the open session on the right](docs/images/window.png)

*The whole window, with a bigger made-up project open. Names such as 5K1 are ones a main agent gives the parts of a bigger job.*

| What it does | Key | After `ctrl+b` |
| --- | --- | --- |
| New shell | `ctrl+t` | `t` |
| New Claude | | `c` |
| Go to what needs you | `ctrl+shift+g` | `g` |
| Answer the open session's question | `ctrl+shift+d` | `i` |
| Next / previous session | `ctrl+shift+n` / `ctrl+shift+p` | `n` / `p` |
| Move between the lists and the terminal | `ctrl+shift` with an arrow | an arrow |
| The main harness | `ctrl+shift+space` | `space` |
| Find a session, a project, an action or a setting | `ctrl+alt+p` | `/` |
| Copy mode, to scroll back and copy | `ctrl+x` | `[` |
| Help | `ctrl+shift+?` | `?` |
| Close the window and leave everything running | | `d` |

Some terminals keep a few of the direct keys for themselves. The ones after `ctrl+b` work everywhere. Every other key goes to the program in the tab, and `ctrl+b` twice sends it a `ctrl+b`. You can [change any of them](docs/settings.md#your-own-shortcuts).

## What it changes on your computer

- **Claude Code's settings.** Setup adds hooks to `~/.claude/settings.json`, without asking first, which tell InOut what each session is doing, and an MCP server called `inout`, which lets a session use InOut. Your other settings and hooks stay as they are.
- **Its own folders.** Settings are in `~/.config/inout`, and decisions your sessions put to you are in `~/.claude/decisions`. Tabs, projects and logs are in `~/.local/share/inout`, with a copy of what's said in your sessions so you can search it, and a history of your instruction files such as `CLAUDE.md`. All of it stays on your computer.
- **Your repos.** Notes and summaries are kept out of them. InOut makes a worktree and a branch when you or an agent asks for a session to have its own.
- **How Claude behaves.** Claude's own question box is turned down in InOut's tabs, and its questions go in the Decisions tab instead. `inout plugin off decisions` puts that back. Claude is also refused `pkill` and `killall`, which can stop your other sessions.
- **Updates.** It looks for a new release every six hours and installs it. "Install updates automatically" in Settings turns that off.

[Taking InOut out](docs/install.md#taking-inout-out) is five short steps. [What it changes, spends and sends](docs/what-it-touches.md) has every file.

## What it uses of your Claude plan

Your own sessions use what they'd use anywhere. InOut adds some of its own: a small Claude (Haiku) writes a summary after each turn of a session, and Sonnet checks each question a session puts in the Decisions tab. Once a week a session suggests changes to your instruction files. The main harness gets a first message when InOut starts, and each session is given InOut's instructions and tools.

To stop most of it, set "InOut's token use" to low in Settings, or `"tokenUse": "low"` in `~/.config/inout/settings.json`. [The full list](docs/what-it-touches.md#what-it-uses-of-your-claude-plan) says what stops and what's left.

## What it sends

InOut has no account and no telemetry. By itself it runs `git fetch` for updates, Go to build them, `gh` when a session asks to be woken by something on GitHub, and Claude Code for the calls above, which go to Anthropic as your own sessions do. Agents and plugins talk to whatever they talk to.

InOut runs as you, and so does every agent in it. It guards against an agent's mistakes, but it isn't a sandbox. [SECURITY.md](SECURITY.md) says what it trusts and how to report a problem.

## Known limits

- This is a first release, used mostly on a Mac so far. It's built for Linux too, but this release hasn't been tested there.
- Main agents, summaries and weekly suggestions work only with Claude Code.
- It wants a wide window: 140 columns shows everything. Under that the projects list gets narrower, under 120 both lists become a thin strip, and under 86 only the session shows.
- Codex support is written from Codex's own documentation and help, and hasn't been tried in a real session. It doesn't pick up its conversation after a restart unless you [add a hook](docs/agents.md).

## More

- [The docs](docs/README.md): every key, setting and command. Help in InOut (`ctrl+shift+?`) has most of them.
- [Contributing](CONTRIBUTING.md): from a clone to a change you can see running.
- [Report a bug or suggest something](https://github.com/a-machin/inout/issues/new/choose).
