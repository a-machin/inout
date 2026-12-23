# A project's settings page

One page, opened from a project, to give it a colour, a description, a name and the rest, see what's its own and what comes from the main settings, and put any of it back with one key.

```
╭ Settings · Kitchen timer ────────────────────────────────────────────────╮
│ Name                    Kitchen timer                                    │
│ About                   A timer that shouts when the …      this project │
│ Colour                  none  ‹ ■ ›  ■  ■  ■  ■  ■  ■  ■    this project │
│ Repo                    ~/src/kitchen                         worked out │
│ Agent                   claude                                   default │
│ Desktop notifications   on  ‹ off ›                        main settings │
├──────────────────────────────────────────────────────────────────────────┤
│ The sentence on the selected row.                                        │
│ This project's own. u puts it back to on, from the main settings.        │
╰──────────────────────────────────────────────────────────────────────────╯
```

## How it's built

It is the main settings page with a project's rows in it, so there's one drawing, one set of keys and one mouse. The two ways considered against it: a second page that shares helpers, which would drift apart, and the project's rows as a section of the main page, which can't say which project it's about.

- `settingsPage.project` says whose page it is. `projectpage.go` has the rows, saving and what's under them.
- The window asks the server for each change (`project-set`), as agents write to the same file. The server's answer closes the text box, and a refusal keeps it with the server's own words under the rows.
- Name and repo go through the code a rename and `project_set_repo` use, and stay in the project's record.
- Every window already gets every project's settings when one changes, so an open page follows.

## Calls made

- **Where the colour shows.** A `▪` before the project in column 1, in the cells its indent already has, so nothing moves and it lines up. The name at the top of column 2 takes it. Nowhere else. A repo's own project is its heading, so its colour is the heading's.
- **How it's chosen.** `←`/`→` through none and the eight colours repos already use. `enter` has a box to type one in, with the theme picker's dials under the rows; each follows the other. It's drawn as near to what was chosen as reads on every row background of the theme, worked out once per colour and theme. One that looks like needs you, working, done or an error in the theme is allowed, and the page says so.
- **By mouse** the project's name at the top of column 2 opens the page, as a click on its row in column 1 takes the keys to column 2.
- **A project with no description** says "^b . adds one", rather than to ask its main agent.
- **Its own or not** is said in words at the right of the row, and in full under the rows. Something with no main setting behind it (a description, a colour) says none.
- **Added:** `notify` (one noisy project), `sleepAfterHours` (one you come back to) and `archiveAfterHours` (one that mustn't put itself away). Each works where it's used.
- **The top level** has the main settings, and says why. A repo with no project of its own says it has none.
- `u` puts back, as `u` restores in column 1.

## Left out

- An icon: the colour does the finding, and an emoji can go in the name.
- A default role: the main agent picks one for each session, and a session you open yourself has none.
- Theme, layout and the other looks: a window shows several projects at once.
- `shell`, `view` and `edit`: they're commands, and agents can write to the file.
- `scrollback` and `reopenTabs`: nobody would want them for one project.
