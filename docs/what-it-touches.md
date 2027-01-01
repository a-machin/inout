# What it changes, spends and sends

This page lists every file InOut writes outside its own folders, what it uses of your Claude plan, and what leaves your computer.

## What it changes on your computer

`inout setup` makes these changes, and prints each one.

| What | Where | Does it ask? |
| --- | --- | --- |
| InOut itself | `~/.local/bin/inout`, and `inout.old` beside it after an update | No |
| Hooks for Claude Code | `~/.claude/settings.json`. Only InOut's own hooks are added, changed or taken out | No |
| An MCP server called `inout` | Claude Code's own list for your user: setup runs `claude mcp add --scope user` | No |
| `~/.local/bin` on your `PATH` | `.zshrc`, `.bashrc` or `.profile`, when it isn't there already | Yes |
| On Linux, a font setting so emoji draw | `~/.config/fontconfig/conf.d/60-inout-color-emoji.conf` | Yes |

When InOut starts, it also puts its Claude Code hooks and MCP server right if they point at an InOut that has gone, and says so. It adds any hook a newer InOut needs without saying.

These are written later:

| What | Where | Does it ask? |
| --- | --- | --- |
| Decisions your sessions put to you, and your answers | `~/.claude/decisions`, in a folder for each repo | No |
| Weekly suggestions you accept | The instruction files they change, such as `CLAUDE.md`, skills and settings | Yes, you accept each one |
| A copy of your setup | `~/inout-setup.json`, or a file you name | Only when you run `inout config save` |
| A project as plain files | `~/<project>-project`, or a folder you name | Only when you run `inout project export` |

### Its own folders

- `~/.config/inout` has your settings, themes, roles and agents, and the list of plugins.
- `~/.local/share/inout`, which these pages call the state folder, has everything else: tabs, projects, notes, the forum and board, logs, and a copy of what was said in your sessions, for search. That copy has passwords and keys taken out where InOut spots them. Notes, forum posts and decisions are kept as they were written.
- `~/.local/share/inout/instructions.git` is a history of your instruction files, kept on your computer: `~/.claude/CLAUDE.md`, `~/.claude/settings.json`, your skills and Claude's memory files, and InOut's roles and settings. InOut looks for changes every five minutes, so the weekly suggestions can be undone. It does this with weekly suggestions off, too. Files that look like secrets are left out by their names, and values in settings files that could be secrets are blanked. The other files are kept as they are, so a password in your `CLAUDE.md` stays in the history.

`INOUT_CONFIG_DIR` and `INOUT_STATE_DIR` move the two folders.

### In your repos

- A tab's note, and the summary InOut keeps of a Claude session, go in `~/.local/share/inout/tab-notes`, not in the repo. If a repo already has a `.nvim/fterm/notes` folder, InOut keeps that repo's notes there instead.
- When a session is started in a worktree of its own, InOut makes the worktree beside the repo, with a new branch. Trying a job several ways makes two to four. They stay until you delete them.

InOut never pushes, pulls or commits in your repos by itself. Your agents may.

### How Claude behaves in it

- Claude's own question box is turned down, and the session is told to put the question in the Decisions tab. `inout plugin off decisions` stops that.
- A session can't run `pkill` or `killall`, as what they match can be your other sessions, or start a second copy of a dev server that's running. `stopPkill` and `stopServerCopies` in [Settings](settings.md) turn those off.
- Claude Code's own permission questions are as you have them. InOut starts Claude with no permission flags.
- Each Claude in a tab loads a small add-on of InOut's, and zsh starts with a few lines of InOut's before your own files. None of your files are changed for either.

## What it uses of your Claude plan

"InOut's token use" in Settings is `high` to begin with. Set it to low and most of this stops at once. Your own sessions aren't changed by it, and they usually use far more. Settings says about how much InOut's calls come to in a day, once it has counted a full one.

These happen by themselves:

| What | Set to low |
| --- | --- |
| A small Claude writes a session's summary after each of its turns (Haiku, unless you choose Sonnet) | Stops. `r` in a session's record writes one |
| Sonnet checks each decision a session puts to you, for whether it's clear and new. Haiku checks how easy it is to undo, when the session would settle it itself | Stops. Each says it wasn't checked, and `v` checks it |
| A small Claude writes up the answer to a quick question | Stops. The answer is still in the question's tab |
| On Mondays at 09:00, a session suggests changes to your instruction files | Stops. You can start one |
| The main harness gets a first message when it starts | Stops. It waits for you |
| A main agent is asked, once, what its project is about | Stops |
| A forum post wakes the sessions it names | Partly. A post marked as able to wait comes with the session's next turn, and one to everybody wakes nobody. Others still wake the sessions they name |
| Short notes to sessions: another session is changing the same place, your message has several points, names of dev servers, [loose ends](sessions.md#loose-ends) to record | Stops |
| A session that asked you something in chat is sent back to put it in the [Decisions tab](sessions.md#notifications) | Stops. InOut tells you about the question instead |
| A main agent is told when a session under it stopped part way | Kept |
| Notes that a command was stopped, a wait has ended, a post was corrected, who a post woke, or text was taken out | Kept, some of them shorter |
| Each Claude session is given InOut's instructions and tools as it starts | Kept |

These happen only when you ask for them, or say yes to an agent that does, so low doesn't stop them: improving a prompt, trying a job several ways, a tour of a change, sending a session back to finish its loose ends, finishing up and carrying on. Closing questions are off until you turn them on.

A usage limit for one project is separate: see [A usage budget](sessions.md#a-usage-budget).

## What it sends

There's no telemetry, no account and no server of ours. These are all the connections InOut makes itself:

| What runs | When | What goes out |
| --- | --- | --- |
| A look for a new release | A minute after it starts, then every six hours, unless "Look for new releases" is off or you built InOut yourself. Also when you run `inout update` | A download of the newest release's list of files (`checksums.txt`) from GitHub. It sends nothing about you or your InOut beyond what any download does, such as your IP address |
| A new release's notes, and the release | The notes when there's one to ask you about. The release once you say yes, or by itself with "Install updates automatically" on | Downloads from GitHub |
| `git clone` | When you install a plugin from an address | A request to that address |
| `claude` | For the calls in the list above | To Anthropic: see below |
| `gh` | When a session asks to be woken by a pull request, a run, an issue or a release | Requests to GitHub that only read |

What goes to Anthropic in each:

- **A summary:** the session's last turn, with the tools it ran and some of what they gave back, its branch and the summary so far. Passwords and keys InOut recognises are taken out first.
- **A check on a decision:** the decision as the session wrote it, with the titles and answers of recent ones. Nothing is taken out.
- **Improving a prompt** (Sonnet): your draft and your `~/.claude/CLAUDE.md` as they are, and the session's recent messages, summary, project, repo and branch with passwords and keys taken out.
- **The weekly suggestions:** this is a Claude session. It reads a digest of your week made on your computer, with project names and the names of commands, and a copy of your instruction files. What you typed isn't quoted unless you turn that on.

Agents and plugins are programs of their own. What they send is up to them and their settings.
