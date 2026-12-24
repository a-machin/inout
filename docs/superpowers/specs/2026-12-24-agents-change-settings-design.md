# Agents change settings when you ask

One tool, `settings`, and the command `inout settings` for agents that aren't Claude. It covers InOut's own settings and each project's.

Example: you tell the session in front of you "make my theme Nord and stop this project's notifications". It sets `theme`, then `notify` with `project` as `this`. Each answer has the change's id, and "undo that" sends the id back.

## How it works

- `project` says whose settings: an id, a name, or `this` for the session's own project. With none they're InOut's own.
- With nothing else it lists them. InOut's own come as name, label and value only, as there are 41. One asked for by name also has what it's for, what it can be and when it applies. A project's list always says what each is for.
- `name` with `value` sets one, and with `clear` takes it out. Values come as text: `off`, `24`, or JSON for a list or table, which is given whole. The value is checked by reading a file with only that in it, so by the code that reads yours.
- A theme or an agent has to be there and readable. A change that would put a mistake in the file that isn't there now is refused, such as a shortcut for an action InOut doesn't have. A plugin's own idea of what its setting can be isn't checked: the settings page says when it's wrong.
- Changing `agent` takes out the `model` chosen for the one before it, in the same change, as it does for a project.
- `changes` lists the last 20 changes the session may undo, with who made each. `undo` takes one's id.
- Every change goes through `settingslog.Make`, always with the session's name and tab, so an agent's change is never joined to one of yours. The windows and the server then read the file again, as after a change on the page.
- A project's name and repo are in its list too, as on the page.

## Who may

| | InOut's own | Its own project's | Another project's |
| --- | --- | --- | --- |
| The harness and any main agent | read, change | read, change | read, change |
| Any other session, and a Claude in a float | read, change | read, change | none |

Any session, because you ask whichever one is in front of you. The call has to come from a program running in the tab it says it's from, so a session can't act as one in another project. What a main agent does to a project's settings is also a line in `main-agent-acts.jsonl`. `project_set_repo` stays the main agents' own; any session can change its project's repo here.

## What asks you first

Every setting does, unless `atOnce` in `internal/settings/parse.go` says it needn't, so a new one asks until someone decides. A test fails until each setting is on one side or the other. These ask:

- `stopPkill`, as an agent it has just stopped could turn it off.
- `shell`, `view`, `edit` and `agent`, which say what programs run, and `plugins`, `standingProjects` and `autoUpdate`, which can start or change them.
- `improvements.enabled` and `improvements.excerpts`, which have a Claude read your sessions, and more of them.
- `prefix` and `keys`, as you could be left without your shortcuts.

The question has the old and the new value, in InOut's window (see `2026-12-24-inout-asks-first-design.md`). For a table it has only the entries that differ. Undoing one asks too, with one question for everything the undo puts back. If the setting changes while the question is up, nothing is done.

Nothing in a project's settings asks, and the same test lists those, so a new one has to be fit for that: a project can't have one that names a program, its `agent` is one of the agents you've set up, and each change can be undone.

The question guards against a mistake or a misled agent. An agent with a shell runs as you and can edit the file.

## What isn't shown

A value that looks like a password or key is left out of answers, and the list of changes doesn't keep it, so that change can't be undone. The question says so. It leaves out an old one too, but always has the new value whole: otherwise a made-up token in a command would hide the command you're saying yes to.

### Plugins' own settings

A plugin can keep a password under a name that doesn't say so. So its value is only shown, returned, listed or kept when the plugin declares it as a switch, a number or a choice, and the value fits. Otherwise it's "set, not shown". `settings.PluginSettings.Shows` decides, as it does for the settings page and `inout config`. The server gives it what the plugins it has loaded declare, for changes and undos alike, so a switch can be put back and that undone again.

- A value is read as what the plugin declares: `on` and `off`, or its own two words, for a switch, a whole number in its range, one of its choices, or text as it was typed. Anything that doesn't fit is refused without saying it back, and so is a table with one in it. A setting the plugin doesn't declare can be anything.
- An agent can still set a text. The question says it can't be undone.
- The question starts with "a new text of 34 characters, not shown · v shows it". `v` shows the whole of it, in that question only, and `v` again hides it. It isn't in an answer, the list of changes, a log or a notification.
- `y` works without pressing `v`, as you may be on a shared screen and know what it is.
- InOut's own settings that are programs are whole from the start. A plugin can't say yet that a text setting is safe to show, or is a command, so those start hidden too. Its `shown` and `runs` marks come with the `setting-editors` branch.
- A character that can't be seen, or turns the text round, is shown as its number: `\n`, `\x1b`, `\u202e`. So is one that is blank though Unicode has it as a letter or mark, such as `\u3164`. A letter JSON has as a number, such as `\u0072`, is shown as the letter.
- Below a plugin's own table, only a setting it declares is looked into. Anything else is one value, "set, not shown", as the names inside it could be private too.
- A value with a name in it twice is refused, as only one would count. If the file has one already, none of that plugin's table is shown.

## Asked once

A main agent whose project says nothing about itself is asked once to write it, with a prompt you've given it anyway. See `2026-12-23-project-about-design.md`.

## Not here

Making or editing a theme file, and telling you when a setting that asks first was changed straight in the file.

## Tried by hand

In a throwaway InOut on 24 December: a tab changed the theme, a wrong theme and a number out of range were refused with a reason, `edit` with a made-up token in it was shown whole and refused with n, the prefix changed at y and went back through a second question, `ctrl+z` on the settings page took back an agent's change, and the MCP tool did the same as the command. A program outside the tab was refused. With no window open the prefix was refused and the wheel speed still changed.
