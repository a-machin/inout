# Setting up without Claude

Someone with Codex and no Claude runs `inout setup` and it finishes.

## inout setup

| On the computer | What it does |
|---|---|
| Claude | What it did before, word for word |
| Another agent, no Claude | Says which it found and how to start one, with one line on what Claude would add. Exits 0 |
| Neither | Says so, gives a command to install Claude Code or Codex, and exits 1 |

- An agent counts as found when it's one InOut lists (its own and the person's), its start command can be worked out, and that program is on PATH. It's the check a starting session makes, except that a session never checks for `claude`.
- An agent file that can't be used is named with what's wrong when there's no Claude, as it may be why nothing was found.
- Without Claude, Claude's settings are left alone. Before, setup wrote its hooks there anyway. Running setup again with Claude installed adds them.
- The server's check at start copes: it only moves or adds to InOut hooks that are already in Claude's settings, and stops when there's no settings file.
- Nothing of Codex's is read or changed.

## The setup file

Built by Settings and themes on `setup-agents`, so nothing here changes it. `docs/superpowers/specs/2026-12-23-setup-file-design.md` has the design.

## Not doing

`scripts/setup` ends with "Set up Claude" whatever happened. It isn't this workstream's file, so it goes to the main agent.
