# Moving a setup

The user saves an InOut setup as one file on one computer, opens it on another, reads what it would change there, and says yes. InOut then looks and works the same. Undoing it is one step.

## What the user does

`inout config save` writes `~/inout-setup.json`. On the other computer `inout config load <file>` shows what would change, what could then run, and what doesn't fit there, and asks. `inout config undo` puts back what was there. The palette has all three, each opening a tab that asks what it needs, so nothing has to be typed from memory.

It's `config` because `inout setup` already means "check this machine": the two never share a word.

## The file

One JSON file, readable and editable:

```json
{
  "inoutSetup": 1,
  "from": {"os": "macOS", "inout": "v0.9.0", "saved": "2026-12-23"},
  "settings": {"theme": "mine", "scrollback": 50000},
  "themes": {"mine": {"name": "Mine", "extends": "nord"}},
  "roles": {"critic": ["---", "name: critic", "..."]}
}
```

- An archive of the files as they are was the other choice. It can't be read before it's trusted, can hold paths and links that lead out of the folder, and needs a list of what's in it anyway.
- A role is a list of its lines, so it can be read and compared.
- `inoutSetup` goes up only when an older InOut would get the file wrong. A higher one is refused. Within a version, a setting, a kind of file or a choice this InOut doesn't know is left out and said.
- The folders (`themes`, `agents`, `roles`) are one list in the code, so another kind is one more entry.

## What's in it

- Settings as written in settings.json, so one left at its default stays each computer's own. Themes of the user's own. Roles the user wrote or changed.
- InOut copies its roles into the folder and never updates them, so an unchanged copy may be an old one. `internal/roles/shipped.txt` has the SHA-256 of every version InOut has shipped, from git, and a role matching one isn't the user's. A test says which line to add when a shipped role changes. A version missing from the list only means it's carried as if it were the user's.
- Not carried: projects, sessions, notes, history, a project's own settings, and which plugins are installed.
- Anything that looks like a password, key or token is left out and named. It uses the redaction that Claude's record does, so it can miss one: the command says to look before sending the file to anyone.

## Loading

- It joins. The file wins where both have something, one entry at a time in `keys`, `contextWindows`, `plugins` and `standingProjects`. What only this computer has stays, and is listed.
- What doesn't fit is left as it is here, with the reason: a program that isn't installed, a standing project whose folder or role isn't there, a plugin that isn't installed, a theme that can't be read, a value this InOut can't use.
- A new `Runs` on a setting in the list marks one that starts a program. Those, standing projects (with their first message in full), roles, and a line on what plugins' settings can do are shown apart, under what it could run. Roles can be read in full before answering.
- The file may be from someone else, so its words are in quotes, and a character that wouldn't show is written out, such as `<U+E0072>`: Claude would still read it.
- Refused whole, changing nothing: a file that isn't JSON or stops halfway, one from a newer version, a name that isn't a plain file name, and a settings.json here that can't be read.
- Without a terminal to ask on, it only shows.
- Every file it will touch is copied to `~/.local/share/inout/setups/<time>/` first. A write that fails puts the others back. A file that changed while the question was up stops it.
- Undo puts those files back and saves what it replaced, so a second undo loads the setup again. If one was edited since, it says which and asks.

## Agents

- The user's own agent files are carried, with any of the user's own they extend. What each would run is shown in full: its command, and every list of arguments that isn't just what the shipped agent it extends has. One that takes the place of a shipped agent says so. One with a character that doesn't show is left out, at saving too.
- The `agent` setting is left out when that agent has no file there or its program isn't installed, as new sessions would then refuse to start. The file is still loaded in the second case.
- A file that would stop an agent that starts here now is left out, whether it's that agent's own or one it extends. So a load never leaves new sessions worse off.
- What a load changes in the user's own agents here, through the one they extend, is shown too. So is what a file takes away from the shipped agent it extends.
- A model belongs to an agent. One chosen for an agent that isn't used is left out, and one set here is cleared when the setup changes the agent and has no model.
- A role for an agent that isn't there is left out whole. Without its agent line it would tell another program, perhaps one allowed more, to do what was written for the first.

## My calls

1. No option to replace everything. Join, and a list of what stayed, does the same with less to get wrong.
2. No `--yes`, and no answer taken from anything but a terminal. `undo` only asks when a file has changed since.
3. `inout setup` asks nothing new. On a computer with no settings.json it ends with one line naming `inout config load`.
4. Keeping `~/.config/inout` in a dotfiles repo already works, links included, so that's a line in the README.
