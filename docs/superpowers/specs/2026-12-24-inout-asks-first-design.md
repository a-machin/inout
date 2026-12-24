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

## Calls

| Call | Why |
| --- | --- |
| `--yes` on `inout plugin install` now only skips the questions about keys | An agent can add a flag as easily as the user can |
| An update that asks for nothing new still isn't asked about | As before: the user agreed to that plugin |
| The Improvements page doesn't ask a second time | The user has just pressed y there |
| No agent types in a plugin's own tab, main agents included | A y in the Improvements page is the user's, and so is an answer in Decisions |
| Turning down improvements asks too | It records the user's decision |

## What it doesn't do

It stops a mistake, or an agent that was talked into something. It isn't a wall: an agent with a shell runs as the user, and could change InOut's files itself or pretend to be a window. Removing a plugin doesn't ask yet.
