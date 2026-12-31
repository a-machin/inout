# What it changes, spends and sends

This page lists every file InOut writes outside its own folders, what it uses of your Claude plan, and what leaves your computer.

## What it changes on your computer

`inout setup` makes these changes, and prints each one.

| What | Where | Does it ask? |
| --- | --- | --- |
| Hooks for Claude Code | `~/.claude/settings.json`. Only InOut's own hooks are added, changed or taken out | No |
| An MCP server called `inout` | Wherever `claude mcp add --scope user` puts it | No |
| `~/.local/bin` on your `PATH` | `.zshrc`, `.bashrc` or `.profile`, when it isn't there already | Yes |
| On Linux, a font setting so emoji draw | `~/.config/fontconfig/conf.d/60-inout-color-emoji.conf` | Yes |

When InOut starts, it also puts its Claude Code hooks and MCP server right if they point at an InOut that has gone, and says so.

### Its own folders

- `~/.config/inout` has your settings, themes, roles and agents, and the list of plugins.
- `~/.local/share/inout` has everything else: tabs, projects, notes, the forum and board, logs, and what was said in your sessions so that you can search it, with passwords and keys taken out where InOut spots them.
- `~/.local/share/inout/instructions.git` is a history of your instruction files, kept on your computer: `~/.claude/CLAUDE.md`, `~/.claude/settings.json`, your skills and Claude's memory files, and InOut's roles and settings. InOut looks for changes every five minutes, so the weekly suggestions can be undone. Files that look like secrets are left out by their names.

`INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` move the two folders.

### In your repos

- A tab's note, and the summary InOut keeps of a Claude session, go in `.nvim/fterm/notes` in the repo's main checkout. That folder shows in `git status`. Add `.nvim/fterm/` to your ignore file if you don't want to see it.
- When a session is started in a worktree of its own, InOut makes the worktree beside the repo, with a new branch.

InOut never pushes, pulls or commits in your repos by itself. Your agents may.

## What it uses of your Claude plan

"InOut's token use" in Settings is `high` to begin with. Set it to low and most of this stops at once. Your own sessions aren't changed by it, and they usually use far more. Settings says about how much InOut's calls come to in a day, once it has counted a full one.

These happen by themselves:

| What | Set to low |
| --- | --- |
| A small Claude writes a session's summary after each of its turns (Haiku, unless you choose Sonnet) | Stops. `r` in a session's record writes one |
| A Claude checks each decision a session puts to you: whether it's clear and new (Sonnet), and as easy to undo as it says (Haiku) | Stops. Each says it wasn't checked, and `v` checks it |
| A small Claude writes up the answer to a quick question | Stops. The answer is still in the question's tab |
| On Mondays at 09:00, a session suggests changes to your instruction files | Stops. You can start one |
| The main harness gets a first message when it starts | Stops. It waits for you |
| A main agent is asked, once, what its project is about | Stops |
| A forum post wakes the sessions it names | Held. A post waits for the session's next turn |
| Short notes to sessions: another session is changing the same place, your message has several points, names of dev servers, loose ends to record | Stops |
| A session that asked you something in chat is sent back to put it in the decisions pane | Stops. InOut tells you about the question instead |
| Notes that a command was stopped, a wait has ended, a post was corrected or text was taken out | Kept, some of them shorter |

These happen only when you ask for them, so low doesn't stop them: improving a prompt, trying a job several ways, a tour of a change, sending a session back to finish its loose ends, finishing up and carrying on. Closing questions are off until you turn them on.

A usage limit for one project is separate: see [A usage budget](sessions.md#a-usage-budget).

## What it sends

There's no telemetry, no account and no server of ours. These are all the connections InOut makes itself:

| What runs | When | What goes out |
| --- | --- | --- |
| `git fetch` in InOut's own clone | A minute after it starts, then every six hours, when InOut updates itself | A request to GitHub, or wherever you cloned from |
| `go build` | When there's a new release | Go may download the packages InOut is built from |
| `git clone` | When you install a plugin from an address | A request to that address |
| `claude` | For the calls in the list above | To Anthropic: see below |
| `gh` | When a session asks to be woken by a pull request, a run, an issue or a release | Requests to GitHub that only read |

To write a summary, InOut sends Claude the last turn of the session, its branch and the summary so far. To check a decision, it sends the decision. Passwords and keys InOut recognises are taken out of a turn first. To improve a prompt, it sends your draft and your `~/.claude/CLAUDE.md` as they are, with the session's recent messages.

The weekly suggestions read a digest made on your computer. What you typed isn't quoted in it unless you turn that on.

Agents and plugins are programs of their own. What they send is up to them and their settings.
