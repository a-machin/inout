# Theme files

`"theme": "nord"` in settings.json, or the name of your own file in ~/.config/inout/themes, then "Reload settings", and the window takes that theme with every word readable. With nothing changed, no colour differs from before.

## Shape
- `internal/configfile` reads a folder of `<id>.json` over the shipped ones, follows `extends`, and gives the place of a mistake. It knows nothing of themes, and agents use it too.
- `internal/theme/shipped/*.json` are the themes InOut has. `dark` and `light` give every colour, and `golden_test.go` holds the values they had in code. The rest give seven key colours.
- `internal/theme/make.go` works the rest out once, when a theme is read (about 0.6 ms). Nothing is worked out while drawing.
- `internal/app/takingtheme.go` is the window taking a theme, `internal/server/theme.go` the server, whose `theme.Current` is what programs it starts are told.
- `settings.ThemeChoice` is a name or a pair. Any name is kept: whether a file has it is found out when it's read.

## How the rest is worked out
`dark` or `light` is the model, by which of white and black reads better on the background.
1. A surface has the same contrast with the background as the model's has, in the background's own hue. With less room for words the steps are smaller, and with very little they go away from the words.
2. A tinted surface (what's open, what waits on you) is the background with as much of the key colour in it as the model has.
3. Each colour words are in moves in OKLCH lightness, hue kept, until it has 4.5:1 with everything it's drawn on, and ordinary words 6:1 where there's room, so muted ones still look muted. `rows` and `drawnOn` in make.go list what that is, and the tests go by the same list.

Given only `dark`'s seven key colours this gives a theme within 0.04 of `dark` in OKLab, where 0.02 is about the least anyone sees.

## My calls
- OKLCH over `theme.Readable` for working a theme out. Readable moves red, green and blue together, which bleaches a colour. It stays for what's only known while drawing: a repo's colour and words under the pointer.
- A repo's colour is fitted to `Theme.Hardest`, the row background words read worst on. In `dark` and `light` that is Selected, as before.
- State colours and the accent are told apart at 0.08 in OKLab. A shipped theme has to pass. A person's own is used and they're told, as every state has its symbol too.
- `colour-blind` passes the same with red or green cones missing.
- An override in a file goes when a later file changes the key colour it was made from. Otherwise, extending `dark` with a new background would keep dark's surfaces.
- "Toggle light and dark" goes back to the last theme of the other kind, so Nord isn't lost by looking at light. The window remembers it, so not after it's closed, and from a pair it writes the one side: what a pair means is 1C's.
- The Solarized and Gruvbox themes use other colours of their own palettes where the obvious ones were too alike: orange for working in Solarized, and a quieter selected row in Gruvbox.
- A person's overrides are used as given. One of a shipped file is moved when the person changes what it's drawn on.
- `overrides` calls the error colour `error`, as `colours` does, not `red`.

## Left out
- Live updates of the forum, board, notes and plugins, and following the computer: Themes live everywhere (1C).
- The picker and changing key colours in InOut: Pick and tweak a theme (1D).
- Rosé Pine Dawn: its blue and its teal, for accent and done, can't be told apart once they're dark enough to read.
