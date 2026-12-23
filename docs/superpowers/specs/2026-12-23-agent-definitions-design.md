# Agent definitions

`internal/agent` reads a JSON file describing a coding agent, builds the command line that starts or resumes it, says what it can do, and says which agent and model a new session gets. Claude and Codex ship as files of the same shape. The server doesn't use it yet: "Run a second agent" does that next.

## The file

Every field but `command` can be left out, and what's left out is something InOut can't do with that agent. So there is no separate list of abilities to keep true.

| Field | Holds | Left out |
|---|---|---|
| `name` | what people see | the id |
| `command` | the program and arguments every start has, as a list | an error |
| `session` | arguments for a new session whose id InOut picks | the agent picks its own |
| `resume` | arguments that carry on a session by id | it can't be resumed |
| `role` | arguments for a role, where the agent has roles of its own | see Roles |
| `rolePlugins` | arguments that turn off the plugins a role doesn't use | said to be left out |
| `tools` | arguments that give this session InOut's tools. `[]` means it has them already | no tools |
| `instructions` | arguments for text added to its instructions | the text goes in the first message |
| `folder` | arguments for one more folder, repeated for each | said to be left out |
| `model` | arguments for a model | no choosing |
| `models` | the choices, each an `id` and `name` | any model name is still passed on |
| `sessionName` | arguments for the session's own name | said to be left out |
| `prompt` | arguments for the first message | said to be left out |
| `state` | where its state comes from, best first: `claude-hooks`, `signal`, `report` | unknown |
| `conversation` | the reader for its conversation: `claude` | none |

My sketch in the brief had `sessionId: chosen | reported`. It isn't needed: `session` present means chosen, `resume` without `session` means reported.

Arguments always go in this order: command, role, rolePlugins, session or resume, tools, instructions, folder, model, a plugin's own arguments, sessionName, prompt. It's the order InOut builds Claude's in today, and Codex takes its options in any order. A fixed order means a file that extends another can change one thing without repeating the rest.

`null` removes a field a file got from the one it extends.

## Arguments

Each is a list of strings, never a shell string. `{prompt}`, `{model}`, `{session}`, `{instructions}`, `{folder}`, `{name}`, `{role}`, `{roleName}`, `{pluginsOff}`, `{toolsCommand}` and `{toolsArgs}` are replaced once, so a message containing `{model}` stays as typed. A field with no value to give is left out whole. A field has to use its own placeholder, and one InOut doesn't know is an error, so a typo doesn't start an agent with half its options. `command` has no values to put in, so braces there are left as they are unless they hold one of InOut's names.

`{instructions:toml}` puts a value through a translator built into InOut: `toml` (text or a list), `claude-agents` (a role as Claude's --agents JSON) and `claude-plugins` (Claude's --settings JSON). A new format is a new translator in Go, not template syntax.

Text at the start of an argument that begins with `-` could be read as an option. After `--`, or in `--name={name}`, it can't. Anywhere else a space goes in front of it. Models and session ids that begin with `-` or hold a line break are refused.

## Roles

A role's text goes through `role`, else `instructions`, else the top of the first message, else the caller is told it was left out. In a message it isn't sent again on resume, as it's in the conversation. With no message to go on top of, it is the message.

A role file today is a Claude agent file, and Scout's says `model: haiku`. So a role's model with no agent named beside it counts only for Claude or an agent that takes Claude's roles (has `role`), which includes one that extends claude. A role that names `claude` is treated the same. This is checked again at every start, so a role edited to another agent doesn't send its model to this one.

The role's model is read from the role at every start, as it is now. If the role or its model has since gone, the session goes back to the agent's own default, as it does now, not to one from further out. A model chosen for the session is sent as `--model`, and the role's is taken out of the role, so the two are never sent together: Claude's docs don't say which would win.

## Choosing

`Library.Choose` takes what each level set: session, role, project, the repo's home project, global. Nearest agent wins, then `claude`. The nearest model wins among the levels up to the one that set the agent. A level can also say "no model", so a project can go back to the agent's own default. An id with no file is an error.

A role's model also counts whenever the session runs the agent the role was written for, even if the session named that agent. So Scout with `claude` asked for uses haiku, and Scout with `codex` doesn't. A model named on the session still wins.

## Saving

A session saves its `Choice`, with the merged definition as written in it. Fields this build doesn't know are kept. A saved definition this build can't use still loads, so one bad session can't stop the rest: the error comes when it's started. What a later build adds inside the file is kept. What it adds to the record around the file isn't, so new things about an agent belong in the file.

## Files on disk

`Open(folder)` reads a person's files over the shipped ones, with `internal/configfile`. A mistake is given with its file and the line its field's value starts on.
