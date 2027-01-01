# Keys

Every key InOut comes with.

## Keys

Direct keys work on their own, and InOut takes them before the tab's program sees them. Everything else you type goes to the program. To send it a direct key, press the prefix (`ctrl+b`) and then that key, or change InOut's key in Settings.

Four keys are translated on their way to a tab. `cmd+left` and `cmd+right` go to the program as `ctrl+a` and `ctrl+e` (start and end of the line), and `option+left` and `option+right` as `esc b` and `esc f` (back and forward a word). `home` and `end` do the same as `ctrl+a` and `ctrl+e` at a shell prompt or in Claude, and reach a running program such as less or vim as they are. A direct key you've set yourself wins over all of this.

The tables are the keys as they come. A direct key you've changed is shown under its new key in help, and one you've cleared isn't listed there.

### Harnesses

| Key | Action |
| --- | --- |
| `ctrl+shift+space` / `ctrl+space` | The top-level harness as a float; again to put it away |
| `ctrl+shift+s` | Go to this project's harness (its main agent) in the main area; again to go back |

The prefix then `space` also brings up the top-level harness, and the prefix then `S` this project's. `ctrl+space` doesn't always reach InOut: macOS can take it to switch keyboard input source (System Settings, Keyboard, Keyboard Shortcuts, Input Sources turns that off), and Warp opens its own agent with it unless you clear that in Warp's keyboard shortcuts. Warp also uses `ctrl+shift+space` while you have something selected with Warp's own selection.

### Moving between areas

Six areas can have the keys: Everything and Projects (the projects list), the sessions list, the Session block under it, the terminal, and the session's side view when it has one. The one that has them has a blue border. In the terminal every key goes to the program, so you leave it with the `ctrl+shift` keys. In a split they go to the next pane that way first.

| Key | Action |
| --- | --- |
| `ctrl+shift+h` / `ctrl+shift+left` | Go to the area on the left, from anywhere |
| `ctrl+shift+j` / `ctrl+shift+down` | Go to the area below |
| `ctrl+shift+k` / `ctrl+shift+up` | Go to the area above |
| `ctrl+shift+l` / `ctrl+shift+right` | Go to the area on the right |
| `h` `j` `k` `l` / arrows | In a list: `j` and `k` move rows and carry on into the area below or above at the end of the list, `h` and `l` go to the area on the left or right. With `vim` off, only the arrows |
| `esc` / `q` | In a list, back to the session |
| `ctrl+shift+b` | Go to the sessions list. In a window too narrow for the columns, slide the projects list out over the terminal, and again to put it away |

**Going to a project.** Pick one in the palette, the project picker or search, click it in the projects list, or press the last project key, and the keys go to what it opens: the session you were on there, or its forum if that's what comes up. So you can type straight away. The bottom bar shows the key for its sessions list until you do: `ctrl+shift+b`, or `ctrl+shift+h` in a window too narrow to show the list (with the lists hidden by `ctrl+b` then `z`, press that first). A project with nothing open puts the keys in its sessions list.

In the projects list itself, the moves and `1`-`9` keep the keys there, and `enter` goes on to the sessions list. Where the window has no room for the sessions list, a click on a project brings it out, with the keys in it.

### In the projects and sessions lists

| Key | Action |
| --- | --- |
| `enter` | On a project, go on to the sessions list; on a session, go to it in the terminal; on a repo's heading, go into its own project, or add one; on any other heading, fold it. A click does the same, but on a repo's arrow it folds, and on a project it gives the keys to what opens (see "Going to a project" above) |
| `1`-`9` | Go to the row with that number. In the projects list, `1` is the main harness and `2` to `9` are projects. In the sessions list they're sessions |
| `space` | Fold or unfold a repo or a group (also `za`, with vim on). On a session, peek it: what it says and the last lines of its screen, without going there. `j`/`k` peek the next one, `enter` goes there, `esc` or `space` closes |
| `/` | Search (it opens in the projects list, see [Moving around](window.md#moving-around)) |
| `n` | New project (projects list) |
| `m` / `a` / `x` / `r` | Move a session to another project, archive a project, close a session, rename. In the projects list, `m` and `x` are for the open session, from the row of the project it's in |
| `.` | The project's settings |
| `u` | Restore a project, in Archived |
| `J` / `K` | Move the session down / up the list |
| `o` | Claude's record for the highlighted session |
| `tab` / `shift+tab` | Next / previous link in Claude's record |

### Sessions and attention

| Key | Action |
| --- | --- |
| `ctrl+shift+n` / `ctrl+shift+p` | Next / previous session in the list, and what's over them: the project's harness, notes and forum, the repo's main agent and board, then its sessions |
| `cmd+ctrl+shift+n` / `cmd+ctrl+shift+p` | Next / previous in the projects list: All projects, the main harness, Top level, then each project, a repo's own first |
| `ctrl+shift+g` | Go to what needs you |
| `ctrl+shift+d` | This session's decisions, in the decisions strip under it, and from there back to the session |
| `ctrl+t` | New shell in this project |
| `ctrl+shift+t` | Reopen the tab that closed last |
| `ctrl+alt+up` / `ctrl+alt+left` | Move the session up |
| `ctrl+alt+down` / `ctrl+alt+right` | Move the session down |

The prefix then `tab` goes to the session you were in before this one, and again comes back. The palette lists the last five under RECENT while you haven't typed, so `:` then `enter` goes there too, and typing `waiting`, `working`, `done` or `paused` finds sessions by state. The prefix then `c` opens a new Claude session.

The prefix then `D` opens all decisions, in the Decisions tab of the global float. `ctrl+shift+d` opens this session's, in the decisions strip under it. Pressed there it goes back to the session, as `esc` and a click in the session do. The strip says in its border how many are waiting (under a main agent, in the whole project), and whichever of the two has the keys has the blue border.

### In a split

These go to the program when the session isn't in a split. The first four do too in a terminal that can't tell them from other keys, such as macOS's Terminal.

| Key | Action |
| --- | --- |
| `ctrl+alt+h` / `ctrl+alt+j` / `ctrl+alt+k` / `ctrl+alt+l` | Move the pane's edge left / down / up / right. Hold it to go on |
| `ctrl+alt+f` | Show only this pane; again to show them all |

### Everything else

| Key | Action |
| --- | --- |
| `ctrl+alt+p` / `cmd+k` | Command palette |
| `ctrl+shift+?` / `ctrl+?` / `ctrl+shift+/` | Help (terminals name the same key differently) |
| `ctrl+\` | Project float |
| `ctrl+\|` / `ctrl+shift+\` / `ctrl+shift+\|` | Global float (terminals name the same key differently) |
| `ctrl+x` | Copy mode |
| `ctrl+shift+e` | Notes for this project |
| `ctrl+shift+o` | Claude's record of this session |
| `ctrl+shift+,` / `ctrl+<` | Settings |

### cmd keys in iTerm2 and Warp

A terminal can keep a cmd key for itself, and then InOut never sees it. `ctrl+alt+p` and the keys after the prefix work in every terminal: the prefix then `:` for the palette, and the prefix then `J` and `K` for next and previous in the projects list. To use `cmd+k`, `cmd+ctrl+shift+n` and `cmd+ctrl+shift+p` as well, try the steps below. They're from each terminal's own documentation and haven't been tested.

In iTerm2, go to Settings > Profiles > Keys > Key Mappings and add one mapping for each key: click "+", press the key, choose the action "Send Escape Sequence" and type the text from this table. iTerm2 sends the ESC character before it, so leave that out.

| Key | Text |
| --- | --- |
| `cmd+k` | `[107;9u` |
| `cmd+ctrl+shift+n` | `[110;14u` |
| `cmd+ctrl+shift+p` | `[112;14u` |

If iTerm2 has a menu shortcut on the same key, that may win over the mapping.

In Warp, `cmd+k` is "Clear Blocks". Clear that shortcut, or give it another key, in Settings > Keyboard shortcuts. Warp's documentation doesn't say whether it passes cmd keys on to the program, so the three keys may still not reach InOut.

### Prefix

The prefix is `ctrl+b`. Press it, then one of these, in the groups the prefix menu has. The bottom bar shows it as `^b more keys`. Settings calls it the first key of a shortcut, and the menu the shortcut list. `ctrl+b` again sends the prefix itself to the tab.

These, and the keys named in the rest of these pages, are the ones InOut comes with. If you've changed one (see [Your own shortcuts](settings.md#your-own-shortcuts)), use yours: help and the prefix menu show the keys you have.

#### Global

| Key | Action |
| --- | --- |
| `space` | The top-level harness as a float, inside a project too (again to put it away) |
| `\|` | Global float |
| `N` | Notifications: today's, in the global float |
| `j` | Give the keys to [the card about a stuck session](sessions.md#a-session-stuck-on-you) |
| `w` | Overview, full screen; again to close |
| `y` | Catch me up, full screen; again to close |
| `g` | Go to what needs you |
| `G` | Back from what needs you, to where you were before. When you're comparing [several goes at one job](sessions.md#several-goes-at-one-job), back to their card |
| `:` or `/` | Command palette |
| `J` / `K` | Step projects: next / previous in the projects list |
| `o` | Switch project |
| `shift+tab` | Back to the last project you were in, on the session you had open there; again to come back |
| `?` | Help |
| `,` | Settings: change `settings.json` from inside InOut |
| `d` | Leave InOut running, close the window (tabs carry on) |
| `Q` | Stop InOut and every tab (asks first) |
| `I` | Weekly suggestions: what the weekly run suggests changing in your instruction files, in the global float |

#### Project

| Key | Action |
| --- | --- |
| `S` | Go to this project's harness (again to go back) |
| `e` | Notes for this project |
| `f` | The project's forum |
| `B` | The project's board |
| `V` | Project changes |
| `.` | This project's settings: its name, colour and the rest |
| `\` | Project float |
| `O` | All notes in this project, to open one |

#### Session

| Key | Action |
| --- | --- |
| `n` / `p` | Next / previous session in the list |
| `tab` | Back to the last session you were in: the one you were in before this one; again to come back |
| `1`-`9` | Go to that numbered session |
| `t` | New shell in this project |
| `c` | New Claude |
| `C` | New session, pick the agent from a list, such as Codex |
| `x` | Close the session |
| `r` | Rename the session |
| `'` | Show all of each session's summary under the sessions list, or go back to a line or two |
| `X` | Clear the notes Claude has put in this session's summary |
| `m` | Move the session (and those under it) to another project |
| `<` / `>` | Move the session up / down |
| `L` | Update the tab to the newest InOut, or the plugin's tab a float shows (asks first) |
| `k` | Stop what a session started, when the bottom bar says in red that it has far too many programs running (asks first) |
| `H` | Closed tabs: the ones that closed lately, to reopen one |
| `u` | Reopen the tab that closed last |
| `R` | Claude's record of this session |
| `Y` | Timeline of this session |
| `i` | Decisions this session waits on: goes to the open session's decisions strip |
| `U` | How much the project's sessions decide, and how they tell you when they're stuck: two sliders. `tab` in there goes to just this session. In the Decisions tab, for the project of the session you're looking at there |
| `&` | What this session left undone, its [loose ends](sessions.md#loose-ends): sends it back to finish them |
| `*` | [A tour of what this session changed](sessions.md#a-tour-of-a-change), or asks it to write one |
| `P` | Pins: the list of this tab's pinned text |
| `W` | Improve prompt: rewrites what you've typed to this Claude as a full brief, for you to take or leave |
| `l` | Links: every link seen in this tab |
| `E` | Add a line to this tab's notes |
| `a` | Ask a quick question |
| `A` | Your quick questions: the list of open and earlier ones |

#### View

| Key | Action |
| --- | --- |
| `b` | Go to the sessions list |
| `left` / `down` / `up` / `right` | Go to the area that way |
| `[` | Copy mode |
| `h` | Put a letter on each link, file, branch, commit and command on screen, to copy it or type it in |
| `q` | Copy menu: `a` copies the session's last answer, `b` its branch, `f` its folder and `l` the last link in it, on screen or not |
| `z` | Hide or show both lists |
| `v` | Go to the session's side view, or from it back to the session. From a harness in a float, go to that harness and its side view in the main area |
| `]` | See what the tab's screen showed earlier |

#### Split

Two or more tabs side by side: see [Two tabs side by side](splits.md#two-tabs-side-by-side).

| Key | Action |
| --- | --- |
| `s` | Put another tab beside this session, or take one out of the split |
| `-` | Put the tab you were in before this one beside it |
| `M` | Put the project's harness on the left; again to take it out |
| `%` / `"` | New shell in a pane on the right / below |
| `+` | New Claude in a pane beside this one |
| `F` | Show only this pane; again to show them all |
| `!` | Take this pane out of the split. Its tab stays open |
| `=` | Make the panes the same size |
| `;` | Back to the last pane you were in, the one you were in before this one; again to come back |
| `{` / `}` | Swap this pane with the one before / after it |
| `Z` | Arrange the panes: resize, swap, show only one, or take one out |

#### Plugins

The keys of plugins you've installed. The decisions plugin, which InOut comes with, has one after the prefix, and the menu shows it under Global:

| Key | Action |
| --- | --- |
| `D` | Decisions, in the global float |

Any other direct key after the prefix is sent to the tab. While the project float or the global float is open, the prefix then `x` closes the shell or pin showing in it, not the tab under it.

Wait after the prefix and a menu of every key that works after it pops up, in groups: Global, Project, Session, View, Split, and Plugins when a plugin has one. `esc` cancels it, and the bar says `prefix › waiting for a key · esc cancel` while it's up. In a window too small for all of it, the menu's last line says `?` has every key. Change any of them in Settings, under Keys, and the menu, help and hints show what you set. "Wait before the shortcut list" in Settings is how long it takes to show (0 is straight away), and "Where the shortcut list appears" is its corner.

Help lists the keys after the prefix in the menu's groups and words. Plugins' direct keys and their keys after the prefix are listed there with their whole titles too (other plugins' under PLUGIN KEYS, see [Using plugins](using-plugins.md); the decisions plugin's under FLOATS).
