# Agents make themes, put every setting back, and flip light and dark

"Make me a warmer Nord" only worked if the agent wrote the theme's file itself, with no undo. "Put my settings back" meant one change for each setting. Now each is one call that can be undone.

## Themes

One tool, `themes`. With no action it lists them, or gives one's colours.

| Action | What it does |
| --- | --- |
| `make` | A new theme from another, the one in use unless said, with any of the seven key colours changed. The rest are worked out from those and kept readable |
| `change` | Those colours in one of your own themes |
| `rename`, `delete` | One of your own |
| `undo` | Puts back what a change did, by its id |

- InOut's own themes are never changed. Asked to change one, the agent is told to make one from it.
- Making a theme doesn't use it: the `theme` setting does, with its own undo.
- One you're using, or that another of yours is made from, can't be deleted. Nor can one whose file is a link, as in a dotfiles repo, as undo couldn't make the link again.
- The last 50 changes are kept in `theme-changes.json` in the state folder. A theme that has changed since isn't undone.
- A copy of one of your own themes stands by itself, so deleting the first leaves it.
- None of it asks you first. It's only colours, and all of it can be undone.

## Every setting at once

`settings` with `clear` and the name `all`, or `inout settings all --clear`. You're always asked, once, with every setting that would change and what it is now. More than three are run together on as few lines as they take, as the window only takes a yes to a question it has room to show in full. With dozens set in a very short window it can still be too long, and then the box says the window is too small. One undo brings them all back. A setting that undo couldn't bring back, such as a plugin's text or something that looks like a password, stays and is named. Projects' own settings aren't touched.

## Light and dark

The `toggle-theme` action shows the other theme of a light and dark pair until the computer next changes, as your own key does. It changes no setting, and running it again flips it back. With one theme and no pair the agent is told to use the setting.

## Not covered

- Making a theme from text someone sent. An agent can read the colours and make it.
- The list of changes on the settings page doesn't have changes to themes.
