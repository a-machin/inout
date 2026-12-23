# Resuming any agent

This is how a tab running Codex, or any agent whose file says how to resume, carries on its conversation when InOut has to start its program again. It also covers a person's own version of Claude, which today is resumed with plain `claude`.

Example: a Codex session has told InOut its conversation is `0199-abc`. The Mac restarts. The tab comes back running `codex resume 0199-abc`, in the same folder, with its model and role, and nothing is sent to it.

## When it happens

| What happened | Claude | Another agent, id known | Another agent, no id |
| --- | --- | --- | --- |
| Its program was lost (the Mac restarted, a crash) | resumes, as now | resumes | a shell that says what ran, as now |
| A reload that has to start the program again | resumes, as now | resumes | a shell that says what ran. Today it starts a new conversation |
| Closed, then reopened | resumes, as now | resumes | a shell that says what ran, as now |
| Asleep, then woken | resumes, as now | never sleeps | never sleeps |

Most reloads keep the program running, and that doesn't change.

The id is only ever the exact one the agent gave with `inout report --session`. Never the latest conversation in the folder. An agent whose file has no `resume` is the last column whatever it reported.

## One function for the command

`resumeCommand(record, role)` in `internal/server/agentresume.go` gives the command for every one of those. It only builds a list, so it can be called with the tabs' lock held. Reading a role can take seconds, so the callers do that first, or call it again with the role once the lock is released (as a reload does now).

- **Claude as InOut ships it**, or a record from before agents were kept: today's command, to the letter.
- **A person's own Claude** that changes the command or any of its arguments: its own command, from the file saved with the session, with the role, the model, a plugin's arguments and the tab's name. One that only changes what's shown, such as the list of models, is the row above.
- **Another agent**: its own command, with `resume`, the role read again, InOut's tools, the model saved with the session, and the tab's name when it has one. Never a first message.

A person's own Claude whose conversation has gone starts afresh with its own command too. So does one whose file says it can't be resumed, because a main agent has to come back as Claude. The window says so, as it does now.

A definition saved in a way this build can't read is plain `claude` for a Claude, and a shell for any other.

## When the resume fails

InOut can't see whether another agent's conversation still exists, so it tries, and watches what happens.

The resume counts as failed when the program ends without InOut or the person having closed it, and either:

- it ended within 5 seconds, with an error or with nothing typed in the tab, or
- it ended within a minute with an error and nothing typed, as an agent can be slow to start on a Mac that has just come up.

One ended by a signal doesn't count: that's a Mac shutting down, or someone stopping it. Its tab closes as any does, and the tab history has its conversation.

The tab then stays where it is and becomes a shell in the same folder. The shell says what ran, and the window says "<tab> is a shell: Codex couldn't carry on". From then on it's an ordinary shell: nothing tries the resume again, at a restart or a reload. That's what stops a loop.

Any later end closes the tab, as it does now.

## Taking turns

Each resumed agent waits for its turn as each Claude does, 1.5 seconds after the last. Twenty programs starting at once is as slow for Codex as for Claude.

## The same conversation twice

Reopening a tab whose conversation is already open goes to that tab, as for Claude. For another agent both the agent and the id have to match, so an id that Codex reports is never taken for a Claude's conversation.

## What the record keeps

A closed tab keeps `agentSession`, so a reopened one can resume. Nothing else is new. A state file from today's build loads and resumes the same.

## The sleep check

Whether a sleeping Claude would lose a timer is read through the shared conversation reader. The answers don't change. Only Claude sleeps.

## Codex and its id

Codex doesn't give its id by itself. A hook of the person's own has to run `inout report --session <id>`, and Codex asks them to trust that hook first. InOut doesn't install it or trust it for them. `docs/agents.md` says how to do both.

## Not in this

- Main agents stay on Claude.
- An agent that lets InOut pick the id (`session` in its file) is resumed only once it has reported the id, as the id comes only from the agent.
- Resuming from search builds a new record without the agent, so a person's own Claude resumes there with plain `claude`. That's in `find.go`, which this doesn't change.
- If InOut's own `claude.json` changes its command or arguments one day, Claudes saved before that keep the lines they were saved with, as a person's own does.
- What the failed program printed isn't kept.
