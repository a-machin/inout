# Run a second agent

start_session, new_tab, project_create and `inout tab new` can start Codex, or any agent with a file in `~/.config/inout/agents`. The session opens in a tab with its first message, model and role. With nothing chosen, everything starts as it does today.

It builds on `internal/agent` (see 2026-12-23-agent-definitions-design.md and docs/agents.md), which has the command lines and says which agent wins.

## Approaches weighed

1. One new kind of tab, `agent`, for every agent other than Claude, with the whole choice saved on the tab's record. Picked: `claude` stays true for Claude everywhere it's read today, and every feature that asks for it leaves the new kind alone.
2. Start other agents as `command` tabs with the choice beside them. No new kind, but a command tab's saved line is what a reload runs again, `asClaude` rewrites one that runs `claude --resume`, and nothing on the record says it's an agent to an older build or a plugin.
3. A kind for each agent id. A person's own ids would then be kinds, which plugins and older builds can't know.

## The record

`TabRecord.Agent` is the `agent.Choice` a session started with. It never changes, so an edited file or a changed default only affects new sessions. It's nil for a shell, a command, and a Claude from before this or one typed in a shell.

| Tab | Kind | Agent |
|---|---|---|
| Claude, a person's own `claude.json`, or a file with Claude's hooks (one that extends it) | `claude` | the choice |
| any other agent | `agent` | the choice |
| what another agent's tab comes back as after a Mac restart | `shell` | still there, and means nothing: test the kind |

An older build has no case for `agent`. It keeps one that's running, and brings back one whose program was lost as a shell that says what ran, because `LastRan` is set when the tab is made.

`agentIn(record)` is the one question to ask: it gives the agent whose tab it is, and its `Can` says what InOut can do with it.

## Which agent

The nearest wins: session, role, project, repo, global. An unknown agent is an error naming the ones there are, given before a worktree or a project is made. So is one whose program isn't installed.

These stay on Claude whatever the default is: the harness, main agents, standing sessions, the weekly improver, the window's Claude key, `--claude`, and a plugin asking for kind `claude`. The default model still counts for them when the default agent is Claude.

Claude's chosen model goes in the record's `ClaudeArgs` as `--model X`. Those are given again at every resume, so it isn't lost. A role's own model stays in the role, as now.

## The first message is never sent twice

The saved command of an `agent` tab never has the first message in it. Only the one launch does.

| Started again by | What runs |
|---|---|
| a Mac restart, or its holder lost | a shell saying what ran |
| a reload that can't move it to the new build | the saved command: the agent, with no message |
| a quick exit | nothing is tried again |
| reopening it | a shell saying what ran |

An agent with nowhere for a role's text gets it at the top of the first message, so the saved command leaves that out too. Claude resumes by its conversation, or starts a new one with no message, as now.

## Typing

InOut doesn't know another agent's state, so it never presses Enter there. The rule is at the one place text from a session or plugin is typed, so nothing goes round it. send_to_tab types the text, leaves out Enter and says so. It refuses:
- anything while the user has something half typed there, unless the caller opened the tab (as today)
- text with a line break when the agent hasn't turned on bracketed paste, as the first line could be sent
- text with other control characters, as one could end the paste

## Off for other agents

Hooks from a `claude` run inside one aren't taken, so it can't turn the tab into Claude. No state, timeline, record, sleeping, forum waking or cards. A forum post isn't pushed to one: it has to read the forum itself.

If someone runs `claude` in the shell such a tab came back as, that Claude is their own: the tab's old agent and role are dropped.

## What's said

What an agent couldn't be given (the first message, the role, or a model chosen for the session) is said in the answer, after the tab's id. The rest is left out quietly.

The Session block names the agent when it isn't the default. list_tabs and whoami give the agent's id for an `agent` tab.
