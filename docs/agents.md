# Describing an agent

An agent is a coding program InOut can run in a tab, such as Claude or Codex. Each is described in a JSON file.

**Nothing uses these files yet.** InOut still starts Claude the way it always has. This is the format the next pieces of work are built on, and InOut doesn't read files of your own until then.

Your own will go in `~/.config/inout/agents/<id>.json`. The file's name is the agent's id. The ones InOut ships are in `internal/agent/shipped`, in the same format.

## The smallest file

```json
{
  "name": "Aider",
  "command": ["aider"]
}
```

That's a tab that starts Aider. InOut can't give it a first message, resume it or tell when it's working, because the file doesn't say how. Each field you add turns one of those on.

`command` is a list: the program, then any arguments every start should have. It isn't run through a shell, so `"aider --dark"` doesn't work but `["aider", "--dark"]` does.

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

With the first message "Fix the login page" and the model `some-model`, that runs:

```
codex --model some-model -- "Fix the login page"
```

The flags were checked against the help of Codex 0.178.0. No real session has been started with this file. Its help calls `-c` deprecated, with nothing yet to replace it for one session.

## Fields

| Field | What it's for | Placeholders |
|---|---|---|
| `name` | what you see. The id when it's left out | |
| `command` | the program to run. The only field you need | |
| `session` | starting a session with an id InOut picked. Leave it out if the agent picks its own | `{session}` |
| `resume` | carrying on a session by its id | `{session}` |
| `role` | giving it a role, if it has roles of its own | `{role}`, `{roleName}` |
| `rolePlugins` | turning off the plugins a role doesn't use | `{pluginsOff}` |
| `tools` | giving the session InOut's tools. `[]` means it has them already | `{toolsCommand}`, `{toolsArgs}` |
| `instructions` | adding to its instructions | `{instructions}` |
| `folder` | one more folder to work in, repeated for each | `{folder}` |
| `model` | starting on a model | `{model}` |
| `models` | the models to choose from: `[{"id": "opus", "name": "Opus"}]`. A model that isn't listed still works | |
| `sessionName` | telling it the tab's name | `{name}` |
| `prompt` | the first message | `{prompt}` |
| `state` | how InOut knows it's working or waiting, best first: `signal` (it prints OSC 7501), `report` (`inout report`), `claude-hooks` | |
| `conversation` | how InOut reads its conversation. Only `claude` so far | |

The arguments always go in this order: command, role, rolePlugins, session or resume, tools, instructions, folder, model, sessionName, prompt.

A field is left out of the command when there's nothing to put in it, so `["--model", "{model}"]` adds nothing when no model was chosen.

An agent with no `role` gets a role's text in `instructions`. With no `instructions` either, it goes at the top of the first message.

## Values in another format

Some agents want a value written as TOML or JSON. Put the format after a colon and InOut does the quoting: `{instructions:toml}`.

| Format | Takes | Gives |
|---|---|---|
| `toml` | text or a list | a TOML string or array |
| `claude-agents` | `{role}` | what Claude's `--agents` takes |
| `claude-plugins` | `{pluginsOff}` | what Claude's `--settings` takes |

## Messages that start with a dash

A first message of `-n is wrong` could be read as an option. `["--", "{prompt}"]` or `["--message={prompt}"]` avoid that, so use one of those if the agent takes them. Otherwise InOut puts a space in front of the message.

## Starting from another agent

This will work once InOut reads files of your own. `extends` starts from another agent and changes only what you give:

```json
{
  "name": "Claude, two models",
  "extends": "claude",
  "models": [{"id": "opus", "name": "Opus"}, {"id": "sonnet", "name": "Sonnet"}]
}
```

A list replaces the whole list. `null` takes a field away, so `"resume": null` is an agent that can't be resumed.
