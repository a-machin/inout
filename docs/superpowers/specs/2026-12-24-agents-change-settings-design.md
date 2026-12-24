# Agents change settings when you ask

One tool, `settings`, and the command `inout settings` for agents that aren't Claude. This piece covers a project's own settings. InOut's own come next, through the same tool.

Example: you tell a project's main agent "make this one green and stop its notifications". It sets `colour` and `notify`, and each answer says how to put the old value back.

## How it works

- `project` says whose settings: an id, a name, or `this` for the session's own project. With none it's an error for now, as that will mean InOut's own.
- With nothing else it lists everything a project can have, what each is for, its value and where that came from. The tool itself names only a few, so it costs little in every session, and a new setting needs no change to it.
- `name` with `value` sets one, and with `clear` takes it out. The values are checked by the same code as the settings page.
- The project's name and repo are in the list too, as on the page.
- The answer has `undo`: `set colour to "#88c0d0"`, or `clear colour` when the project had none of its own. Changing the agent takes its model out, so that undo says both.

## Who may

| | Read | Change |
| --- | --- | --- |
| The harness and any main agent | any project's | any project's |
| Any other session, and a Claude in a float | its own project's | none |

A main agent can change another project's, as it can archive or rename one's tabs. Each change is a line in `main-agent-acts.jsonl`. None of them asks you first: a project can't have a setting that names a program to run (`shell`, `view`, `edit`), and each can be undone.

## Asked once

A main agent whose project says nothing about itself is asked once to write it, with a prompt you've given it anyway. See `2026-12-23-project-about-design.md`.

## Next

InOut's own settings and themes, through the shared list of changes, so you or an agent can undo either's. The risky ones ask you in InOut's window first.
