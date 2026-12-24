# InOut asks first

Some things an agent can start only go ahead once the user says yes in InOut's window. The first two are installing a plugin and applying the weekly improvements. Risky settings follow, through the same question.

Example: an agent runs `inout plugin install ~/tally --yes`. Before, the plugin was installed. Now InOut's window shows "Install the plugin Tally 0.1.0?", what it may do, and "Asked by Garden, tab 3". The command waits, and gets a no unless the user presses y.

## How it works

- The command makes the `ask` call and waits. InOut's server sends the question to every window that can show one, and the first answer wins. If the command is stopped, the question goes.
- Only a window can answer. No tool, command or flag does.
- The box shows in any tab, once the user has stopped typing. Its keys do nothing for its first 400 ms. A click beside it or a paste isn't an answer. If the window is too small to show all of it, y does nothing until it's bigger.
- "Asked by" is worked out from the process that made the call, not from what it says of itself.
- A question waits 10 minutes, and then the command is told nobody answered. InOut also sends a desktop notification, if those are on. InOut doesn't update itself while a question is up.
- With no window open, the command asks in the terminal, if it runs in one outside InOut. In one of InOut's tabs an agent could be typing the answer, so there, with `--yes`, or in no terminal, it stops and says InOut has to be open.
- After a yes, a plugin is read and checked again, as the answer can take minutes. If its manifest changed meanwhile, or the one installed did, it isn't installed. Other files in its folder aren't compared: a linked folder can change after it's installed too.

## Commands only a session is asked about

`inout config load`, `inout config undo`, `inout plugin remove`, `inout update` and `inout restart` ask in the window when a session runs them. In the user's own shell they're as before.

Example: a session opened a shell tab and sent it `inout config load setup.json` and a `y`. The setup was loaded, with "Stop agents using pkill" off, and InOut's window showed nothing. Now the window shows "Load this setup?" and what it would change, and the `y` in the terminal does nothing.

- InOut's server decides whose command it is, from the tab the process runs in. It's the user's own in a shell or a palette command's tab that no session or plugin opened, with no agent running in it, when the last enter there was the user's. Outside InOut's tabs it's the user's own too.
- An agent counts by the program it is, even when it has told InOut nothing. One InOut has no definition for isn't seen in the user's own shell.
- A tab that has closed, or isn't back yet after a restart, is asked about. So is a shell opened with `inout tab new`, by whoever ran it.
- After a session's line, the user's next command makes the shell theirs again. An enter with nothing typed doesn't, as it may answer that line. Neither does one while a program it started is running. In tmux, begun there by a session, they're asked until they leave it.
- A line a session typed without enter is the user's once they press it, in their own shell. In a shell a session opened it's always asked about.
- The question has everything that would change. A role's text, or the files an undo brings back, show at `v`, as those can be long or hold a password.
- A question too long for the window can't be agreed to. The command says to run it in a shell of the user's own instead.
- With no window open it stops at once and says so. `inout restart` with no server running has nothing to ask about.
- A command that changes none of this InOut's folders (its settings, its state, or where its program is) is about a test's or a throwaway InOut, so it isn't asked about here.
- `make install` ends with `inout restart`. In a shell tab a session opened, the user presses enter and then y in the box that comes up. On a no, the new build is installed and InOut carries on with the old one until it next restarts.
- An older server doesn't know of a user's own shell, so the first install of this asks there too, once. One from before questions is restarted without one.

## Calls

| Call | Why |
| --- | --- |
| `--yes` on `inout plugin install` now only skips the questions about keys | An agent can add a flag as easily as the user can |
| An update that asks for nothing new still isn't asked about | As before: the user agreed to that plugin |
| The Improvements page doesn't ask a second time | The user has just pressed y there |
| No agent types in a plugin's own tab, main agents included | A y in the Improvements page is the user's, and so is an answer in Decisions |
| Turning down improvements asks too | It records the user's decision |

## What it doesn't do

It stops a mistake, or an agent that was talked into something. It isn't a wall: an agent with a shell runs as the user, and could change InOut's files itself or pretend to be a window.
