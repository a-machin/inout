# Claude's commands through its definition

InOut's own Claude is started and resumed from `internal/agent/claude.json`, as Codex and a person's own version of Claude already are. Its flags are written down there and nowhere else. No command line changes.

Example: a renamed tab on a role and Opus still resumes with `claude --agents {...} --agent digger --resume <id> --model opus --name=Deep hole`. Before, the server put that together itself, from two copies of the flags. Now the definition does.

## Every line stays the same

`internal/server/testdata/claude-lines.txt` has 1,104 command lines recorded from the build before this change, and the tests compare each one argument for argument. They cover:

- a start, a start with a prompt, a restart, a reload, waking from sleep, and starting afresh when the conversation has gone
- each of those with no role, a plain role, a role with its own model, a role for Claude, a role for Codex and a role that limits plugins
- each with no model, one chosen for the session and a default one, and with and without a name
- the harness (first and fresh), a main agent, a one-session project, the weekly look, a plugin's tabs, a session opened from search, and one closed and reopened
- a state file from before InOut kept a tab's agent, and one from a newer build
- a person's own Claude, both one that only changes what's shown and one with its own command

Nothing makes that file again. A line that has to change is a decision, not an update.

## What builds a line now

| Line | Before | Now |
| --- | --- | --- |
| Start | the definition | the definition |
| Resume, wake, reload, starting afresh | by hand, with a role's flags from `internal/roles` | the definition, in `resumeCommand` and `freshClaude` |
| A role's flags | `Role.Argv`, a second copy | the definition. `Role.Argv` goes |
| The model kept in a tab's saved arguments | `--model` by hand | the definition's `model`, both to write it and to find it |
| The name of a renamed tab | `--name=` by hand | the definition's `sessionName` |

One thing looks odd and stays. A role can name its own model while the session was started on another. At the start the role's model is left out. At a resume it's given with the role, and the chosen one follows as `--model`. That's what the recording shows, so that's what the definition is asked for.

`claude --resume --some-option` is read as a conversation called `--some-option`, which the definition refuses as an id. A reload before Claude has said which conversation it's in still gives back what was typed, as before.

## The saved record doesn't change

The model stays in `claudeArgs` as `--model <name>`, where older builds look for it and where older tabs have it. A person's own Claude with a different flag for the model has it saved the same way, as now, and it's changed to its own flag when the command is built.

## A person's own Claude

The harness, main agents and the weekly look run a person's own `claude.json` when there is one. They did before this, so they still do. When it can't be used, InOut's own is.

An agent of another name that extends Claude isn't used for them.

## Without Claude

The harness isn't started and the weekly look isn't tried when no tab could start Claude, by the check the list of agents uses (`cantRun`). Nothing is said, and nothing is put in the log each minute. A weekly run already going is still followed to its end, as only the start of one needs Claude. A person's own `claude.json` that names another program is judged by that program.

Both look each time, so once Claude is installed somewhere on the PATH InOut's server has, they work without a restart: the harness when it's next opened, the weekly look within a minute when one is due.

`inout improve run` is someone asking, so it still says what's wrong.

`project_create` refuses before it makes anything, with the reason, as a project's main agent runs on Claude. A project that someone set to keep its main agent running still tries to, as they turned that on.

## Not in this

The other rows of what's left of Claude: working out from its command whether a Claude is in its first conversation, a plugin's options, listing Claude's plugins, and the rest.
