# Setting up without Claude

Someone with Codex and no Claude runs `inout setup` and it finishes. A person's own agents move to another computer with the rest of their setup.

## inout setup

| On the computer | What it does |
|---|---|
| Claude | What it did before, word for word |
| Another agent, no Claude | Says which it found and how to start one, with one line on what Claude would add. Exits 0 |
| Neither | Says so, gives a command to install Claude Code or Codex, and exits 1 |

- An agent counts as found when it's one InOut lists (its own and the person's), its start command can be worked out, and that program is on PATH. It's the check a starting session makes.
- An agent file that can't be used is named with what's wrong when there's no Claude, as it may be why nothing was found.
- Without Claude, Claude's settings are left alone. Before, setup wrote its hooks there anyway. Running setup again with Claude installed adds them.
- The server's check at start copes: it only moves or adds to InOut hooks that are already in Claude's settings, and stops when there's no settings file.
- Nothing of Codex's is read or changed.

## The setup file

`agents` is one more folder in the list, with each file as the JSON it is. An InOut from before this leaves it out and says so, so the format's number stays 1.

- Before it asks, loading shows the whole command each agent starts, worked out through what it extends, and every other argument the file sets, as an option can name a program too. `r` shows the files in full.
- It also says when the program isn't installed here, when the file is used instead of one of InOut's own, and which of the person's agents here extend it and so change with it.
- An agent whose program isn't here is loaded. Its file does no harm and works once the program is installed. One that extends an agent that's nowhere here can't be read, so it's left out with the reason.
- The program's version isn't saved or compared. InOut doesn't know which versions a file works with.
- An agent that looks like it holds a password, key or token is left out when saving and named, as a setting or role is. The check reads a list as one line too, for `"--token", "abc"`.

## The default agent and model

These are settings and already move. Two things go wrong once agents differ between computers:

- The default agent is left as it is here if the one in the file isn't here or its program isn't, as `edit` is. Otherwise every new session would fail to start.
- A model only counts with the agent it was chosen for. So the file's model is left out when its agent isn't the one this computer ends up with, and a model here is cleared when the file changes the agent and brings no model.

## Not doing

`scripts/setup` ends with "Set up Claude" whatever happened. It isn't this workstream's file, so it goes to the main agent.
