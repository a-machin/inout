# The settings place

Built on `settings-background`. The look is 1M1's (direction A so far); this is what it does and how it's made. The user asked for this to be built without waiting for approval, so the choices below are 1E1's calls.

## What changes for the user

Prefix then `,` opens Settings, a tab of the global float, from anywhere. Groups are down the left, the settings of one group in the middle, and the selected one at the right: what it does, its choices, what it was before, what it usually is, and when a change counts.

- Type "ping" and the notification settings are there. Nothing has to be pressed first.
- `*` marks each setting that isn't at its default, and each group says how many it has.
- `u` puts one back to its default. `ctrl+z` undoes the last change, wherever it was made, and the bottom bar names it before you press. Changes to one setting less than five seconds apart are one change, so three presses of an arrow are one undo.
- Prefix then `.` opens the same place on the project's own part.
- The old pop-up is gone.

## Approaches

1. **A page in the global float (picked).** `FloatPage` is there already, as Notifications uses it: the frame, the size, one key from anywhere, and the session underneath is untouched.
2. A third float of its own. More room by five columns, but design rule 2 says there are two floats, and it would have to copy their frame, title and closing.
3. Growing the pop-up. Least work, but it can't be nearly as big as the window, and its keys are letters, which typing to find needs.

## The keys

| Where | Keys |
|---|---|
| The list (as it opens) | Letters type into the finding line. Up and down move, left and right change, tab goes to the next group, enter goes into the setting, `ctrl+z` undoes, esc clears what's typed and then closes |
| Inside a setting | Letters are keys: `u` puts it back, `h j k l` move with vim on. Enter picks or types. esc goes back to the list, with what was typed still there |

A letter can't both type and be a key, so the two places are kept apart. `u` in the finding line is the start of "updates".

## How it's made

- `internal/settings/find.go` finds, `changed.go` says what isn't at its default.
- `place.go` has the rows, worked out when it opens and when settings, projects or plugins change. Drawing only reads them.
- `placeview.go` draws, `placekeys.go` has the keys and mouse, `placechanges.go` undo and the list of changes.
- Every change goes through `changeInPlace`. It refuses one that would give the file a mistake it hasn't got now.
- An editor for a bigger setting is a `placeEditor` (forum p163 and p165).
- The list of changes is package `settingslog` (forum p184 and p203), shared with agents. An agent's change is undone the same way, with its name shown. The window goes by a copy of it, read with the settings after each save, so undo reads nothing on a key.
- Undo waits for a save that's still going, as that may be the latest change. The server undoes a project's (`Undoes` in `project-set`), as it has those files, its name and its repo.
- One that's refused isn't offered again until Settings is next opened.

## A change that isn't live yet

One that counts for new tabs, or when InOut next starts, says so beside the value, and says so again when it's changed. It's never shown as having happened.

## Left out of the first piece

Live previews for layout, frames, movement, icons and sounds; the editors (2N, 2P); themes and a saved setup drawn inside the place (2Q). Until then Theme opens the list there is.
