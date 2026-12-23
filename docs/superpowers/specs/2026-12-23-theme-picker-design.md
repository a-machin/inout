# Pick and tweak a theme

Choose "Themes" in the palette, or press enter on Theme in settings, and a list of themes opens at the right. Moving down it changes the window to each one. Enter keeps it, esc puts back the one you had. From the same list you can change a theme's colours, copy it as text, and paste one someone sent.

## Layouts compared

| Layout | What you see | Verdict |
|---|---|---|
| A box in the top centre, like settings | Covers most of the session and none of the columns | The settings page's place, but 80 wide: at 120 columns little is left of the frame |
| A full-height column on the left | Covers columns 1 and 2 | They show the most of a theme (states, the open row, muted words), so it hides what you're judging |
| **A narrow box at the right of the session** | The columns, both bars and the frame stay in view | Chosen. What it covers is a program's own output, which a theme doesn't colour |

Below 124 columns InOut shows only the session, so the box carries its own sample: the four states, and quiet and ordinary words.

```
╭ Themes ──────────────────────────────────╮
│ YOURS                                    │
│   My Nord                 ██████████████ │
│ DARK                                     │
│ ✓ Dark                    ██████████████ │
│   Nord                    ██████████████ │
│ LIGHT                                    │
│   Light                   ██████████████ │
├──────────────────────────────────────────┤
│ ● needs you  ◌ working  ✓ done  ✗ error  │
│ Based on Nord. The forum, board and …    │
╰──────────────────────────────────────────╯
```

`c` opens the seven colours in the same box, named by what they're for:

```
╭ Your copy of Nord ───────────────────────╮
│ Background       ██ #2e3440              │
│ Words            ██ #d8dee9              │
│ What's active    ██ #88c0d0              │
│ Needs you        ██ #b48ead  changed     │
│ ...                                      │
├──────────────────────────────────────────┤
│ Hue        ───────────●──────────    327 │
│ Lightness  ─────────────●────────     70 │
│ Strength   ─────●────────────────     22 │
├──────────────────────────────────────────┤
│ A session waiting for you.               │
╰──────────────────────────────────────────╯
```

Each cell of a dial is the colour you'd get there, so it's also something to click.

## Shape
- `internal/app/themes.go` is the list, `themeedit.go` the colours, `themename.go` the name field, `colourdials.go` the three dials.
- `internal/theme/share.go` is a theme as text and back, `edit.go` changing one, `tone.go` the dials' numbers and the nearest colour that works.
- Every theme is worked out once, as the list opens. A move only swaps `m.theme`, and does no file reads or colour work.
- `pace.go`: while the pop-up is open a key is drawn no sooner than the last drawing took, so holding an arrow skips to the theme it stopped on.
- A preview changes this window only. Nothing is written, and no other window is told, until enter or save.

## My calls
- Moving previews and enter keeps. Clicking a row previews it, and clicking it again keeps it. A click outside does what esc does.
- `a` uses a light theme for when the computer is light, or a dark one for when it's dark, giving settings.json's pair. The box says InOut can't follow the computer yet. Enter names one theme for always. When it would put the window on a theme that's neither the selected one nor the one in use, it asks for a second press.
- In a window too small for the list the theme in use shows, and only esc does anything, as nothing on the screen would say what a key did.
- Saving your own theme reads its file again first, so a hand edit made meanwhile stays.
- Saving a changed shipped theme asks for a name and writes a copy with only what differs. Changing your own saves to its file.
- `s` saves colours and enter types a value, as enter edits a row on the settings page. esc with changes asks once before dropping them.
- Changing a colour also takes out overrides in the same file that were worked out from the old one, as extending a theme does. A new background would otherwise keep the old panels.
- Two states that look alike, or a colour that can't be read, are said beside the colour, with `f` for the nearest that works.
- Copy gives a shipped theme's whole file, and yours as you wrote it. When yours extends another of yours, every colour is written out, so it works without that file.
- Paste takes ctrl+v or cmd+v in the list, or `p`, which reads the clipboard. Text round it, code fences, curly quotes and non-breaking spaces are all right. It's previewed with a name to accept. A name that's taken gets a number, so nothing is overwritten.
- Rename changes the name shown, not the file's, so settings.json still finds it.
- Deleting asks first. If it's in use, the window goes back to the shipped theme it was made from, or `dark`. One that another of yours extends can't be deleted until that one is.
- A theme file that can't be read is listed with what's wrong. It can only be deleted from here.
- No key of its own: a theme isn't changed often enough. `themes` can be given one in `keys`.
- No `inout theme` command: an agent can write the file and the setting itself.

## Left out
- Single overrides such as `border`: the file does that.
- Following the computer, and the forum, board and notes changing while they're open: Themes live everywhere (1C).
