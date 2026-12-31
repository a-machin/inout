# Choosing an agent in the window

The user can start a session on Codex, or on an agent of their own, without knowing a command or asking a Claude to do it.

## What the user does

The prefix then `C` ("new, pick agent" in the prefix menu, "New session on an agent" in the palette) drops a small list from the top of the session's area, like the project switcher's. The agent a new session would run here is first, marked `default`. Enter starts the highlighted one, as a new session in the project they're looking at, and the keys go to it.

    ╭ New session on ───────────────────╮
    │ Claude  default                   │
    │ Goose                             │
    │ Codex   not installed             │
    ╰───────────────────────────────────╯

- Codex is four presses: the prefix, `C`, down, enter. `c` still starts Claude, `t` still starts a shell, and neither changes.
- An agent that can't start is grey and last, with why. Highlighting it says the whole reason under the list. Enter on it says the reason in the bottom bar and leaves the list open.
- An agent's file with a mistake in it is a grey row too, with the file and line.
- When only one agent can start, a line under the list says where to add one.
- What is typed before the list is there works on the list once it is, and what is typed after enter goes to the new tab, as with every other new tab.

## Approaches

1. **A list on a prefix key and in the palette (picked).** The same few presses every time, and one place to say what is missing and why.
2. A row for each agent in the palette. Nothing new to learn, but it's `:` then most of a name, it has no room for why one is missing, and the palette would have to ask the server each time it opens.
3. Asking which agent after `c`. It makes the common case slower, and `c` has to stay as it is.

## How it works

The window asks for the agents each time the list opens, so a file just added shows without a restart. The server reads the agent files, works out the default for that project with chooseAgent (so a session gets what the list said), and tries each one the same way to see whether it can start. The window then asks for a new tab as it does now, with the agent's id in the message. The server runs chooseAgent again and opens the tab where a shell would have gone.

Picking the default gives the session just what it would have had with nothing picked, its model included. Another agent starts on its own model.

If enter was typed ahead on an agent that can't start, the rest of what was typed is dropped, as it could move the highlight and start another. If the agents never come, the list closes and typing is held for a moment, so it doesn't reach the session underneath.

The answer has each agent's models as id and name pairs too. The settings pages can use the same answer.

## Not here

- Choosing a model. Codex has no list of them, so it would be a box to type an exact name in. The settings, a role and start_session take one.
- The agent in columns 1 and 2. The Session block names it when it isn't the default.
- A row in the settings pages. Settings and themes owns those.
