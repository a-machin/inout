# Describing an agent

An agent is a coding program InOut can run in a tab, such as Claude or Codex. Each is described in a JSON file.

Your own go in `~/.config/inout/agents/<id>.json`. The file's name is the agent's id. The ones InOut ships are in `internal/agent/shipped`, in the same format.

## The smallest file

```json
{
  "name": "Aider",
  "command": ["aider"]
}
```

That's a tab that starts Aider. InOut can't give it a first prompt, resume it or tell when it's working, because the file doesn't say how. Each field you add turns one of those on.

`command` is a list: the program, then any arguments every start should have. It isn't run through a shell, so `"aider --dark"` doesn't work but `["aider", "--dark"]` does.

## Starting one

| Where | How |
| --- | --- |
| A session | In the window, the prefix then `C` and pick one, `start_session` or `new_tab` with `agent` and `model`, or `inout tab new --agent codex --model <name> --prompt "<text>"` |
| A role | `agent: codex` in the role file, with `model` for that agent's model |
| A project | The same two in the project's settings, or given to `project_create`. Its main agent still runs Claude |
| A repo | The same, in the settings of the repo's home project |
| Everything else | "Agent for new sessions" and "Model for new sessions" in Settings |

You don't need Claude to use another agent. Without it, `inout setup` says which agents it found: those whose program is on `PATH`. It changes nothing of theirs. An agent whose file has `tools` is given InOut's tools each time it starts.

The nearest wins: session, role, project, repo, then settings. An agent InOut doesn't know is an error, never a different agent. The agent is fixed once a session starts, so editing its file or changing the default only affects new ones.

These always run Claude: the harness, main agents, standing sessions, the weekly suggestions, the window's Claude key, `--claude` and a plugin that asks for Claude. The default model counts for them when the default agent is Claude.

What InOut does differently in another agent's tab, for now:

- It shows what the agent is doing only if the agent says so. See [Saying what it's doing](#saying-what-its-doing).
- `send_to_tab` presses Enter only when the agent has said it's idle, finished, failed or paused, nothing is half typed there and it has turned on pasting. Otherwise it types the text, leaves out Enter and says why. It types nothing while the agent is asking something, or when pasting is off and InOut can't tell the agent is idle, as a letter could answer a menu.
- A forum post waits until the agent is idle in the same way, then it's typed in and sent.
- `project_close` refuses while one is working or asking, or has failed or paused part way. When InOut can't tell, it needs `confirmed`.
- It carries on its conversation after a restart only if InOut knows the conversation's id. See [Carrying on after a restart](#carrying-on-after-a-restart). The first prompt is never sent again.
- InOut can't read its conversation, so there's no timeline, record, context figure or prompt to improve, and search finds it by name only. Changes lists what git sees, not its edits. The keys for these say so.
- A `claude` you run inside it doesn't change the tab.

It can type into and close the tabs it opened, until it exits. If it's started again, those tabs aren't its own any more.

Your own `claude.json`, or a file that extends `claude` and keeps its `state`, is still Claude to InOut. It's resumed with its own `command` and arguments, as they were when the session started. If it can't be resumed (`"resume": null`), it starts a new conversation instead, and the window says so.

## Saying what it's doing

InOut never guesses from what's on the screen. The agent has to say, in one of two ways:

1. **It prints OSC 7501**, the [Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status.md). Codex does this by itself, so there's nothing to set up. It works in any tab, including a shell you typed `codex` in.
2. **It runs `inout report`**, from its own hooks or from a script:

```
inout report working
inout report needs_you "Approve the migration?"
inout report error "no network"
inout report done --session 0199-abc
make; inout report done
```

| State | What shows |
| --- | --- |
| `working` | working |
| `needs_you` | needs you, with the message |
| `done` | finished |
| `error` | stopped, with the message as the reason |
| `paused` | paused |
| `idle` | nothing, but InOut knows it's at its prompt |

`--session` is the agent's own id for the conversation. InOut keeps it for an agent it started, to [carry on](#carrying-on-after-a-restart) from.

- A report is always about the tab it's run in, and it has to come from a program running there. For one that has detached itself from the tab, such as in tmux or `screen`, InOut asks you once whether it belongs to the tab, and refuses it until you say yes.
- When an agent does both, what it prints wins.
- In a Claude's tab Claude's hooks say all of this, and only one thing is taken from the signal: `blocked` with `app=claude-code`, and that it's over. Claude prints that as a prompt appears, where its hook comes about six seconds later.
- When a program in a shell ends, working and needs you go within a couple of seconds. Finished and stopped stay until you press Enter there.
- After InOut restarts, what the agent last printed still shows, without a notification, and Enter is left out until the agent says something new. A state from `inout report` is forgotten.

An agent that does neither shows no state. In a tab InOut started it in, Enter is always left out of what other sessions send it. One you typed in a shell is any other program to InOut until it first says something.

If your agent uses `inout report`, have it say `working` when it starts on a prompt, `done` when it has finished and `idle` when you stopped it. "Have all sessions finish up and stop" types its request only after `done`, as InOut can't tell otherwise that the turn ended by itself. After Enter is pressed there, InOut waits for its next report before pressing Enter again.

## Carrying on after a restart

Most of the time the agent never stops: closing the window, updating InOut and most reloads leave it running. When its program has gone (the computer restarted, or you closed the tab and reopened it), InOut starts it again on the same conversation if two things are true:

1. Its file has `resume`.
2. It has told InOut the conversation's id with `inout report --session <id>`, from a hook of its own.

It starts in the same folder, with the model it had and its role as the role's file is now. Nothing is sent to it.

| What | What happens |
| --- | --- |
| No id, or no `resume` | the tab is a shell that says what ran |
| The agent can't carry on, for example because the conversation was deleted | the tab is a shell that says what ran, and the window says so. It isn't tried again |
| Several agents after a restart | they start one at a time, up to 1.5 seconds apart |

InOut never picks the latest conversation in the folder, as that could be another one. An id that starts with a dash, has spaces in it or is over 200 characters is refused.

## Codex

```json
{
  "name": "Codex",
  "command": ["codex"],
  "resume": ["resume", "{session}"],
  "tools": [
    "-c", "mcp_servers.inout.command={toolsCommand:toml}",
    "-c", "mcp_servers.inout.args={toolsArgs:toml}",
    "-c", "mcp_servers.inout.env_vars=[\"INOUT_TAB_ID\", \"INOUT_SOCKET\", \"INOUT_STATE_DIR\", \"INOUT_CONFIG_DIR\"]"
  ],
  "instructions": ["-c", "developer_instructions={instructions:toml}"],
  "folder": ["--add-dir", "{folder}"],
  "model": ["--model", "{model}"],
  "prompt": ["--", "{prompt}"],
  "state": ["signal", "report"]
}
```

With the first prompt "Fix the login page" and the model `some-model`, that runs this, with the `-c` options for InOut's tools before `--model` when it's given those:

```
codex --model some-model -- "Fix the login page"
```

The flags were checked against the help of Codex 0.178.0. This hasn't been tried with a real Codex session yet, so please say what doesn't work. Its help calls `-c` deprecated. What it suggests instead is a flag of its own, which these don't have, or a file in Codex's own folder, which InOut leaves alone.

### Letting InOut know the conversation

Codex doesn't give InOut its conversation's id by itself, so out of the box a Codex tab comes back as a shell after a restart. To have it carry on, add a hook of your own. InOut doesn't add it, and doesn't approve it for you.

1. Put this in `~/.codex/hooks.json`, or add the `SessionStart` part to the one you have:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "[ -z \"$INOUT_TAB_ID\" ] || [ -n \"$CODEX_THREAD_ID\" ] || { id=$(jq -r '.session_id // empty' 2>/dev/null); [ -z \"$id\" ] || inout report --session \"$id\" 2>&1 >/dev/null; } || true"
          }
        ]
      }
    ]
  }
}
```

2. In Codex, type `/hooks`, read the hook and trust it. Codex skips it until you do, and asks again if the command changes.

It needs `inout` and `jq` on your PATH. It does nothing outside InOut, and nothing in a Codex that another Codex started (`CODEX_THREAD_ID` is set there), whose conversation isn't the tab's. In a shell or Claude tab InOut doesn't take the id, and the hook ends quietly. Codex adds whatever a hook prints to the conversation, so `2>&1 >/dev/null` leaves out InOut's usual answer and keeps the reason when InOut refuses: Codex can then tell you about it. The hook runs with the first prompt, so a Codex you never typed anything to has no id, and nothing to carry on.

This comes from Codex's documentation and the source of 0.178.0. It hasn't been tried with a real Codex session.

## Fields

| Field | What it's for | Placeholders |
|---|---|---|
| `name` | what you see. The id when it's left out | |
| `command` | the program to run. The only field you need | |
| `session` | starting a session with an id InOut picked. Leave it out if the agent picks its own | `{session}` |
| `resume` | carrying on a session by its id | `{session}` |
| `role` | giving it a role, if it has roles of its own | `{role}`, `{roleName}` |
| `rolePlugins` | turning off the plugins a role doesn't use | `{pluginsOff}` |
| `tools` | giving the session InOut's tools. `[]` means it has them already, and arguments with no placeholder are ones that allow them. Use both placeholders or neither | `{toolsCommand}`, `{toolsArgs}` |
| `instructions` | adding to its instructions | `{instructions}` |
| `folder` | one more folder to work in, repeated for each | `{folder}` |
| `model` | starting on a model | `{model}` |
| `models` | the models to choose from: `[{"id": "opus", "name": "Opus"}]`. A model that isn't listed still works | |
| `sessionName` | telling it the tab's name | `{name}` |
| `prompt` | the first prompt | `{prompt}` |
| `state` | how InOut knows it's working or waiting, best first: `signal` (it prints OSC 7501), `report` (`inout report`), `claude-hooks` | |
| `conversation` | how InOut reads its conversation. Only `claude` so far | |

The arguments always go in this order: command, role, rolePlugins, session or resume, tools, instructions, folder, model, anything a plugin asked for, sessionName, prompt.

A field is left out of the command when there's nothing to put in it, so `["--model", "{model}"]` adds nothing when no model was chosen.

An agent with no `role` gets a role's text in `instructions`. With no `instructions` either, it goes at the top of the first prompt.

In every field but `command`, a word in braces has to be one of the placeholders above, so a typo is an error rather than a missing option. Write a shell variable there as `$NAME`, not `${NAME}`. In `command`, braces are left as they are, unless they hold one of those placeholders, which is an error.

## Values in another format

Some agents want a value written as TOML or JSON. Put the format after a colon and InOut does the quoting: `{instructions:toml}`.

| Format | Takes | Gives |
|---|---|---|
| `toml` | text or a list | a TOML string or array |
| `claude-agents` | `{role}` | what Claude's `--agents` takes |
| `claude-plugins` | `{pluginsOff}` | what Claude's `--settings` takes |

## Messages that start with a dash

A first prompt of `-n is wrong` could be read as an option. `["--", "{prompt}"]` or `["--message={prompt}"]` avoid that, so use one of those if the agent takes them. Otherwise InOut puts a space in front of the prompt.

## Starting from another agent

`extends` starts from another agent and changes only what you give:

```json
{
  "name": "Claude, two models",
  "extends": "claude",
  "models": [{"id": "opus", "name": "Opus"}, {"id": "sonnet", "name": "Sonnet"}]
}
```

A list replaces the whole list. `null` takes a field away, so `"resume": null` is an agent that can't be resumed.
