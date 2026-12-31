# Agents can run InOut's actions

The user asks an agent for something in InOut's window ("put these two side by side", "fold kitchen-timer", "open the board", "go back to the session I was in", "bring back the session I closed") and it happens.

## One call

`inout act` lists the actions, and `inout act <action> [<tab, project or heading>]` runs one. Both use one server call, `act`. A Claude tool can send the same call.

| Part | What it does |
|---|---|
| internal/acts | The list: every action an agent can run, and for every other action with a key, why not. A test fails when a new action is in neither. |
| internal/server/act.go | Works out which tab or project is meant, asks the window, writes down who did it, says how to undo it. |
| internal/app/act.go | Does it in the window, with the code the keys use. |
| internal/cli/act.go | The command. |

A tab is named by its id, its number in the caller's project, or its name. A name that fits two tabs is refused, with both ids.

## Rules

- The window is the one the user last typed in.
- Actions either stay (split, fold, zoom) or go somewhere (board, previous session). The list says which, and that the ones that go are only for when the user asked to be taken there. Staying ones never move the keys.
- One that goes waits while the user is typing in the window, or has a list, a question or copy mode up. After six seconds it's refused and nothing has moved. Folding waits only for a name being typed in a row.
- Going to the board when it's already open leaves it open. The key would close it.
- Renaming, moving and closing a tab go through the calls agents already have, so the same checks apply: half typed text, a question, whose tab it is.
- Anything on the "InOut asks first" and "never" lists isn't in the list. Asking for it says why, and gives the key the user can press.
- Every action is a line in main-agent-acts.jsonl with the session that did it, and the window's bottom bar says it too.
- The answer says how to undo it, as a command that can be run as it's written. Where only the user's Esc takes it back (settings, help, notifications, a timeline, a record), it says that. When InOut would refuse the undo, such as an ordinary session closing a tab it reopened, none is offered.

## Left out

- A window can't be named, as windows have no names the user or an agent would know.
- Sizes of panes, and moving a tab up or down. `update_tab` puts a tab at a place.
- Settings and themes, which have a call of their own.
- Plugins' commands, as they can start programs.
