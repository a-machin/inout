# The last of the floatterm

Four things the floatterm did and InOut doesn't, from the roadmap's stage 5 list. The code was checked first: all four are still missing.

## 1. A shell that comes back says what last ran in it

After a Mac restart a shell comes back as `zsh`, the same as every other. Its row in column 2 becomes `zsh · ran npm run dev`, its Session block has `Last ran: npm run dev`, and the tab history shows it after the folder. It goes once something new runs. Nothing is ever run again.

**Where it comes from.** Showing it from what the terminal already kept isn't possible: a tab's output is only in its holder's memory, which goes with the restart, and the shell's own history file is shared by every tab. So something has to be saved. The server already reads the command line of whatever runs in a shell every 2 seconds, and it saves a cut-down form of that:

- the program's name, then at most two plain words (lowercase letters, `-`, `:` and `_`) or a script's file name
- it stops at the first flag, address, number, `=` or anything else, and right after a word like `login`, `auth` or `password`. A `…` says there was more

| Ran | Saved |
|---|---|
| `npm run dev` | `npm run dev` |
| `mysql -u root -phunter2` | `mysql …` |
| `psql postgres://ash:pw@db/x` | `psql …` |
| `vault login hunter2` | `vault login …` |
| `python3 manage.py runserver 8000` | `python3 manage.py runserver …` |

The others looked at: the whole line (saves secrets), taking known secrets out of it (misses the ones nobody thought of), and the name alone (`npm` or `node` for half the shells, so it doesn't tell them apart). A secret that's a plain lowercase word in the first two would still be saved. A command that ends within 2 seconds is usually missed.

## 2. A Claude whose resume exits straight away is tried once more

Today it goes to the tab history and stays there. Now it also goes there marked to try again, and the next start reopens it by itself, the way `ctrl+shift+t` does. If that exits straight away too, it leaves the list as a failed reopen does today, and only `inout tab closed --all` has it. If it can't be started at all, it stays in the list and isn't tried again. A toast says so each time. Only one that InOut brought back at a start counts, within 5 seconds, not one the user ended. With `reopenTabs` off nothing is tried again. Reopening it by hand before then takes it off the list, so it can't open twice.

Keeping it out of sight in `tabs.json` was the other way. Then the user couldn't reach it until the next start.

## 3. `ctrl+enter` in the notes

It types the line the cursor is on into the session behind the project float, closes the float and gives the session the keys, so the user sees the line in its prompt. It never presses enter.

Nothing is typed, and the notes say why in their bottom row, when:

- the notes aren't in the float over a session (they're in the main area, or a page covers the session)
- the session has something typed and not sent, which includes a line put there this way
- its Claude is asking something, or hasn't the terminal
- the shell is running something, or the tab is neither a shell nor a Claude

The server decides, on the tab's own input queue, so a key can't slip in between the check and the line. It's a call only a notes tab can make, not a new plugin permission.

What it can't see: text brought back with the up arrow counts as not typed, and so does text still there after an enter that didn't send it (picking an `@file`, `\` then enter in Claude, the second line of a `for` in a shell). Forum posts have the same limit today. The line is then added after that text, still not sent.

## 4. Turning tab icons on

The tabs open then that have no emoji get one straight away. Those that have one keep it.
