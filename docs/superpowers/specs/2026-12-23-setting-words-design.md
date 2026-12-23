# Every setting in plain words

The names, values and descriptions on the settings page were written by people who knew InOut's code. This rewrites them for someone who doesn't. Nothing in settings.json changes: every name, value and default there is as it was.

## What changes

- "Frames: focused / all" is now "Draw a box round: the panel in use / every panel". The file still says `"frames": "focused"`.
- A number says what it means: "after 24 idle hours", "never", "3 lines a step".
- An empty setting shows what's used instead, such as "the agent's own choice", never a blank or "none".
- A description says what you'd see or get. It says when a change applies only if that isn't straight away.
- The README, the schema an editor uses, what `inout config` prints and the Notes plugin's rows use the same words.

## The shape

`Setting` in `internal/settings/list.go` has five more fields:

- `Find`: other words someone may look for it by, the old name among them. Never shown.
- `Unset`: what an empty one shows.
- `Before`: goes before a number, such as "after".
- `How`: how to change it on the page, for the two that aren't like the rest.
- `Own`: what the description says on a project's page, where the main one would read wrongly (agent, model and desktop notifications).

`Count` puts a number in words, so the page and `inout config` can't differ. The schema adds what the page calls a value when the file's word is different.

## Calls made

- The page keeps up to six lines for a description, and fewer in a short window. Two lines weren't enough to be both plain and true.
- "Extra plugin settings" counts only plugins with something set that no row shows.
- One word for one thing: "shortcut" is what you press, "Keys" is the group.

## Checked by

- `TestAnOldFileReadsAsBefore` and `TestChoicesInTheFileStay`, written and passing before any word changed.
- `TestSettingsPageCutsNothing` and `TestProjectPageCutsNothing`, at 160x45 and 80x24.
- Agents who had never seen the code, saying what each setting does from its words alone, and a review of each sentence against the code.

## Left out

- Which group a setting is in, and the new settings page.
- What's sent when a session ends a reply with a question. It comes as "finishes", which the words now say.
