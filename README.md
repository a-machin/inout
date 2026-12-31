# InOut

InOut is a terminal app for Warp that keeps a set of tabs (shells, Claude Code, nvim) running in the background, so closing the window, installing a new build or a server crash doesn't stop what's running in them.

The window has two lists to the left of the terminal. The first, the projects list, has Everything (what needs you, across every project) over Projects, grouped by repo. The sessions list has the project you're in: where it's up to, its harness, notes, forum and board, then its sessions, with the Session block under them about the open one. The terminal is the open session, harness, forum, board or notes. A bar along the bottom lists the keys for wherever you are. Anything else, such as the main harness from its key or the palette, opens as a float over the terminal and closes back to where you were.

## Install

On a new machine (Mac or Linux), with `git` and `go` installed, one line sets InOut up:

```
git clone https://github.com/a-machin/inout ~/.local/share/inout/source && ~/.local/share/inout/source/scripts/setup
```

That clones InOut to `~/.local/share/inout/source`, checks out the newest release tag (`vX.Y.Z`) when there is one, builds it, copies it to `~/.local/bin/inout` and runs `inout setup`. A build made from that clone at a release tag updates itself (see Updates). If `go` isn't found it stops before building and says how to get it (`brew install go`; Bazzite ships Homebrew).

For development, `make install` builds `bin/inout`, copies it to `~/.local/bin/inout` and runs `inout restart`, which swaps a running server for the new build while the tabs carry on. If the Decisions plugin's checkout is beside this one (or where `DECISIONS=<folder>` says), it's built first, and nothing is installed if that fails. A build from your own checkout never updates itself. What starts again after it, and what doesn't, is in "After a development build" below. Run `inout` to open the window. `make build`, `make test` (`go test -race ./...` plus the plugin tests, at low priority and one full run at a time; `scripts/test ./internal/app` does the same for just the packages you name, two such runs at a time in the order they asked, or one while memory is nearly out, when every run also waits up to five minutes; when tests fail it ends by saying whether they fail without the branch's change too and how often they fail in other sessions, and `scripts/test -base ./internal/app -run '^TestX$'` runs one on the commit the branch started from), `make test-linux` (the same tests in a Linux container, needs Docker) and `make lint` (`go vet ./...`) do what they say. `scripts/perf bin/inout` times a build in a throwaway InOut (keys, tab switches, starts, processor, memory), `scripts/perf compare` puts two runs side by side, and `scripts/perf hold <command>` keeps test runs from starting between several. `scripts/test` starts nothing while a build is being timed, for up to 45 minutes. `scripts/trim-cache 24` deletes what Go's build cache hasn't used for a day, when nothing is building. `make release` is for whoever publishes releases (see Updates).

InOut's own yes/no questions (quitting, updating a tab, closing one from the prefix or the palette) show in a box in the middle of the screen, over the dimmed tab, with a line naming what `y` and `n` / Esc do. Keys typed in the first 0.4 s don't answer it. One that an agent's command asks takes a key only once you've typed nothing for a second, and says so until then, so the `y` of a word you were typing isn't a yes. An answer then waits just over half a second, with the other answers faded, and another key in that time takes it back, so nor is the `y` of a word you've just started. Esc says no at once. What you type meanwhile goes nowhere, and a paste never answers. A click on either answer gives it, and one outside the box says no.

Updating a tab moves it to the new build. Press the prefix then `L`, take "Update tab to the newest InOut" or "Update all tabs to the newest InOut" in the palette, or ask an agent to. It always asks first.

- **What happens:** the small process that keeps the tab's program running (its holder) is swapped for the new build, and the program carries on.
- **A forum, board or notes tab** is InOut's own program, so that starts again too, unless something is half written in it.
- **"Update all tabs to the newest InOut"** does every tab, the floats' shells included. It starts a plugin's tab again only if its program has changed and the last key typed there was Enter.
- **Which are old:** a tab on an older build has a grey `↻` before its name in the lists, and "Update all tabs to the newest InOut" in the palette says how many there are.
- **A tab from a very old InOut** can't be swapped, so its program is started again in the same folder, and the question says so. Update those one at a time, while they're idle.
- **A Claude tab whose program starts again** uses `claude --resume`, carrying on with the same conversation, only when its session id is known. Otherwise it starts with what it was first opened with. A shell tab a Claude left a session in resumes that session the same way.
- **A program that ignores being hung up** is stopped after 5 s.

While InOut starts, a loading screen says what it's waiting for. Text you type then goes to the tab that opens. Enter, other keys and a paste of several lines aren't kept, and nothing is sent to a session that's asking you something, or when no session is open. InOut says so when it drops something. `ctrl+c` leaves.

When the server starts and has to start tabs' programs again (after a Mac restart, say), the tab on screen comes back first, then the ones you were in last. Claude tabs start up to 1.5 s apart, the bottom bar counts them as they come back, and a toast says how many it reopened. Once the window is open, going to a tab that isn't back yet moves it to the front, and everything you type for it, enter included, is kept until it is.

A Claude tab whose conversation has gone (no transcript left in `~/.claude/projects`) starts a fresh `claude` in its folder rather than a resume that would exit at once. So does one reopened from Closed tabs.

After a development build (`make install`, or `inout restart` once another build is in `~/.local/bin`):

| What | Moves to the new build |
|---|---|
| The server, and each plugin's own service | At once |
| Forum, board and notes tabs | By themselves, usually within 15 seconds, where you were in them. A board can take a minute longer, while its lanes keep the places they had when you last used it. One you're using waits until you've stopped for 3 seconds, and one with something half written until it's sent or cleared |
| A plugin's tab in a float, such as Decisions | Once its program's file has changed and you've left it for about a minute. If the last key you typed there wasn't Enter, once it has been out of sight for ten |
| Sessions and shells | Never. Their programs aren't InOut's. Each tab's holder (the process that keeps its program running) stays on its old build until you update the tab, and works as before. Updating also moves it to the small holder, which takes about 5 MB rather than 12. `inout version --holders` says which each tab has |
| An open window | When you close it and run `inout` again |
| A plugin's panel, such as the decisions strip | At once when each window has its own, as the strip does. One that windows share, only the next time its program starts |
| A plugin's space over a tab | Not by itself, as it may have a file open in an editor. It's the new one the next time its program starts |

To start one view again by hand, go to it and press the prefix then `L`: a forum, a board, notes, or a plugin's tab in a float. A forum or board with something half written is left, and says so. InOut can't see into a plugin's tab, so the question warns you. It goes by the installed file and not only the version, so two builds of the same commit (`-dirty`) count as different.

A forum, board or notes tab from before builds could do this is started again once by the server, when it's off screen and at rest.

Two things to check by hand after installing, as Warp can't be tested from here: Shift+Enter should reach Claude Code as a new line, and running `make install` while Claude is mid-answer in a tab should leave that tab carrying on.

### inout setup

`inout setup` checks everything InOut needs on this machine and only changes what's wrong, printing one line per change. It can be run any time, and `inout install-claude` is another name for it. It:

- finds Claude Code and adds InOut's hooks and MCP server to it (see Claude in a tab), moving them if InOut has moved. With no Claude Code, it leaves Claude's settings alone and says which other agents it found, such as Codex, and how to start one. Install Claude Code later and run it again to connect it. With no agent at all, it says how to install one and exits 1.
- offers to add `~/.local/bin` to `PATH` in your shell's rc file when it isn't there.
- says whether this build updates itself, and why not if it doesn't ("Updates: off, this is a build of e34c3b8 from ~/inout").
- on Linux, checks for a colour emoji font and offers to write a fontconfig file that makes it every font's fallback, then says which way copying works (`wl-copy`, `xclip`, `xsel`, or OSC 52 through the terminal).

`inout setup --uninstall` takes the Claude Code wiring out. `inout setup --undo-emoji-font` removes the fontconfig file InOut wrote. Separately, when the server starts it checks that Claude Code's hooks and MCP server still point at an InOut that exists, and repairs them if not, with a toast ("Moved Claude Code's InOut hooks to ~/.local/bin/inout"). A path that exists and is a different InOut build is left alone. It does nothing when `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` is set.

### Updates

A build updates itself when its version is exactly a release tag (`v0.4.0`, not `v0.4.0-3-gabc123`), it was built from the clone in `~/.local/share/inout/source`, and it's running from `~/.local/bin/inout`. The server fetches tags in that clone a minute after it starts and every 6 hours, checks out the newest, builds it, tests the new binary and installs it to `~/.local/bin/inout`, keeping the old one as `inout.old`. It then swaps the server for the new build once no window has had a key, paste, scroll or click for a minute, no plugin's pop-up is open and InOut isn't waiting for an answer from you. Tabs keep running. A toast says "InOut updated to v0.4.1", or "InOut v0.4.1 didn't build, so this one stays" and which log says why if it failed. If the new build can't talk to an open window, the swap waits until no window is open and the toast says to close and reopen InOut. Tabs stay on the old build until you update them, with the prefix then `L`. What happened is in `update.log` and `update.json` in the state folder. With "Install updates automatically" off in Settings, none of this happens by itself, and a release already installed waits for it to be on again, or for `inout restart`. Turned on again, InOut looks at its next six-hourly check.

`inout update` does the same now and prints each step. `inout update --check` only fetches and says what's newer. `inout update --undo` puts `inout.old` back and swaps the server. On a build that doesn't update itself it says why, and on your own build it asks y/n first when there's a clone to update from, and otherwise says how to make one.

`make release` makes a release: it refuses unless on `main` with a clean tree matching `origin/main`, runs both test suites, tags the next patch version (`BUMP=minor` or `BUMP=major` for others) and pushes `main` and the tag to `origin` and to a remote named `github`. `DRY_RUN=1` shows what it would do.

### Linux

InOut runs on Linux (built for Bazzite, with Warp). Notifications go through the desktop's D-Bus service, copying uses `wl-copy`, `xclip` or `xsel` and falls back to OSC 52 through the terminal when none is installed (on Bazzite `rpm-ostree install wl-clipboard`, then reboot, makes it reliable), and the server starts in its own systemd scope (`inout-server-<pid>.scope`) so closing Warp doesn't stop the tabs. Updates are on, as on the Mac.

If emoji draw badly in Warp, `inout setup` offers the fontconfig fix, or set "Icons in notifications and history" to shapes in Settings.

## Keys

Direct keys work on their own. Anything else you type goes to the tab's program, so InOut never takes a key from Claude or nvim.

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

### In the projects and sessions lists

| Key | Action |
| --- | --- |
| `enter` | On a project, go into the sessions list; on a session, go to it in the terminal; on a repo's heading, go into its own project, or add one; on any other heading, fold it. A click does the same, but on a repo's arrow it folds |
| `1`-`9` | Go to the row with that number. In the projects list, `1` is the main harness and `2` to `9` are projects. In the sessions list they're sessions |
| `space` | Fold or unfold a repo or a group (also `za`, with vim on). On a session, peek it: what it says and the last lines of its screen, without going there. `j`/`k` peek the next one, `enter` goes there, `esc` or `space` closes |
| `/` | Search (it opens in the projects list, see Moving around) |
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
| `ctrl+shift+n` / `ctrl+shift+p` | Next / previous session in the list, and what's over them: the repo's main agent and board, the project's harness, notes and forum, then its sessions |
| `cmd+ctrl+shift+n` / `cmd+ctrl+shift+p` | Next / previous in the projects list: All projects, the main harness, Top level, then each project, a repo's own first |
| `ctrl+shift+g` | Go to what needs you |
| `ctrl+shift+d` | This session's decisions, in the decisions strip under it, and from there back to the session |
| `ctrl+t` | New shell in this project |
| `ctrl+shift+t` | Reopen the tab that closed last |
| `ctrl+alt+up` / `ctrl+alt+left` | Move the session up |
| `ctrl+alt+down` / `ctrl+alt+right` | Move the session down |

The prefix then `tab` goes to the session you were in before this one, and again comes back. The palette lists the last five under RECENT while you haven't typed, so `:` then `enter` goes there too, and typing `waiting`, `working`, `done` or `paused` finds sessions by state. The prefix then `c` opens a new Claude session.

The prefix then `D` opens all decisions, in the Decisions tab of the global float. `ctrl+shift+d` opens this session's, in the decisions strip under it. Pressed there it goes back to the session, as `esc` and a click in the session do. The strip says in its border how many are waiting, and whichever of the two has the keys has the blue border.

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

A terminal can keep a cmd key for itself, and then InOut never sees it. `ctrl+alt+p` and the keys after the prefix work in every terminal: the prefix then `:` for the palette, and the prefix then `J` and `K` for next and previous in the projects list. To use `cmd+k`, `cmd+ctrl+shift+n` and `cmd+ctrl+shift+p` as well, try the steps below. They come from each terminal's own documentation, and we haven't tried them.

In iTerm2, go to Settings > Profiles > Keys > Key Mappings and add one mapping for each key: click "+", press the key, choose the action "Send Escape Sequence" and type the text from this table. iTerm2 sends the ESC character before it, so leave that out.

| Key | Text |
| --- | --- |
| `cmd+k` | `[107;9u` |
| `cmd+ctrl+shift+n` | `[110;14u` |
| `cmd+ctrl+shift+p` | `[112;14u` |

The iTerm2 page we read doesn't say whether a mapping wins over a menu shortcut on the same key.

In Warp, `cmd+k` is "Clear Blocks". Clear that shortcut, or give it another key, in Settings > Keyboard shortcuts. Warp's documentation doesn't say whether it passes cmd keys on to the program, so the three keys may still not reach InOut.

### Prefix

The prefix is `ctrl+b`. Press it, then one of these, in the groups the prefix menu has. The bottom bar shows it as `^b more keys`. Settings calls it the first key of a shortcut, and the menu the shortcut list. `ctrl+b` again sends the prefix itself to the tab.

These, and the keys named in the rest of this README, are the ones InOut comes with. If you've changed one (see [Your own shortcuts](#your-own-shortcuts)), use yours: help and the prefix menu show the keys you have.

#### Global

| Key | Action |
| --- | --- |
| `space` | The top-level harness as a float, inside a project too (again to put it away) |
| `\|` | Global float |
| `N` | Notifications: today's, in the global float |
| `j` | Give the keys to [the card about a stuck session](#a-session-stuck-on-you) |
| `w` | Overview, full screen; again to close |
| `y` | Catch me up, full screen; again to close |
| `g` | Go to what needs you |
| `G` | Back from what needs you, to where you were before, or from a go to [its card](#several-goes-at-one-job) |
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
| `P` | Pins: the list of this tab's pinned text |
| `&` | What this session left undone, its [loose ends](#loose-ends): sends it back to finish them |
| `*` | [A tour of what this session changed](#a-tour-of-a-change), or asks it to write one |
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

Two or more tabs side by side: see [Two tabs side by side](#two-tabs-side-by-side).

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

The keys of plugins you've installed. The decisions plugin has one after the prefix, which the menu shows under Global:

| Key | Action |
| --- | --- |
| `D` | Decisions, in the global float |

Any other direct key after the prefix is sent to the tab. While the project float or the global float is open, the prefix then `x` closes the shell or pin showing in it, not the tab under it.

Wait after the prefix and a menu of every key that works after it pops up, in groups: Global, Project, Session, View, Split, and Plugins when a plugin has one. `esc` cancels it, and the bar says `prefix › waiting for a key · esc cancel` while it's up. In a window too small for all of it, the menu's last line says `?` has every key. Change any of them in Settings, under Keys, and the menu, help and hints show what you set. "Wait before the shortcut list" in Settings is how long it takes to show (0 is straight away), and "Where the shortcut list appears" is its corner.

Help lists the keys after the prefix in the menu's groups and words. Plugins' direct keys and their keys after the prefix are listed there with their whole titles too (other plugins' under PLUGIN KEYS, see Plugins; the decisions plugin's under FLOATS).

## Narrow windows

The program in the terminal keeps at least 80 columns, so a narrower window shows less beside it:

| Window | What shows |
| --- | --- |
| 140 columns and up | Both lists and the Session block |
| 120 to 139 | The projects list made narrow: each project is four letters in its repo's colour with one symbol for what's most pressing in it. The sessions list stays, without the Session block |
| 86 to 119 | The rail: a bar for each repo and one symbol for each project. With the pointer on one, a small card beside it has its name and what's waiting in it |
| Under 86 | The terminal alone |

On the rail, or with the terminal alone, a list slides out over the terminal while it has focus. `ctrl+shift+b` brings out the projects list, Enter on a project goes on to the sessions list, and `esc` puts it away. `ctrl+shift+h` from the terminal brings out the sessions list. Search and naming a project bring the projects list out beside the narrow one too. When projects don't fit the height, an arrow at that end says how many more there are, purple if one of them needs you.

## Side view

An agent can open a side view beside its own session, with a plan or a diagram for you to read. It never takes the keys. With no room beside the session, the session's title shows `◫` and the view's name, and a click on that or the prefix then `v` puts the view over the session until you go back. It's the same in a split. From the view, the prefix then `v` goes back to the session. Nothing you type in the view reaches the session.

A view goes when you or the agent closes it, when its tab closes, or when you exit Claude or log out there. `/clear` keeps it, and so does InOut restarting. Long markdown can show as it was sent for a moment before it's formatted, and stays like that, saying so, when formatting takes over a second.

| Key | Action |
| --- | --- |
| `j` / `k` / `down` / `up` | Scroll, with counts like `3j` |
| `ctrl+d` / `ctrl+u` / `pgdown` / `pgup` | Scroll half a page |
| `gg` / `G` / `home` / `end` | The top / the bottom |
| `h` / `l` / `left` / `right` | Move sideways, when a line is cut off |
| `z` | Fill the main area, or go back beside the session. Going back to the session puts it beside it too |
| `x` | Close it (asks first). The agent can open it again |
| `esc` / `q` | Back to the session |

A session you've scrolled back stays where it is while you use the view beside it, with the keys or the mouse. The session's title says how far back it is meanwhile. While it's scrolled back or in copy mode, or you're selecting in it, a view the agent opens or closes waits until you're done, as that changes the session's size. One that takes another's place shows at once, and so does closing it yourself. A click in the view ends copy mode and leaves the session on the lines you were reading. `ctrl+shift+l` goes to it from the session when it's beside it, and `ctrl+shift+h` goes left from it: to the session, or to the sessions list when the view is over the session. With `vim` off, only the arrows, `pgup`, `pgdown`, `home` and `end` move, without counts.

## Overview

The prefix then `w` (or "Overview" in the palette, or the Overview row at the top of the sessions list when All projects is picked) fills the window with a card for every session of every project: what it's doing or asking, its plan, the last four lines of its screen and its branch. The one you're in comes first, then the waiting ones, the ones you were in lately and the rest, and the order stays as it is until you close the page. Main agents have a card too. Each filter is a button with how many it has (a session that works while something of it waits for you is under both Needs you and Working), a card's Peek button shows its session without leaving, and `esc ×` closes the page. Looking here focuses nothing and marks nothing read.

Under the filters it says how many sessions look ready to close and what they hold, such as "6 sessions look ready to close and hold 0.9 GB". `x`, or a click on that line, lists them. Space or a click ticks one, `a` ticks all the ready ones, and `x` closes those ticked. "Closed tabs" opens one again in its conversation. A session is ready when it has been quiet for half an hour and InOut finds nothing left to do in it:

- nothing half typed, asked, flagged or running, and no forum post it hasn't read
- no question in the last thing it said, no decision still open for you, and every step of its own plan done
- nothing uncommitted or unmerged in the folders it worked in

One listed as "may be ready" has something InOut can't tell, which the list says, such as changes in a checkout that several sessions share. InOut can't see a file that a shell command wrote in a folder where the session never used git. It never closes a session by itself for looking ready.

`h` `j` `k` `l` or the arrows move between cards, `enter` goes to one and `space` peeks it, `f` and `F` go to the next and previous filter (All, Needs you, Working, Done), `pgup`/`pgdn` or the wheel turn the page, and `esc` closes. A click selects a card and a second opens it.

Along the bottom are the sessions that closed last, newest first, and your quick questions, three to five of each. `tab` goes to the closed sessions, then the questions, then back to the cards. The arrows move there too, and `enter` or a click resumes a closed session in its own project, goes to an open question or opens an earlier one again. For anything older, use the palette, or the prefix then `A` for every question. A window too short for a card as well leaves them out.

`ctrl+shift+n` and `ctrl+shift+p` walk on from the page's row in the sessions list, which changes to All projects' lists.

## Catch me up

The prefix then `y` (or "Catch me up" in the palette, or its row in the sessions list when All projects is picked) fills the window with what your sessions have been doing, under a line saying where to start. The groups are:

- what needs you: sessions blocked on a decision first, then the longest wait
- what has finished since you looked
- what's in progress
- what's paused: sessions you stopped with `esc`

Each session has two lines while they fit, and one when they don't. One with no summary shows the last thing you typed there, in quotes. Opening the page marks nothing read.

The arrows move (or `j`/`k` with vim keys on), and `enter` or a click goes there. `space` peeks, `t` shows that session's timeline, `c` shows its project's changes (`esc` there comes back) and `esc` closes. `ctrl+shift+n` and `ctrl+shift+p` walk between it, Overview and the lists in the sessions list.

### While you were away

After three days or more without a key or a click in any window, Catch me up opens as a page of what happened meanwhile. A window you open then has it up already, except in focus mode, saying "You've been away 15 days". A window that was open all along says that on its Catch me up button instead (in the bottom bar when there's no top bar), so your first keys go where you meant them, and the button or its usual key opens the page. At any other time it's `w` in Catch me up, or "While you were away" in the palette: with no break that ended in the last 14 days, it covers the last 7 days.

Each project has what it's for, what happened (merges, sessions that finished, stopped or closed, cards done, decisions, forum posts), what's left and its open questions, the ones with most questions first. Projects where nothing happened share a row at the end. A project with nothing left that InOut can see can be archived with `a`, which asks first.

The arrows move. `space` opens a count to its list, and a line to where it came from: the commit, the post, the decision, or the session and when its summary was written. `enter` goes there when there's somewhere to go, `w` shows Catch me up as usual, and `esc` closes.

Its questions are the ones open in the decisions pane, what a session is waiting on, and forum posts marked as needing you with no answer. A post counts as answered once you reply, its author or a main agent replies that it's settled, or the same question is answered in the decisions pane. One asked in two places is counted once.

A question is folded away as one that no longer matters only when that's on record: its session was closed after it was asked, its branch was merged since or deleted, or a later answered question says it replaced this one. Each gives its reason, and `z` shows them all. None is answered or closed for you.

It's put together from InOut's own records and git, with no model, so it uses no tokens. Merges are those on the repo's main branch, here and on origin as last fetched. When something can't be read, the page says so.

## Loose ends

A session often says halfway through a long answer that it left debug logging in or skipped a test, and then finishes with a tick like any other. So sessions are asked to record what they leave undone, and one that has says so:

- Its row says `mostly done ✓2` in the warning colour in place of the green tick, or `✓2` where there's no room. The number is how many loose ends it has.
- The Session block lists them under "mostly done · 2 loose ends", and Claude's record has them in full. Catch me up gives the first.
- The list of finished sessions to close and `project_status` don't call it finished, so your main agent hears of them too.

The prefix then `&`, or a click on them in the Session block, opens the list. `f` sends the session back to finish them: InOut types them in as a message, once the session is at its prompt with nothing half typed. `enter` says they're fine as they are, and the session can't put the same ones back. `esc` leaves them.

It relies on the agent noticing, so a plain tick still only means it said nothing. The answer to "what didn't you test?" in the [closing questions](#closing-questions) counts as one too, until the session is given something else to do.

**What it costs.** Each session is told about it as it starts, in about 45 tokens, and a session with nothing left spends nothing more. Recording some is one tool call: about 100 tokens in a step with another call, or one more read of the conversation by itself. Closing questions, off as InOut comes, cost a turn for every session they ask, whether or not it left anything. On low token use sessions aren't told, so few will record any.

## A tour of a change

The prefix then `*` asks the session you're on for a tour of what it changed, once it has finished: up to six stops, in the order that makes sense, each with what changed, why, and what to check. A question says what it costs first, and nothing asks for one by itself. When it's written the bottom bar says so, and the Session block has "See: tour".

The tour opens over the session with the code of each stop in it. `n` and `p` go from stop to stop, `enter` gives the code the whole pop-up and `esc` goes back to the stop, `r` puts "About stop 2 (overlay.go:88): " in the session's prompt for you to go on from, and `w` asks for a new one.

Each stop points at a real line. InOut looks it up in the file as the session gives it, and refuses the tour if it isn't there. It looks again each time you open the tour, so a line that has moved shows where it is now, and one that has changed or gone says so. It checks where a stop points and not what it says.

**What it costs.** One turn: about 28,000 tokens for a conversation of 200,000, by price as new input. After an hour's quiet Claude's cache of the conversation has gone, and it's about 420,000. The question works it out for the session you're asking. Opening a tour again costs nothing.

## Closing questions

With "Ask closing questions automatically" on in Settings (`askClosingQuestions`, off as InOut comes), a Claude session that has done real work and then been quiet for 45 minutes is asked three things, once: what it didn't test, what whoever picks this up should know that isn't in the commits, and what got in its way. The answers show in the Session block ("Not tested: ...", "To know: ...", "In the way: ..."), and a click on one opens the session's record with all of them in full. So nobody has to wake the session later to find out.

Real work is ten minutes or more, with a file changed or a commit made. Main agents, sessions that stopped on an error and ones asked to finish up and stop aren't asked. The session still counts as finished while it answers, so nothing pops up. InOut asks a session twice at most, the second time only after more real work.

"Ask this session closing questions" in the palette asks now, whichever session it is and whatever the setting is. An agent can do it with `run_action` when you ask it to. For a session it didn't open InOut asks you first, unless it's a main agent, and it can't ask one you stopped with `esc`.

Closing a session that's answering, or archiving its project, waits for the answers for up to a minute and says so. `esc` straight after, or closing it again, closes it at once.

**What it costs.** It's asked while the conversation is still cached, which lasts an hour, and never later: not after the Mac has slept through it, and not when Claude Code is using its five-minute cache or InOut can't tell. These are from the token counts of 205 sessions over 21 days on one Mac, in input-token equivalents, by Claude's published prices.

| | Typical session |
|---|---|
| The message | about 90 tokens |
| Asked while cached | 15,000, or 22,000 if it thinks a lot first |
| Asked once the cache has gone | about 480,000 |
| Asking all the sessions that did real work, once each | 0.3% to 0.5% of what all main sessions used. Twice each at most, so about 1% at worst |

It pays for itself if about 1 session in 20 would otherwise have been woken later to find one of these out. The cheap case hasn't been seen for real yet: the one real run cost about 60,000 after an exit and resume, and a conversation that size is reckoned at about 4,000 when it's all cached. So InOut keeps what each one used. The Session block says it under the answers ("asked at 15:40 · about 4,000 tokens"), the record has the counts, and neither says anything when they can't be read. How the weekly limit weighs cached reads isn't known. With [`tokenUse`](#settings-and-state) on `low` nobody is asked by itself, and with the setting on the block says so.

## Several goes at one job

For a job that could go several ways: "I don't know if I want the filter as a float, a row or a page. I'd know in five seconds if I could see all three." InOut starts two to four sessions on it, each told to go about it differently in a folder and branch of its own, and shows what they came to side by side.

**It costs about as many times one session as there are goes.** So it's worth it for something small, or for something larger once you know where it should go and only the way there is open. Nothing starts a set by itself. An agent's is always asked about first, a main agent's too, and with [`tokenUse`](#settings-and-state) on `low` the question says so.

**To start one yourself**, pick "Try a job several ways" in the palette. Give it a short name, the job, and the ways. Three stock ways are filled in to type over: the smallest change, the cleanest design and the boldest version. Clear one for fewer. `enter` says what it will start, what that costs, how many sessions are working already and how much of the week you've used, and `y` starts it. `esc` closes the form and keeps what you typed.

**An agent** runs `inout goes start`. It has to say that one go is small, or for a large job give your own words on the direction. The question shows you which, so you can see if it's right.

The goes start from the last commit of the session you're in. Work there that isn't committed isn't in them, and the question says so when there is any.

"Compare the ways a job was tried" in the palette shows them, in the session panel. Each has a card with its state, lines added and taken out, its last test run and its branch. While a session works its card has the end of its screen. Once it has finished, the card has a picture in text of what it made, when there's something to look at, and then what it says is good and bad about going that way. A narrow window shows one card at a time.

To see what a go made rather than read about it, `enter` goes to its session and `s` to a shell in its folder. When the session said how to run what it made, the card has the command, and a new shell has it typed at its prompt. InOut never enters it: you press `enter` if you want it run. Once it's typed, your keys do nothing there until it's been on your screen for half a second, and it's two seconds since your last `enter`, as that one may still be held down. That's so in each window you open on that shell, until you've entered the command in one of them. `ctrl+c` always works. Only the characters of a plain keyboard are typed, and nothing a shell would run as something else than it reads as, such as `!`, `fc` or a `#` comment. A command with any of those, or an accented file name, stays in the reply on the card, and you get a plain shell. When it can't be typed, as in macOS's own bash, which doesn't say when it's ready, the bottom bar has it instead. `ctrl+b` `G`, or a click on "back to comparing" in the bottom bar, comes back to the card of the go you're at, from its session or its shell. So with three of them it's `s`, `enter`, look, `ctrl+b` `G`, `→` and again. Two that use the same port can't run at once.

| Key | What it does |
|---|---|
| `←` `→` or `1` to `4` | goes to a card |
| `↑` `↓` | scrolls it |
| `p` | picks it, or takes the pick off, then asks whether to close the others |
| `x` | asks that again |
| `enter` | goes to the session |
| `s` | goes to a shell in the go's folder, a closed go's too, opening one if there's none |
| `r` | looks at git and the replies again |
| `tab` | goes to the next job, when there are several |
| `esc` | closes the page |

Closing the others closes only their sessions, once you've said `y`. Their branches and folders are kept, and Closed tabs opens them again. InOut merges nothing: picking only marks the one you want, which `inout goes list` tells an agent.

Two goes at one job aren't marked as having [changed the same place](#claude-in-a-tab), as they do that on purpose. A set more than a week old with none of its sessions open is forgotten when the next one starts.

## Finish up and stop

"Have all sessions finish up and stop" in the palette asks every working session to finish the step it's on, commit it, say where it got to and stop. It asks you y or n first. It's for the end of the day, or when your usage is nearly gone. It has no key, and the palette only has it while something is working or has been asked.

Or tell any session "finish up and stop". It asks InOut, which asks you in its window, with how many it would tell and what that costs, and nobody is told until you press `y`. The session you told is one of them. "Let them carry on" works the same way.

Each session is told after the tool call it's on, or as it's about to stop. One that's waiting for you is told once you answer. Main agents are asked too. Nothing is typed to a Claude, and nothing is ever closed.

Another agent, such as Codex, can't be told part way through a turn. InOut types the request there as its turn ends, and it gets one more turn to commit in. The page names any it couldn't ask: one that never says what it's doing, one with something half typed in it, or one whose turn failed or that you may have stopped with `esc`. Letting them carry on works the same way, and a session you've given something else since isn't told. A project's usage budget is for your Claude plan, so it only stops Claude sessions.

A page in the session panel ticks them off, going by git and not by what the session says: "all committed", "3 files not committed", "in the middle of a merge", or how long it has been finishing. After 15 minutes a row says it wasn't finished in time. Pick the command again to go back to the page.

`enter` or a click goes to a session. `c` lets them all carry on, days later if you like. It asks first, saying how many start and whether a budget is lifted. Then it types "carry on" into those that stopped, and tells those still going. `a` asks any that have started working since, without a y or n. `esc` closes the page.

Until then, a forum post doesn't wake a session that stopped, or one in the same project that was idle then, unless the post is yours. It comes once they carry on, or when you prompt the session yourself.

What each says as it stops is kept as a file a new agent can carry on from: what's done, what isn't and what comes next. Sessions are told to put no passwords or keys in it, and InOut takes out what looks like one, though it could miss one. They're in `handovers/` in the project's folder, or in InOut's state folder for a session at the top level, so "carry on from the Login page handover in this project" is enough for a new session. Each session has one, replaced the next time it's asked. One that an error stopped leaves none.

Two sessions in one folder both show what isn't committed there, and so do changes of your own.

## A usage budget

"Stop project at % of account usage" in the palette asks for the share, for the project you're in. Type 85 and its sessions stop once 85% of the week is gone. Or tell any session: "stop this project at 85% of the week". An agent has to ask you before it gives a project its first budget, raises one, takes one away, changes how it stops, or lowers it to where sessions would stop now.

The figure is for your whole account, so other projects use it up too. The Session block says "The week is at 85%. Stopped by your budget."

There are two ways to stop, under "How to stop at that usage" in the project's settings. "Finish up first" asks this project's sessions alone to finish up and stop, starting at 83% for a budget of 85%. "At once" pauses each session where it is, as `esc` does: nothing is committed and no file is left. A session waiting on an answer from you isn't touched by that.

`c` on the page of sessions asked to finish up and stop lets them carry on, and the budget doesn't stop them again that week. Raising the budget starts them too. When the week resets the sessions it stopped don't start by themselves.

**InOut has to be told the figure.** Claude Code gives it to your status line script, on Pro, Max and Ultra. Have the script pass what it reads on stdin to `inout usage` as well, which sends InOut the week's percentage and when the week and the five hours reset, and nothing else, prints nothing and uses no tokens. For a script that starts with `input=$(cat)`, that's one more line: `printf '%s' "$input" | inout usage`. Until then the Session block says "InOut can't see your usage yet". InOut hears as a session finishes a reply, so one long turn can go past the budget first.

## Carry on at a time

"Carry on stopped sessions later" in the palette asks when the stopped sessions of the project you're in should start again. Type `18:00` or `6pm` and Enter. When InOut knows when your usage resets it says so beside the cursor, "⏎ when your five hours reset, 18:20", and Enter alone picks that. Before you confirm, it says how many sessions that starts, and that one quiet over an hour is read again in full. What isn't a time is refused beside the field, which stays open. In a narrow window the words are shorter. From the top level it's for every session in every project. A project with its own time is left out of that one.

At that time it starts the sessions that finished up and stopped, for you or for a budget, and those stopped by a failed sign-in or left at a usage limit that has lifted. It types "carry on" into each, as "Carry on stopped sessions" does. One with a question up, something half typed, or that you've started again yourself is left alone. If a limit is just lifting it waits up to four minutes, as Claude Code starts those itself. One at a limit that lifts later is left, and it says so. A notification says how many started.

The Session block says "Carrying on at 18:00". Pick the action again to change it: a new time, `usage` or `off`. `off` in one project, with a time set from the top level, leaves just that project out.

**It doesn't wake your Mac.** If the Mac is asleep or InOut is closed at the time, the sessions start once it's back, one time only, and it says it was late.

It never lifts a budget: a project still stopped by one stays stopped, and it says so. A budget from a week that has ended doesn't count.

Each session it starts reads its whole conversation again, so one holding 100,000 tokens uses about that much to start. Nothing is used while it waits. For the reset times your status line script has to run `inout usage`, as in [A usage budget](#a-usage-budget).

## Waiting for a thing

A session that needs something to happen first runs `inout wait` and ends its turn. InOut watches, and wakes it with one message. It uses no tokens meanwhile, and a restart of InOut doesn't lose it.

| Command | Wakes it when |
| --- | --- |
| `inout wait main offline-mode --for 60m` | the branch, or a commit, is in `main` on this Mac (`--into` names another branch) |
| `inout wait session 3 --for 2h` | that session finishes or stops part way, or the command in that shell ends |
| `inout wait check --says MERGED --unless CLOSED --for 4h -- gh pr view 41 --json state` | the answer has that word. It looks once a minute, and only runs `gh` commands that read |
| `inout wait time 15:00` (or `20m`) | then |

Every wait but a time needs `--for`, so the session is always woken: it happened, the time ran out, or it can't happen any more (the branch was deleted, or the session closed).

The Session block says what it's waiting for and until when. Closing a session that waits, or that another waits for, asks first and says so. "Tell this session to stop waiting" in the palette ends it, and the session is told.

"What sessions are waiting for" in the palette, or a click on that line in the Session block, shows every wait as a tree, with what frees the most sessions at the top. `enter` goes to a session and `x` ends its wait.

## Dev servers

Each project can have a list of the programs it needs running, such as its site. InOut runs each one once, and the project's sessions share it, so three sessions don't start three copies on three ports.

| Command | What it does |
| --- | --- |
| `inout dev` | Lists the project's servers: whether each is up, where, and from which folder and commit |
| `inout dev start web` | Gives the one that's running. If none is, starts it from the checkout you're in and waits up to a minute for it to answer |
| `inout dev restart web` | Stops it, and starts it from the checkout you're in |
| `inout dev stop web` | Stops it |
| `inout dev add web --port 5173 -- npm run dev` | Puts it on the list, once you've said yes. `--folder site` runs it in a folder of the checkout, and `--url` is for a site that isn't at `http://localhost:<port>` |
| `inout dev add web --per-worktree --port 5173 -- npm run dev -- --port {port}` | Puts it on the list as one that each worktree has its own of, so sessions in two worktrees each see their own code. Each gets the first free port of the 20 from 5173 up, in place of `{port}` and in the variable `PORT`. The commands above are then about the worktree you're in |
| `inout dev remove web` | Takes it off the list, when it isn't running |

One server runs one checkout's code, and everything says which. A session in another worktree is told the server isn't running its code, and can move it there with `restart`. When others are using it, InOut asks you before it's stopped, restarted or its tab closed by an agent, and says who is. Whoever has asked for it with `start` or `restart` is using it, you too; looking at the list isn't. Archiving a project closes its servers with the rest of it.

InOut only starts a command you've said yes to, exactly as it was then and in that folder. The question shows both in full. A changed command is asked about again, and so is another folder, such as another worktree, the first time the server runs there, also when you start it yourself. Adding one is always asked about, in your own shell too, as a Makefile or a git hook could be what runs it. Letters that could pass for others are shown as codes, and ones that can't be seen are refused.

A yes isn't to what the files in the folder say: `npm run dev` runs whatever that folder's `package.json` has by then, and a session that can edit the folder can change it. Nor is any of this a wall: it guards against mistakes, and an agent that was talked into something, but an agent with a shell runs as you. InOut keeps your yes in `dev-servers.json`, which nothing protects from a program that runs as you: one that edits the file is believed when InOut next restarts.

It never starts one by itself, also not after a crash or a restart of the computer. If something else has the port, nothing is started, and the answer says which program has it and where it runs. No agent types into a server's tab.

A session that types the command of a server that's running, or opens or types it in a tab, doesn't get a second copy. InOut stops the command before any of it runs and says where the running one is, from which folder and commit, and how to move it to the session's own checkout. A port or a host after the command makes no difference. A session that has to run both at once puts `env INOUT_OWN_COPY=1` before the command. What InOut can't tell is the same server, it lets run: another way of writing the command, a script that starts it, other settings such as `DB_HOST=` or a `.env` file read in first, or a folder it can't work out. It can't see a variable set earlier in the same shell tab. While none is running the command runs as ever, and what you type yourself is never stopped. `stopServerCopies` turns this off. Agents other than Claude don't tell InOut before they run a command, so only what they do in InOut's tabs is seen.

The servers show in the sessions list, under SERVERS: `✓` up, `◌` starting, `✗` stopped by itself or not answering, `○` not running. Each runs in a tab of its own, in the group Servers, which is where its output is. Closing that tab stops it. They carry on while InOut restarts.

On a server's row, enter or a click goes to its tab, `x` stops it and `r` restarts it, or starts one that isn't running. `↻`, `×` and `start` at the end of its second row do the same with the mouse. Stopping always asks you first and says who's using it. Restarting asks when somebody else is using it, or when you haven't said yes to that command in that folder. It runs again from the checkout it ran from.

If InOut loses touch with a server's tab, stopping or restarting it ends the program by its process id. InOut does that only when the program still started when InOut's own did, leads its own group, is still held by that tab, and still runs in the folder it was started in. Otherwise it ends nothing and says why. It can't do it for a server started by an InOut from before this. A session that asks for it always needs your yes.

A session in a project with a server you've said yes to is told their names as it starts, and again after `/clear` or a compact, in at most 60 tokens. With `tokenUse` on `low` it isn't told, and SERVERS says so. One stopped from starting a second copy is told in at most 150 tokens, or 50 on `low`, which leaves out the folder and commit.

The list is `servers.json` in the project's folder. What you've agreed to and what's running are in `dev-servers.json` in the state folder.

## Mouse

Whatever a click would act on lights up under the pointer.

| Action | Result |
| --- | --- |
| Click in an area | Go to it |
| Click a row | Select and open it, as `enter` does. In the sessions list a tab's or a page's opens as the button comes up, and so does the Main harness |
| Wheel | Scroll the area under the pointer, without moving focus, by "Mouse wheel speed" in Settings |
| Drag a session onto a project in the projects list | Move it there |
| Drag a row of the sessions list, or the Main harness, onto the session panel | Put it in a pane beside the tab there: where it will go lights up, and `esc` cancels |
| Drag a pane by its title | Move it to another side of a pane, or onto the sessions list or Projects to take it out of the split |
| Drag the edge between two panes | Resize them as you drag. The edge goes heavy under the pointer, with a handle in its middle, and `esc` puts it back |
| Double-click the edge between two panes | Make those two the same size |
| Click `▯ ▯` at the right of a pane's title | Take it out of the split. Its tab stays open |
| Click `◫` and the name after it in the session's title | Go to its side view |
| Click an answer in a yes/no question | Answer it, as its key does |
| Click a hint on the bottom bar | Do what its key does, without taking focus |

## Improve a prompt while you write it

Type a rough prompt to a Claude, don't press enter, and press `ctrl+b` then `W` ("Improve prompt" in the palette). A float shows your draft beside a full brief written from it: new words are green, words that went are crossed out in your draft, and anything it needs from you is left as a `(Question: which test?)`. It takes about 10 seconds.

- `enter` puts the brief in Claude's box in place of your draft. It isn't sent, so you can fill in the questions first. `ctrl+_` in Claude brings your draft back.
- `esc` keeps your draft as it is, and stops it while it's still being written.
- `y` copies the brief. The arrows and the wheel scroll.

The brief is written by Claude (Sonnet) from your draft, the session's project, repo, branch, summary and last few messages, and your own `~/.claude/CLAUDE.md` for how you like things written. If it names a file, link, ticket or number that's in none of those, the float says which. A command such as `/loop` at the start stays as it is, and so do images and files you name. In a long draft, a pasted log or code is put back from your draft line for line rather than written out again. Check the crossed-out words for anything you want kept.

InOut reads and replaces the draft through Claude's own `ctrl+g` (edit in your editor), so it only works in Claude tabs started with this version. An older one has to be closed and reopened (`ctrl+b` then `x`, then `ctrl+b` then `u`), which carries on its conversation but not what's in its box. Updating the tab isn't enough, as that leaves Claude running. Your own `ctrl+g` opens your usual editor as before. A Claude you started by typing `claude` in a shell isn't covered.

## Two tabs side by side

Two or more open tabs can share the session panel (the part of the window beside the columns, where the open tab shows), side by side or one above the other. Example: a project's main agent (Project harness in the sessions list) on the left and its builder on the right, so you can type to the main agent while you watch the builder work. The tabs shown together are a split, and each one's part of the panel is a pane. They're still ordinary tabs, so taking one out of the split leaves it running.

### The quick keys

Press `ctrl+b`, let go, then the second key:

| Key | What it does |
| --- | --- |
| `ctrl+b` `M` | Puts the project's harness, its main agent, on the left of the session you're in, or on another side if there's no room. Again from that session takes it out |
| `ctrl+b` `-` | Puts the tab you were in before this one beside it, notes, a forum or a board too. You stay where you are |
| `ctrl+b` `%` / `ctrl+b` `"` | Opens a new shell on the right / below, and you type in it |
| `ctrl+b` `+` | Opens a new Claude beside this session, and you type in it |
| `ctrl+b` `;` | Goes to the pane you were in before this one. Again comes back |
| `ctrl+b` `{` / `ctrl+b` `}` | Swaps this pane with the one before / after it |
| `ctrl+b` `=` | Makes the panes even |
| `ctrl+b` `!` | Takes this pane out of the split. Its tab stays open. With two panes that ends the split |

In a split these are one press:

| Key | What it does |
| --- | --- |
| `ctrl+shift+h` / `j` / `k` / `l` | Goes to the pane on the left / below / above / on the right |
| `ctrl+alt+h` / `j` / `k` / `l` | Moves the edge between this pane and the next one left / down / up / right. In the last pane it's the edge before it. Hold it to go on |
| `ctrl+alt+f` | Shows only this pane. Again shows them all |

Example: you're in a builder. `ctrl+b` `M` puts its main agent on the left, `ctrl+shift+h` goes to it, `ctrl+alt+l` makes it wider, and `ctrl+b` `!` takes it out again.

`ctrl+alt` is `ctrl+option` on a Mac. The four that move an edge need a terminal that gives every key its own name, as Warp, iTerm2, Ghostty and kitty can. In others, macOS's Terminal and tmux among them, they go to the program, because some send the same thing for `ctrl+alt+backspace`. There, use `ctrl+b` `Z` to move the edges (see Arranging the panes). To fill the panel in one of those, use `ctrl+b` `F`.

With no split these keys go to the program too. To send one to the program in a split, press `ctrl+b` and then the key.

### Adding any tab and taking one out

With the keyboard, press `ctrl+b` then `s` ("Split with another tab" in the palette):

1. Pick the tab. Every other open tab is listed, main agents, forums, boards and notes too. The notes, forum and board of the project the sessions list is on are there even when they aren't open yet.
2. Choose its side with an arrow, or `h` `j` `k` `l` as in vim. `enter` takes the first side with room, and `esc` cancels.

With the mouse, drag the tab's row from the sessions list onto the panel. The part it will take lights up, and it goes there when you let go. `esc` cancels. Notes, Forum and Board can be dragged whether or not they're open: one that isn't opens straight into the pane. So can the Main harness from Projects, while it's running. A row that can't be a pane, such as Overview, says why. In a split, drag a pane by its title to move it.

You carry on typing where you were. A tab is in one split at a time, so one that's already in another leaves it.

To take a pane out with the mouse, click `▯ ▯ unsplit` at the right end of its title, or drag it by its title onto the sessions list. In a narrow pane only the `▯ ▯` shows, and with the pointer on it, it says "Take out of the split". The tab stays open and what's in it goes on running. With two panes, taking either out ends the split.

With the keyboard, press `ctrl+b` then `!` to take out the pane you're in. For another one, press `ctrl+b` then `s` and pick its "Take out" row at the top, or type its name.

A pane needs 42 columns and 8 rows, so in a small window there may be room on some sides only, or none.

### Moving between panes

One pane has your keys, and only that one gets what you type. It has the blue border. `ctrl+shift+h` / `j` / `k` / `l` go to the pane that way, and from the outermost pane to the area beside it. `ctrl+b` then an arrow does the same, for a terminal that doesn't pass those on. A click in a pane goes there too.

In the sessions list, `◧` marks a tab that's in a split. Going to one shows its whole split, with your keys in that tab. Going to any other tab shows that tab alone, and the split is there when you go back.

### Arranging the panes

With the mouse, drag the edge between two panes to resize them. For one pane above another that's the line along the bottom of the upper one, as the line under it is the lower one's title. What's in them redraws at the new size while you drag, up to 30 times a second. A pane stops at 42 columns by 8 rows. `esc` before you let go puts the edge back, and a double-click on it makes the two panes the same size. The sizes are kept over a restart, as they are with the keys.

The quick keys do most of this. To change several things in a row, press `ctrl+b` then `Z` ("Arrange panes" in the palette) in a split. Until you press `esc` or `enter`, these keys are for the pane you're in and nothing you press reaches a program:

| Key | Action |
| --- | --- |
| `h` / `j` / `k` / `l` | Move the pane's edge left / down / up / right. With one pane beside another, `l` makes the left one wider and `h` the right one. It stops at 42 columns by 8 rows |
| `H` / `J` / `K` / `L` | Swap with the pane that way. You stay in the same tab |
| `z` | Show only this pane, or all of them again. The others go on running |
| `x` | Take this tab out of the split. It stays open |
| `ctrl+shift+h` / `j` / `k` / `l` | Go to the pane that way |
| `esc` / `enter` | Done |

A pane that fills the panel still does when you go to another tab and come back. To see them all again, press `ctrl+alt+f`, or `ctrl+b` then `F`. Going to another pane of its split does it too, with `ctrl+shift+h` / `j` / `k` / `l`, `ctrl+b` `;` or a click in the sessions list, and so does adding one. If the tab that fills the panel closes, you go to another pane of its split and see the rest again. Until then the keys that resize and swap have no other pane to work on. This isn't the same as `ctrl+b` then `z`, which hides the columns and leaves every pane showing.

### While you type in another pane

- **Reading back:** the wheel scrolls the pane under the pointer, and it stays on those lines while its session prints (see Copy mode and scrolling back).
- **Forum posts** wake a session you can see, as long as your keys aren't in it and nothing is half typed there.
- **When a session needs you**, its pane's title turns purple with the same mark as its row. One that stopped on an error turns red and says why. No notice pops up over the panel. A desktop notification comes only if you're in another app, you haven't used InOut for a minute, or something covers the pane.
- **Decisions:** with the decisions plugin, one decisions strip runs under the whole split. It's for the pane with your keys, and its border says which that is.
- **A side view** doesn't show beside its session. The session's title has `◫` and the view's name, and going to it puts it over the whole split until you go back.

### What's kept

A split stays when you close the window, restart InOut or install a new build. Every window shows the same splits, so a change in one shows in the others. Showing only one pane is the exception: it's only for that window, and isn't kept. In a window too small for a split you see only the pane with your keys, and its border says how many are hidden. They come back when there's room.

## Timeline and project changes

Press `ctrl+b` then `Y` for the timeline of the session you're on. For the edits the project's Claude sessions have made, press `ctrl+b` then `V`, or take "Open <project>'s changes" in the palette. Changes has no row in the sessions list. Both views are also in the palette by name.

Changes is a page in the session panel, with the columns and the bottom bar still showing. The timeline is a float, with a track along its bottom to click for an earlier or later event.

In Changes, edits are grouped by session, newest first, with its branch:

- `enter` or a click opens one edit's patch in place, and again folds it.
- The arrows move, and scroll a long patch. With vim keys on, `j`/`k` do too.
- `s` puts the old and new side by side, on a page 90 columns or wider.
- `/` searches by file, session or branch.
- `t` opens the session's timeline and `o` goes to the session.
- `r` reads again and `esc` closes.

The search, the open edit and side by side are kept for each project while the window is up. Next and previous tab (`ctrl+shift+n` and `ctrl+shift+p`) never open Changes, and from it they go to the tab after or before the one it was opened over.

Changes shows successful `Edit`, `MultiEdit` and `Write` calls, a subagent's marked as one, from the local transcripts of the Claude sessions in open tabs. A written file shows only what was written, as what it held before isn't recorded. Under the edits it lists what `git status` has in the project's checkouts that no session recorded, such as files changed by shell commands or other editors. The edits show at once and git's part follows. If git hasn't answered for a checkout in 30 seconds the page says so, and `r` asks again. In a checkout that is your home folder, new files aren't listed, as finding them takes git a minute.

In the timeline, use the arrows to move, Enter for details, `/` to search, `r` to read again and Esc to go back. In an event's details, `←`/`→` (`h`/`l` with vim on) step through the events, and `c` on an edit opens Changes with that edit open.

## Moving around

The palette, copy mode and pop-ups take arrows, `pgup`, `pgdown`, `home`, `end`, Enter and Esc, as well as `ctrl+n` and `ctrl+p` for down and up (in the palette's query `home` and `end` move the cursor instead, and in the links list `ctrl+p` pins). The projects and sessions lists take the arrows (up and down move rows, left and right go to the block beside), `ctrl+n` and `ctrl+p`, `home` and `end` for the first and last row, Enter and Esc. Vim mode is on by default and adds `hjkl`, `gg` and `G` to those lists; to the palette, copy mode and pop-ups it adds `ctrl+u` and `ctrl+d`, `w`, `b`, `0`, `$`, counts like `3j`, `/` with `n` and `N`, and `:` for the palette as a command line. In those lists `1`-`9` jump to that number, so there are no counts. Turn off "Vim keys" in Settings to leave those letters for typing.

The mouse works outside the terminal too: click a project or session in the lists to go there, click a row in the palette or an offer's pop-up to pick it, and the wheel scrolls lists and help (see Mouse).

Search. `/` in the projects or sessions list turns the projects list into a search. What you type is on its first row, with the results under it in four groups:

| Group | What it finds |
| --- | --- |
| PROJECTS | Projects whose name or ticket matches the letters you typed, in order but not necessarily together |
| SESSIONS | Sessions by name, title, key or role, matched the same way |
| FORUM | Forum posts, from every project, with what you typed in the text or in the key of whoever posted it |
| RECORDS | Lines of a session's Claude record (its title, summary, what it's doing now and its plan) with what you typed in them |

Archived projects, and what's in them, aren't searched. The screen follows the highlighted result: it moves to that session as you go down the list, or to the project for a project or a forum post. While you type it waits until you've stopped for a fifth of a second, so it doesn't open every session on the way to the one you want. A session's pop-ups wait until search closes. A group with more results than fit shows the first few and "+ n more", and a click on that shows the rest. The keys in search:

| Key | Action |
| --- | --- |
| `down` / `ctrl+n` / `ctrl+j` | Next result |
| `up` / `ctrl+p` / `ctrl+k` | Previous result |
| `tab` / `shift+tab` | The first result of the next / previous group (going round) |
| `enter` | Go to the highlighted result and close search: into the sessions list for a project, the terminal for a session, the project's forum for a post (a click does the same) |
| `esc` | Close search and put the screen and focus back where they were when you pressed `/`, or the screen where you've gone since (a new shell opened with `ctrl+t`, for example) |

Everything else you type goes into the query, `j` and `k` included. Leaving search any other way, such as a key that moves to another block or a click in one, closes it and keeps you where the highlight had taken you.

The palette (`ctrl+alt+p` or `cmd+k`, or the prefix then `/`) opens as a float over the terminal. Before you type, the sessions you were on last come first (RECENT), then a few things you can do with what's open, each with its key: THIS SESSION has its changes, its timeline, split, rename and close, and on a shell, a project's harness or the top level it has what fits there. Type to search, and it lists matches in five groups: PROJECTS (go into one), SESSIONS of every project (open one), HISTORY (below), ACTIONS, each with its key beside it, and SETTINGS (below). A project's harness and forum are in ACTIONS as "Open <project>'s harness" and "Open <project>'s forum", its board as "Open <project>'s board", its notes as "Open <project>'s notes", its changes as "Open <project>'s changes" and its settings as "Open <project>'s project settings". A project or session shows its state at the right.

| Key | Action |
| --- | --- |
| `down` / `up`, `ctrl+n` / `ctrl+p`, `ctrl+j` / `ctrl+k` | Next / previous row |
| `pgdown` / `pgup` | Half a page down / up |
| `tab` / `shift+tab` | The first row of the next / previous group (going round) |
| `enter` | Go to, open or run the highlighted row |
| `alt+t` | Open tabs only; again for everything |
| `alt+s` | Closed sessions only, newest first when nothing is typed; again for everything |
| `ctrl+s` | Run the first row made from what you typed, when a plugin command has one |
| `esc` | Close the palette |

`home` and `end` move the cursor in the query, not the list. With vim on, `esc` puts the query in normal mode first, and `j`, `k`, `gg`, `G`, `ctrl+u` and `ctrl+d` then move the list; another `esc` closes it. Opened with `:`, the text after an action's name is its argument (`rename my tab`).

SETTINGS comes last, once you've typed three letters or a short whole word such as "ai": each setting with every word you typed in it, with what it is now at the right. "dark", "sound" and "ping" all find one, and so does "colour" or "color". `enter` on one that's on or off, or has a few choices, lists its choices with the one it has marked, and `enter` on another changes it. `esc` goes back to what you typed. Any other setting opens Settings on it, and so does "Ask closing questions automatically", as it uses some of your Claude plan and Settings has room to say how much. The settings of the project you're in are there too. "key", "keyboard" or "shortcut" offers "Change your shortcuts, in Settings" first.

HISTORY finds a session by what you and Claude said in it. Type "CloudFront certificate" and it lists each session with those words in one message, open or closed, with its project, when it was said and the line itself. A word can be in the session's name or project instead ("saas certificate"), and a closed tab is found by its name alone. The words as you typed them come first, then the newest. A pull request's link, or its number (`#51`, `example/shelf#51` or GitLab's `!12`), finds the sessions that have it among their links or on their screen. When none does, a pasted link has InOut read the conversations for it, the latest first and no further than the first that has it. The palette says it's looking, which can take a minute with a lot of them, and stops when you type something else or close it. If none has it, it says so. `enter` goes to the session if it's open. If it's closed, it opens again in its project with its conversation resumed, and so does a conversation its tab has left with `/clear`, in a tab of its own. It covers the Claude conversations that ran in InOut's tabs (not a float's shells once they've closed), for as long as Claude Code keeps their transcripts, and never tool output, but for a pull request's link.

What was said is kept in `search/` in the state folder, which only you can read, with keys, tokens and passwords taken out. The server adds what's new a minute after it starts and each time the palette opens. Reading everything the first time takes a while, and the palette says "still reading old sessions" until it's done. When a transcript goes, its words go too.

Help opens as a float over the terminal. It lists every direct key by group, then the keys after the prefix as the prefix menu has them, then this README, without the parts on installing InOut and the tables of keys. `/` searches it, `n` and `N` go to the next and previous match, and `q`, `?`, `esc`, the key that opened it or a click outside closes it.

### Closed tabs

`ctrl+shift+t` reopens the tab that closed last, and says "No closed tabs" when there is none. The prefix then `H` lists the last 200 to pick from. They're there whether you or Claude closed them, or their program exited. Floats and panels aren't, and nor are the tabs that quitting InOut closes, as those come back on their own.

What comes back:

- **A Claude tab** resumes its conversation, under its name if it had one. So does a project's main agent you left with `/exit`. If that conversation is already open in another tab, the window goes there instead.
- **Any other tab** is a fresh shell in its folder, with nothing run again. It says what last ran in it until something else does (`zsh · ran npm run dev`), as a shell does after a Mac restart. Only the program and up to two plain words are kept, never flags or anything that could be a password, so `mysql -u root -phunter2` is `mysql …`.
- **Where it goes:** after the tab it sat after, or under its parent if that tab has gone too, or else after the tab you're on. The window moves to it.
- **A folder that has gone** since, such as a worktree you removed: InOut says so and asks whether to open the tab in the repo's main folder instead, or in your home folder when it wasn't in a repo. Say no and it stays in the list. A Claude tab resumes its conversation there. `inout tab reopen` and agents aren't asked: it opens there and the reply says which folder. A session whose worktree has gone is different (see below).
- **A session whose git worktree has gone** opens where you say: `y` makes the worktree again on its own branch, `m` opens the session in the repo's main folder, and `n` leaves it. The first is there while the branch is and isn't checked out anywhere else, and not when that could lose something: other files where it was, a conflict you were sorting out, a branch that has moved on since, one git has locked, or a disk that may just not be connected. What was committed comes back with it. If you deleted the folder without `git worktree remove`, so does what was staged, commits on no branch and a rebase that was part way through, as git still has those. Other changes don't. Either way the session is told as it starts, as its conversation can't say. Nothing else opens one: `inout tab reopen` and agents are told it's yours to answer.
- **One that's asleep** when its worktree goes stays asleep. A forum post, a wait that ends or "Carry on" doesn't wake it, because it would be on the main folder's branch without knowing. It's marked as needing you, says why, and asks the same question when you go to it. A post or a wait that came still reaches it once it's open, and "Carry on" says it couldn't, so press it again then. One that was running when your Mac stopped, or that you reload, comes back the same way.

Less common:

- A tab whose program ended while InOut's server wasn't running is in the list from the next start, in the order they had, and a toast says how many there were.
- A Claude whose resume stops straight away as InOut starts goes in the list too. InOut tries it once more the next time it starts, and if that stops as well, takes it off (`inout tab closed --all` still has it).
- From a tab's shell, `inout tab closed` lists them with their numbers, when each closed and why (closed from the window, `close_tab` and by which tab, its project archived, its program's exit status, or how its Claude ended). `inout tab reopen [n]` reopens one.

The list is kept in `closed.json`, so it survives a restart.

Every tab the sessions list has is also in a longer record, `tab-record.jsonl`: a line when it opens, when its name, project, role, key, parent, Claude session or folder changes, and when it closes, with the reason. The conversations a tab was in before its last one are kept too. A closed tab stays in it for at least 90 days, including those quitting InOut closed. `inout tab closed --all` lists them each with its id, and `inout tab reopen <id>` brings one back. InOut also copies `tabs.json` into `tabs-copies/` at each start, before it changes anything, and once a day, and keeps 14 days of them.

A Claude tab's name, once you or Claude have given it one, is passed to Claude as its session name (`--name`), so other Claude sessions see it under that name. Renaming a tab while Claude runs doesn't change the running session; the new name applies the next time that tab's Claude starts (a reload or a restore).

## The project float and the global float

There are two floats, the same box with different tabs in it. The project float (`ctrl+\`) has the project you're in, in the sessions list's order: its repo's main agent and board, its harness, notes and forum, then its shells. In a project with no repo the board comes after the forum. The global float (`ctrl+|`) has the main harness, Notifications, Decisions (with the decisions plugin), Weekly suggestions and Settings, then the shells that belong to no project. The same key closes its float, and the other one's key swaps to it. The prefix then `\` and the prefix then `|` do the same two things. A click outside closes a float too. The window shows on every side of it.

The float's top edge names both, `Global │ InOut`, with the one that's open in the accent colour and its tab after it. Click the other to swap to it, or `×` at the right to close. One with something that needs you has a count (`Global ●1`). At the top level and in an archived project there's only Global.

The tabs are down the left, with their numbers and keys. Next and previous tab (`ctrl+shift+n` and `ctrl+shift+p`) move through them, the prefix then a number goes to one, and so does a click. In a narrow window that column has only the marks and numbers. Each float opens on the tab it was last on, until you close the window. The exception is Settings: the global float only opens there when you ask for it. With the project float open, the keys for the project's harness, notes, forum and board change its tab. They're the same tabs the main area shows, so a card or note you've half typed is there in both.

New shell (`ctrl+t`, or `+ New shell` under the tabs) opens a shell in the float, and the prefix then `x` closes the one showing, asking first when something runs in it. The tabs above the shells can't be closed from here. A shell belongs to the float, not to a session, so it keeps running with the float closed, when sessions close, and after a restart. Archiving a project closes its shells, and says which have something running before it does. A note left open in nvim by an InOut from before notes were the project's shows beside the shells as `Notes (old)`. It closes with the session it was opened from.

What `esc` does depends on the tab:

- **A harness or a shell:** it goes to the program, however often you press it. The key that opened the float, `×` or a click outside closes it.
- **Notes:** it closes the float, and what you've typed is saved.
- **The forum and board:** it first leaves what you're typing, or the post or card you have open. With nothing to leave, it closes the float.
- **Settings:** see Settings and state.

A plugin's panel or space opens in the same box with its own title and no tabs, and a pop-up at the size it asks for. Opened over one of the two floats, it goes back to that float when it closes.

The board is the repo's, whichever of its projects you open it from: To do, In progress and Done across the top, and a lane for each project under them. The repo's home project is first, then the ones whose cards changed last (they hold still while you're working on them), and the cursor starts in the lane of the project you opened it from. A repo has one board tab, which goes to the project you open it from. A project that's in no repo has a board of its own.

The arrows go through the cards and the lanes' headings (or `j`/`k` with vim on), and left and right (or `h`/`l`) change column in the same lane. The keys:

- `a` or `n` adds a card. On a lane's heading it goes to that project.
- `enter` on a heading folds the lane, as `z` does anywhere in it.
- `shift` with left or right (or `H`/`L`) moves a card between columns.
- `m` moves it to another project, picked from a list with enter or its number. It gets that project's next id and says what it was called ("was inout/b5"). Dragging a card moves it either way.
- `s` sends a card to its own project's main agent.
- `D` shows all of a long Done, which otherwise shows the newest and how many more there are.
- `v` shows archived projects that still have unfinished cards.
- `/` searches every lane, folded or not.

Enter or a click opens a card over the board: its title, its column, who's on it, where it came from and all its notes. The arrows left and right (or `h`/`l`) open the one before and after it in the column, a click on another column moves it there, and `esc` or `esc ×` goes back to where you were. `H`/`L`, `m`, `s`, `t` (put yourself on it, or take yourself off), `e` and `d` (delete, which asks) all work on the open card too.

`e` edits a card, and `a` adds one: the title, and the notes under it. Enter in the title saves, and in the notes starts a new line. `tab` goes between them, `ctrl+s` or `ctrl+enter` saves from either, and `esc` saves an edit and goes back. What you type is never lost. A new card you leave with `esc` is a draft, shown under the board, and `a` goes on with it. An edit cut off by a restart is kept too: its card has `✎`, and `e` goes on with it. If an agent adds to the notes meanwhile, both are kept. If it wrote them again, its version is put under yours for you to choose. Only `ctrl+c` throws away what you've typed, and it asks first.

On the board `≡` is a card with notes. On a card in progress, `◌` before the name is an agent working now, and `●` one that needs you.

### Pins

To keep some text from a tab where you can find it again, select it in copy mode and press `p` (or `pp` for the line, `piw` for a word, `pip` for a paragraph), the way `y` copies it. A mouse drag still copies, and the bottom bar then says how to pin it: the pins list starts with a row that does, and the palette has "Pin copied text", until something else is copied. You can't pin from a shell in a float, as it belongs to no tab. A pin is at most 1 MB.

The prefix then `P` (or "Pins" in the palette) opens the tab's pins in a pop-up at the top of the terminal: newest first, each with its time, its first line and how many more lines it has. The arrows (or `j`/`k` with vim on) move, `enter` or a click opens it, `d` deletes it (no question), and `esc` or the prefix then `P` again closes. A pin opens in the float of its tab's project (the global float for a tab in none), under the shells, as a tab named 📌 and its first words, running the `view` program on the pin's text, so you can read it whole and copy from it; opening it again goes to that tab. Closing it doesn't ask, since it only shows the pin, which stays in the list. Pins are kept with the tab across restarts and go when the tab closes.

A session can use its own tab's pins too, so you can say "pin that plan to this session". The harness and main agents can use any tab's. When a session opens a pin, it's added to the float without bringing it up. The last 20 that sessions removed can be put back, until InOut restarts.

## Copy mode and scrolling back

The wheel scrolls back through a tab's history. Copy mode freezes the view and moves a cursor through it.

In a split, the wheel scrolls the pane under the pointer, and each stays where you left it while the others print or you type in them. Going to another pane ends copy mode and leaves the first on the lines you were reading. Changing a pane's size takes it back to its live screen, and so does opening the decisions strip under it.

| Key (vim on) | Action |
| --- | --- |
| `hjkl`, `w`, `b`, `e`, `{`, `}`, `H`, `M`, `L` | Move |
| `f`, `F`, `t`, `T` then a character | Find on the line |
| `v`, `V`, `ctrl+v` | Select characters, lines, a block |
| `shift+arrows` | Select |
| `y` | Copy the selection (`yy` line, `y$` to line end, `yiw` word, `yip` paragraph) |
| `p` | Pin the selection to the tab (`pp` line, `p$` to line end, `piw` word, `pip` paragraph) |
| `Y` | Add the selection to the tab's notes |
| `o` | Swap the cursor to the other end of the selection |
| `/`, `n`, `N` | Search |
| `q` | Leave |

With vim off, arrows move, `shift+arrows` select, Enter copies, `p` pins, `/` searches and Esc leaves. Copying joins wrapped lines.

In a Claude tab, `[` and `]` go to the previous and next of your own messages, in copy mode and while scrolled back, with vim on or off.

Relative line numbers show beside the terminal only (numbering the shell's lines), in copy mode and when scrolled back, with `›` on the lines where your messages to Claude start. "Line numbers beside a session" in Settings shows them always or never.

InOut turns on mouse reporting, so to select text with Warp's own drag-select hold a modifier key. A plain drag inside InOut selects in copy mode instead. A program that tracks the mouse itself (vim with `mouse=a`, say) gets plain clicks and drags, so hold `shift` to select over one. One that asks for every mouse move also gets the pointer's with no button held, with the keys there or not, and one move past its last column and row when the pointer leaves it.

### Taking something by its letter

The prefix then `h` puts a letter on every link, file, branch, commit and command on screen that InOut recognises. The letters are on the frame at the left, on the row each thing is on, and each thing is lit in the colour of its letter. The rest is dimmed, and nothing moves.

| Key | Action |
| --- | --- |
| a letter | Copy it |
| its capital | Type it into this session, without pressing Enter |
| `+`, then a letter | [Save it as a command](#saved-commands) with a name. `+` again goes back to copying |
| `esc` or `q` | Leave |

The lowest things get the first letters. There are 25, so on a busy screen only the lowest 25 things have one, and the bar says how many there were. It goes by the text alone: a file that isn't there gets a letter too, and one cut short with `…` doesn't. A command takes its whole line, so a file inside one has no letter of its own. To open a link instead, use the links list (the prefix then `l`).

### Rewinding the screen

Scrolling back has what scrolled off the top, but not what was drawn over, and Claude draws over its screen all the time. The prefix then `]`, or "See what this tab showed earlier" in the palette, freezes the tab and steps back through what its screen showed in the last ten minutes. The bar says when each one is from ("40 s ago, 14:03:22").

| Key | Action |
| --- | --- |
| `left` / `right`, or the wheel | A screen back or forward |
| `up` / `down` | 10 seconds back or forward |
| `pgup` / `pgdn` | A minute back or forward |
| `home` / `end` | The earliest kept, the newest |
| Enter | Copy mode's cursor, on the screen shown. A mouse drag copies from it too |
| `esc` | Back to now, or from copy mode's cursor back to stepping |

Nothing you press goes to the program meanwhile, and it carries on. If something else ends it, such as the window changing size, typing pauses first. The prefix goes back to now, so the letters (the prefix then `h`) are for the live screen. A screen that was there for less than a twentieth of a second may not be kept.

Only `esc` goes back to now, and no letter does, so typing at a past screen by mistake doesn't send the rest of the word to the program. Copying goes back to now too, and then typing pauses for a moment, as the next Enter may still have been for the past screen: what you type or paste in the first second goes nowhere, and the bar says so.

A few things to know about leaving:

- `esc` again within 750 ms of the last one is ignored, as it's probably held down or pressed twice. To send the program an `esc`, wait a moment first. That goes for another session you click straight after too.
- If the window stalls for 750 ms while you hold `esc` down, one repeat of it can still reach the program.
- The prefix goes back to now at once. If what you press after it leaves you at the same session or the strip under it, typing pauses for a second, as you may think the past screen is still up. So going into the strip this way and answering straight away loses the first keys.
- The prefix pressed twice goes back to now and sends the prefix to the program, as it does at any other time. Typing pauses after that too, so in tmux, say, wait a second before the next key.

How far back it goes depends on how much was drawn:

| | Goes back |
| --- | --- |
| A quiet tab | Ten minutes |
| One Claude at work | About nine and a half minutes |
| 50 tabs all at work at once | Nearly eight minutes, as they share the room |
| A program that changes every row many times a second | Half a minute or so |

At the earliest screen the bar says how long ago it was, and "the end: earlier ones have gone" when there were others before it.

Past screens can have passwords and tokens on them, so they are only ever in memory: never in a file, a record or a log unless you copy or pin something from one, and agents can't read them. Each goes about ten minutes after it was last there. They take up to 4 MB a tab and 100 MB in all, with the oldest let go first. They also go when you run `clear` or `reset` on its own in a zsh that InOut started, when the tab closes, when its program ends, when you update the tab to the newest InOut and when InOut restarts. Clearing the screen another way (`ctrl+l`, `clear && something`, an alias of your own, over SSH or in another shell) leaves them for their ten minutes. So after clearing a password away, rewind to check it has gone. A window that's showing a past screen when `clear` runs in another window keeps that one up until you step or leave. If the computer's clock is put back by more than a few seconds, they all go.

## What a shell ran

A shell's row in the sessions list shows the last command in it, at the left, and at the right how it went:

| At the right | Means |
| --- | --- |
| `◌3m` | Still running, and for how long |
| `✓ 4s` | It worked, and how long it took. Under a second has no time |
| `✗ exit 1 3m` | It failed, with its exit code and how long it took |

It stays until the next command starts, and the Session block says the same (`✗ npm test · exit 1 after 3m`). A tab you've named keeps its name. Only the program and up to two plain words show or are kept, never flags or anything that could be a password: `mysql -u root -phunter2` is `mysql …`. A name zsh doesn't know isn't shown at all, in case it's a password typed at the wrong moment.

It works in zsh, in shells InOut starts. InOut starts zsh with a few lines of its own that mark where each command starts and ends, then your own files are read as usual, and none of them are changed. Any other shell, one over SSH, one after `exec zsh`, and one that was open before InOut had this just say `zsh` or `bash`, as they always have. To go without it, put `precmd_functions=(${precmd_functions:#_inout_ready})` at the end of your `.zshrc`.

## Saved commands

Each project can keep a short list of commands worth using again, with the parts that change as blanks:

```
npm run publish -- --episode {number} --at {time}
```

**Using one.** Open the palette (`ctrl+alt+p`) and type part of its name. The commands of the project you're in are under COMMANDS IN and its name. `enter` opens the command with a box for each blank, and it fills in as you type.

| Key | Action |
| --- | --- |
| `enter` | Types the command in a new shell, or goes to a blank that's still empty |
| `option+c` | Copies the command as it shows. A blank you haven't filled stays as `{time}` |
| `tab` | The next blank |
| `option+e` | Changes its name or the command, or removes it |
| `option+z` | Puts it back as it was, when a session has changed it |

`option+c` on its row in the palette copies the command as it was saved. When the row hasn't room for all of it, it opens instead, so you can read what you copy.

InOut never enters it: you read it at the shell's prompt and press `enter` there. The shell opens in the folder the form names. That's the folder of the session you're on, or the project's repo. Keys pressed while it opens are left out, and once the command is typed, keys do nothing there until it's been on your screen for half a second, and it's two seconds since your last `enter`, as that one may still be held down. That's so in each window you open on that shell, until you've entered the command in one of them. `ctrl+c` always works. A command with something a shell could take another way, such as a `!`, or a character that isn't on a plain keyboard, isn't typed, and the form says which. You can still copy it. If the shell isn't ready in time, the bottom bar says so, and the form still has what you filled in when you next open it. That's always so in macOS's own bash, which doesn't say when it's ready.

**Saving one.** Press the prefix then `h`, then `+`, then the letter of a command on screen. Give it a name, and put a word in curly brackets wherever a part changes, such as `{number}`. "Save a command to use again" in the palette opens the same form with nothing in it. The same blank twice is asked for once. `${HOME}`, `{a,b}` and `{{name}}` aren't blanks. `{print}` is one, so for awk or jq write `{ print }`, with spaces.

**Agents have the same list.** Ask one to "save that command" and it uses `inout commands save`. What an agent saves or changes says "not used yet" until you've had it typed, copied it from its form or changed the command yourself. A new name alone doesn't count. When one changes a command you had, the form shows both, and `option+z` still puts yours back after you've tried the new one. If a session changes it again after that, it's the one you last used that's kept. Agents can't remove any. A command that didn't come through InOut, as `commands.json` was edited by a program or by hand, says "not used yet" too.

**How it last went.** A row says "worked 3 days ago", or is grey and says "failed yesterday". InOut knows this only for zsh, and only from the shell it typed the command in.

The list is `commands.json` in the project's folder, not in your repo: 50 commands at most, 500 characters each. What you've used of it is in `commands-known/` in the state folder. What you fill in isn't kept with it. (As for any command you run, the shell keeps its history, and InOut keeps the first words of the last one for the shell's row.) A command that looks like it has a password or key in it is refused, so put a blank there.

## Claude in a tab

A Claude tab is one opened with the prefix then `c`, or a tab where you start `claude` from its shell. Claude Code's hooks tell InOut what Claude is doing (`inout setup` sets them up), and its row in the sessions list shows it at the right:

| At the right | Means |
| --- | --- |
| `●` | Claude needs you: a permission prompt or a question. It shows as soon as the prompt does and goes once it's answered. A Claude Code too old to say so itself shows about six seconds after the prompt, and typing in its tab sets it back to working. One that [asked in its reply](#a-question-in-a-reply) waits for your answer there |
| `◌4m` | Working, and for how long |
| `✗` | Stopped part way through: a request failed or it reached a usage limit. The Session block says which (`✗ stopped: usage limit until 9pm`) |
| `‖` | Paused: you stopped it with `esc` |
| `◷38m` | Its turn is over and it's waiting for something, which InOut wakes it for (see [Waiting for a thing](#waiting-for-a-thing)) |
| `✓` | Finished its turn |
| `✦` | It flagged itself for you (see below) |
| `◆` | It's waiting for you to answer a decision |

Other marks: `↻` before a name is a tab on an older build of InOut, `✎` is a session with a note of its own, `◧` is a tab in a split, and `◫` in a session's title is a side view that isn't showing.

`≈2` at the right means this session and the one numbered 2 both have unmerged changes in the same place: the same function in a Go file, or lines within 3 of each other in any file. It's only `≈` when the other is in another project. The first of the two to edit there is told by InOut as it does, once for each file, and its edit goes ahead. While [token use](#settings-and-state) is low neither is told, and the Session block says so. Only Claude sessions open in InOut, each in its own worktree of the same repo, are compared. The mark goes once one is merged into the repo's main branch, or closed.

Before the state, a session with a git worktree of its own has a dim word for how far its work has got, when there's room beside its whole name:

| Word | Means |
| --- | --- |
| `plan` | No file has changed for this piece of work, or only `.md` files |
| `build` | A file has changed since its last tests, or no test run has been seen |
| `test` | Tests ran on exactly these files, and some fail or not everything is committed |
| `passed` | The tests it ran passed on exactly what's committed. It may have run only a few: the Session block says how many |
| `batch` | Everything is committed and in a batch (`batch-6`) |
| `in` | Everything is committed and in main |

InOut works it out from git and from `scripts/test` in repos that have it, so it uses none of your plan. An edit after the tests takes it back to `build`. A main agent, a reviewer or planner, a session in the repo's main folder and two sessions sharing a worktree have no word. A squash merge isn't seen. Changes made outside the session can take a minute to show.

**Grouped by stage.** "Group sessions by stage" in the palette lists each project's sessions under those words instead of by parent: PLANNING, BUILDING, TESTING, PASSED, IN A BATCH and IN MAIN, then OTHER SESSIONS for shells and the rest that have none. A session moves by itself as its work gets on, and back again when it's edited after its tests. It's off until you turn it on, for every project at once, and "Stop grouping sessions by stage" turns it off. A session keeps the number it has in the list by parent, so numbers aren't in order from top to bottom.

```
 SESSIONS 5             +new
 PLANNING 1
 5 Offline mode          ◌2m
 BUILDING 2
 1 Login page           ◌14m
 3 Fix the map           ◌8m
 TESTING 1
 4 Photo upload         ◌31m
 PASSED 1
 2 Import recipes       ◌52m
```

A row never moves to another heading while you're using the list: not while it or the Session block has the keys, not while a mouse button is down on it or you're part way through the prefix, and not for 3 seconds after a key, a click, the wheel or the pointer moving there. A session whose stage changes meanwhile says its new one on its row, such as `build` on a row still under PASSED, and moves within seconds of you being done. Just after InOut's server restarts, rows say `no stage` and stay put while the stages are worked out again, for up to 30 seconds. A new session waits at the bottom. Going to another project and back lists everything where it belongs now. A folded heading says how many under it need you (`●1`), and how many are waiting to move (`1 moving`). Moving a session up or down does nothing while they're grouped.

The context Claude has used shows after it (`38%`). The figure comes from the session's transcript, against the model's context window ("How much a model can hold" in Settings).

The Session block says more about the open session, or about a harness while its row is highlighted:

- its state in words, with the tool it's running (`◌ working 2m · Edit text.go`)
- how far its work has got and why (`Building: 3 files not committed, changed since its last tests`)
- which session has unmerged changes in the same place, with the file and function (`≈ Same function as 2 Photo upload`)
- what it's for, and what it's doing now or the question it's asking
- how far through its plan it is, with the steps themselves (cut to the ones round the current step when the column is short)
- the notes Claude has left, and how full its context is
- once it has finished, what's known of the tests that failed in its last run of `scripts/test` (`Tests at 14:02: TestSaveDraft failed, and passes without its change`)

It's the same height for every session, so the rows above it stay put, and grows to show more while it has the keys. A flag's text stays in it after you open the session, until you type there. Its links and branch are in Claude's record.

Send a message with 3 to 20 separate things in it (numbered, or a line each starting with `-`) and the block keeps them as a list: "You said 5 things · 1 no answer · 4 done", then the ones not settled. The session is asked to answer each by its number, and InOut reads the answers from its reply. A point is only done when the reply says "done" or "answered" by its number, so one answered in other words shows as no answer. `p` on the block, or a click on the line, opens them in full with what the session said of each: `m` shows your whole message, `x` dismisses a point and `X` all of that message's. `?1` on the session's row means it finished with one of them unanswered, and goes with your next message. Points not settled stay until they are or you dismiss them. Messages with no list, or with more than 20 things, and what agents type aren't tracked. While token use is low the session isn't asked, so a point it doesn't happen to answer by number shows as "not matched". Asking takes about 90 tokens when your message has its own numbers. Without them the session is given some, which takes about 125 for 3 points and 340 for 20.

After going to what needs you, the bottom bar offers the way back to where you started (the prefix then `G`, or click it), and a click on `● n waiting` goes to the next one. The `+new` at the right of the SESSIONS heading opens a new shell when clicked; a click elsewhere on the heading folds the list. Purple always means you, and it climbs: a session that needs you marks its project's row purple too, and its repo's heading while the repo is folded.

Only the Claude started in the tab changes its state. A `claude -p` or subagent that Claude runs is left out.

When Claude's sign-in expires every session stops, each at its next request. InOut says so once for all of them: a toast, one notification half a minute after the first ("Signed out: 6 sessions stopped so far. Type /login in one, then "Carry on stopped sessions" in the palette") and one row in Notifications, which opens the first that stopped. Type `/login` in any one session, then pick "Carry on stopped sessions" in the palette, or ask a session that's working to do it and press `y` when InOut asks. It types "carry on" into every session that stopped for this, in every project, main agents included, and says how many. One where something is half typed, or that isn't at its prompt box, is left alone and named, with its project when another session has the same name. The palette only has it while there are some.

A usage limit is said once too, with when it lifts: "Usage limit until 6:30pm: 8 sessions stopped so far. They should carry on by themselves then". Claude Code starts them again itself, usually within two minutes. It doesn't for one that was restarted while it waited. Any still stopped three minutes after the limit lifts are said as that in Notifications, and "Carry on stopped sessions" starts them.

When Claude is actually stuck on you (a question it needs answered, something held for your OK, something only you can do, a failure it can't fix) it runs `inout look "<what it is>"` and the session turns purple with a `✦`, and a toast shows that line. Going to the session shows the line in a toast at the top right for 6 s, and nothing calls out about it after that. It goes on counting as needing you, with its `✦`, until you answer, it's settled or you [dismiss its card](#a-session-stuck-on-you). If you're already on it, you just get the toast. A session clears its own flag with `inout look --clear` once it's settled some other way, and a main agent can clear one on any session. Claude is told not to flag progress updates, status reports or work still running in the background.

When Claude wants to show you a file (a plan to approve, say) it runs `inout offer <file>` rather than opening it itself. On the tab you get a pop-up over the dimmed screen with `v` View, `e` Edit, `y` Copy full path and `n` Don't open (Esc is `n`). Keys do nothing for its first 0.4 s, and one that another follows within just over half a second picks nothing, so you can't pick something while typing. A plugin's pop-up is the same. View and Edit open the file in a new tab after this one, with the `view` and `edit` settings. An offer from a session you're not on waits until you go there.

When another session needs you, flags itself or finishes, a toast shows at the top right of the terminal for 4 s: a purple edge, the session's name with what happened, and the message under it. It doesn't dim anything or take keys. A click on it goes there. Plugins' toasts look the same, titled with the plugin's name. `ctrl+shift+g` (or the prefix then `g`) goes to the toast's session while one shows, otherwise round the sessions that need you, longest wait first, other than the one you're on. A Claude waiting in a float's shell is one of them, and opens in that float. The Everything block lists them all, longest waiting first. Opening InOut goes straight to the session that's been waiting longest, or to the main harness when none is.

When an agent opens a session, a tab or a project, the bottom bar says "just opened Photo prototype" for a minute, or until you've been there. With nothing waiting on you, `ctrl+shift+g` (or the prefix then `g`) goes there, and the prefix then `G` comes back. When agents have opened several, it says how many ("just opened 6 sessions in Recipe app") and the key lists them to pick from, newest first. While something needs you the key goes there instead, and the line has no key, but a click on it still works. The palette has it as its first row too, one up from where the highlight starts. Tabs you open yourself aren't in it.

**Focus mode** keeps the window to one project. "Focus on this project, hide others" in the palette turns it on for the project you're in: the other projects' rows and counts go, and so do their toasts, their entries in Notifications and their desktop notifications. Their sessions carry on working, and one that stops with an error is held back too. The project's own sessions show and ask as ever. While it's on the bottom bar says "Focus mode: Recipe app", with how many sessions elsewhere need you. A project its budget has stopped counts as one of them: "2 need you elsewhere (1 budget stop)". "Leave focus mode, show every project" in the palette, or a click on that, turns it off and lists the sessions in other projects that asked for you meanwhile: those still waiting, with for how long, then a session of each project its budget stopped, then those that no longer wait. One that has closed since is only in Notifications. Enter on one goes there. A new window opens in the focused project, and InOut never moves the window by itself onto a session elsewhere that's waiting for you, as arriving there would put its flag out. The palette, Find and Overview still have every project, as you open those to look for something. You can also ask any session to turn it on or off. It's for every window, and lasts until you leave it or InOut's server restarts. A failed sign-in or a usage limit still says so, as it stops this project too.

**A good moment to get up.** When sessions are working and nothing has needed you for 25 minutes, a grey line in the empty part of the bottom bar says "Nothing has needed you for 25 minutes. A good moment to get up". Needing you is a question, a flag, a decision still open, a session that stopped on an error, a budget reached, or your own last message not answered yet, in any project. It comes at most once an hour, once you've pressed nothing for 3 minutes. It goes at your next key or click, when something needs you, or after 5 minutes. If you've pressed nothing for 10 minutes it takes you to have been away, and doesn't come in the first half hour you're back. Where it doesn't fit beside the keys along the bottom, as in an 80 column window, only the key that lists the others stays until it goes. Where the bar is still too full it isn't there. It doesn't say how long you have, as InOut can't tell that well enough, and it makes no sound: [desktop notifications](#notifications) tell you when a session needs you. A click on it stops it until 4 the next morning, and so does "Stop saying when to get up today" in the palette. `goodMoments` in Settings turns it off for good. It uses no tokens.

To go back to one you missed, press the prefix then `N`, or take "Notifications" in the palette, or click the 🔔 button along the top. It opens the global float on its Notifications tab: today's notifications in two groups, NEEDS YOU and SINCE YOU LOOKED. A row has a symbol for what happened, the session and its project, what it said, and when. Forum posts are folded into one row for each forum.

The arrows move, `enter` or a click goes to the row's session, and `esc` or the prefix then `N` again closes the float. `ctrl+shift+g` while it shows goes to the top unread one that needs you. A session that has closed says so.

An entry counts as read once you've been to its session, and the 🔔 button counts the unread ones. With the buttons along the top off, or in a window under 28 rows, a 🔔 row shows in the Everything block instead when something is new.

With the decisions plugin installed, the global float has a Decisions tab after Notifications: the ◆ row in the Everything block and the prefix then `D` open it, and `D` does from the decisions strip that `ctrl+shift+d` opens. It's where you read and answer what your sessions have asked, and its row says how many are waiting. An answer you've half typed is still there when you come back. An older decisions plugin opens screens of its own on the same keys.

The prefix then `I` (or "Weekly suggestions" in the palette) opens the global float on what the latest weekly run suggests changing in your instruction files (CLAUDE.md, skills, memory, roles and settings): a short summary, then a diff. The up and down arrows move between changes, and with shift between files (with vim keys on, `j` and `k`, and `J` and `K`, do too). `a` accepts a change and `r` rejects it, `A` and `R` do the rest of the file, and `E` accepts everything left except changes that can run something on your machine: either settings file, a skill's scripts, and a skill's hooks or allowed tools. When the session brings back something on lines where you rejected a change before, it says so, and only `a` accepts it. These only mark: `enter` then `y` writes the accepted ones to your files as one commit. `s` goes to the session that made the changes, which knows the one you were on, and `ctrl+|` comes back. While the weekly run is off, the tab and the notice when a run finishes say so, and `M` in the tab turns it on once you've said yes.

The prefix then `H` (or "Closed tabs" in the palette) lists the tabs that closed lately in a pop-up at the top of the terminal, newest first: when each closed (the time today, "yesterday", else the day and month), its emoji and name, and its folder. The arrows (or `j`/`k` with vim on) move, `enter` or a click reopens that tab and closes the list, and `esc`, the prefix then `H` again, or a click outside closes it. With none it says "No closed tabs". See Closed tabs under Moving around for what comes back.

The prefix then `l` (or "Links" in the palette) lists every link that has appeared in the tab you're on, in the same kind of pop-up, newest first: web links, pull requests (GitHub, GitHub Enterprise and GitLab, on any host), claude.ai artifacts, and files that exist.

- **Where they come from:** the tab's scrollback, and in a Claude tab Claude's transcript too, so a pull request URL that only showed in a collapsed tool result is there. File paths come from the scrollback (in a shell, files in grep output count if they exist) and, in a Claude tab, from what you or Claude wrote in the transcript, not from its tool results.
- **Opening one:** `enter` or a click opens a web link in the browser, and a file in your editor (the `edit` setting, else `$EDITOR`, else `vi`) at its line if the editor takes one, in a `File` float over the terminal. `enter` on the file already open there just shows it, and another file replaces it.

Typing searches the list as you go, on the text each row shows (a pull request shows as `o/r #41`), ignoring case, and backspace widens it again. `tab` and `shift+tab` switch between All, URLs (web links, pull requests and artifacts) and Files, shown in the box's bottom edge. Esc clears what you've typed, and a second Esc closes the list. Since letters type, the arrows move (and `ctrl+n` down), even with vim on.

`ctrl+p` on the highlighted link, or clicking the 📌 at the right of its row, pins it to the top of the list in the accent colour, and the same again unpins it. Pins survive restarts and stay after the link has scrolled away. In a Claude tab they belong to the Claude session, otherwise to the tab. A pin made in a tab before Claude started there belongs to the tab, so once Claude runs the list shows the session's pins instead and that pin can seem to vanish until Claude leaves. Claude's record keeps its own links section of tickets and pull requests, as before.

When no window is on the tab, or InOut is behind another app, a session that needs you, finishes or stops unexpectedly also sends a notification to the Mac (or the Linux desktop), whether or not InOut is open. Its title has the session's project. One that needs you has asked something, flagged its tab, or is held up on a decision. A question box or a permission prompt always sends one. A flag, a decision and a question in a reply within ten seconds of each other send one between them, and finishing just after either doesn't add another. A second decision while the first is still open doesn't either. A Claude tab that closes with its Claude sends one even with a window on it. `notifications` says which of these you get, with what sound, when it's quiet and whether clicking one goes to its session, and "Desktop notifications" off in Settings stops them, except for a project with its own set to on.

In Claude's prompt box, use Claude Code's own vim mode (its `editorMode` setting set to `"vim"`, which `/vim` turns on and off). InOut passes the keys straight through and draws no editor over it.

InOut runs alongside the floatterm, the floating terminal in nvim that InOut replaces. `inout hook` sits beside the floatterm's hook in Claude Code's settings and each ignores the other's tabs. Inside an InOut tab the floatterm's `floatterm-look`, `-offer`, `-tab`, `-goto` and `-notes-path` hand over to `inout`, so the floatterm skill keeps working.

A session InOut started can also stop at a question before it does anything, such as whether you trust the repo, or to sign in. It needs you too, within about 10 seconds, and its row says what it asks. InOut never answers it. A `claude` you typed in a shell yourself isn't marked until it has started.

### A session stuck on you

When a session that works by itself can't go on without you, a card says so at the top left of the window, over whatever is there: which session, what it's working on and what it's stuck on. It stays until you answer, dismiss it or it's settled some other way, and it's still there after InOut restarts. It never takes the keyboard. If you're typing on a line it would cover, it goes to the bottom left. It's never over the palette, a tour, the two sliders or a session's loose ends: with no corner clear of them it waits until they've closed. Nor is it over Catch me up or the overview for a session they list as needing you: its row says what the card would have, as far as it fits. The corner still says when a session gets stuck while you're there. A corner message with the same flag or decision isn't shown as well, nor one for a question the session ends that reply with, or for it finishing then.

A session brings one when it flags its tab, or when a decision that blocks it waits for you. A finished turn, a permission question, a question in a reply or a decision it's carrying on without doesn't. Nor does the session you're looking at. One you prompted yourself in the last 5 minutes has its card after that, if it's still stuck.

`ctrl+shift+g` goes to the session, and to the decision if that's what it is. The prefix then `j` gives the card the keys: `g` goes there, `x` dismisses it, `n` and `p` step through several, and `esc` gives the keys back. With the mouse, click the card to go, `×` to dismiss it, or `+2 more ›` for the next. Dismissing answers nothing. A flag stops counting as needing you, once you've been to the session, and the same question in the same words brings no second card. A decision goes on waiting in the decisions pane, and its session with it. Your next message to the session answers what it flagged, and so does picking an answer in its question box, or pressing Enter in the tab of an agent that isn't Claude or of a shell. With no card to dismiss, on `"notification"`, a flag counts until you do one of those or the session clears it. A command like `/model` doesn't. Set `whenStuck` to `"notification"` for no cards, or to `"box"` for a popup box.

### How much a session decides

An agent's session has a row in the Session block that says how much it decides without you, and how it tells you when it's stuck: `Decides: the easy ones · Tells you: card`. Click it, press `d` in the block, or choose "How much this session decides" in the palette for two sliders. A project's settings have them too, for every session in it.

| What it decides without you | What that means |
| --- | --- |
| Nothing | It asks you everything |
| The easy ones | It settles what's easy to undo, such as a file's name |
| All but what's hard to undo | It asks only about things like deleting old data |
| Everything it can | It settles anything that stays on this computer. It still asks before a push, a pull request, a deploy or a message to somebody |

| When it's stuck on you | What that means |
| --- | --- |
| Notification | Its row turns purple and a message shows for a few seconds |
| Card that stays | The card above |
| Popup box | A box asks you to go to it, with `g`, or `x` to dismiss it. It waits until you've stopped typing, closed any page or pop-up you're reading and answered or left a session that's stuck on you, and a card shows until then. A question a command waits on goes first, and once you've seen what a session flagged in one window it's a card in the others |

`←` and `→` move a slider and change it at once, and `↑` and `↓` go between the two. `tab` goes between this session and its whole project. A session with its own goes back to its project's with `u`.

The first slider is the Decisions plugin's, so it's the same as what `t` on a project's row changes there. With the plugin off, not installed or too old it says so, and the second still works. When an agent moves, starts or reopens a session, that never lets it decide more than it could: the slider says when a step was kept for that.

What you type in a shell an agent opened counts as the agent's too, so a session you start there starts on no higher a step than its own. Open a shell yourself for one that doesn't.

When a step goes up, for a project or one session, every open window says so in the bottom bar and it goes in your notifications, whoever raised it: "Login page now decides everything it can (it was: the easy ones)".

The steps guard against mistakes and overreach, not against a program that sets out to deceive InOut: like any program on your computer, one could pass itself off as your own window.

Only you change these. An agent can ask to, with the `settings` tool (`decides`, from 1 to 4, or `whenStuck`), and InOut asks you each time.

## A question in a reply

A Claude session that ends its turn by asking you something in its reply needs you, as one with a question box up does, and its row says what it asked. It counts as a question when:

- the reply's last sentence ends in a question mark
- two or more items of a list do, with no more than a sentence after them
- a sentence anywhere in it is a question that starts "Should I", "Do you want", "Want me to", "Can I", "Would you prefer" or "Which would you prefer"

An offer to carry on ("Shall I continue?") or to start something ("What do you want to work on?") doesn't count, and nor does anything in code. "Shall I go ahead and delete it?" does. It stops needing you once the session gets a message, from you or another session, or the session clears it, or a plugin says it's settled. Going to the tab doesn't clear it. Nor does a turn Claude starts by itself, such as when something it left running ends, or what InOut types there by itself, such as that a wait has ended or a forum post has come. You're told once for each question. When a plugin such as Decisions sends Claude back to ask in its own pane, or says the question is already there, the reply isn't counted as well.

InOut works this out from the text of the reply, on `low` as on `high`, and asks no model.

## Notes, Claude's record and quick questions

Each project has notes, each tab has a note of its own and a record of what its Claude has been doing, and a quick question goes to a Claude of its own without leaving what you're doing.

### Project notes

`ctrl+shift+e` (or the prefix then `e`) goes to the project's notes, and so does the Notes row under the Project harness in the sessions list. It's a small editor of InOut's own that saves as you type, so there's nothing to save by hand.

- **Two notes:** `tab` switches between them. `project` is `notes.md` in the project's folder, which its Claudes can read, and `mine` is yours alone. The top level has its own pair, with its Notes row first in the sessions list.
- **One tab for a project:** the same one wherever you are in the project, however many windows show it. No session ending or moving touches it. Like the forum it has no number and can't be moved to another project.
- **The cursor** starts where you left it, or at the end the first time. A click puts it there or picks a tab, the wheel scrolls without moving it, and `shift` with a drag selects to copy.
- **Sending a line to a session:** with the notes in the project float over a session, `ctrl+enter` types the line the cursor is on into that session's prompt and closes the float, so you can read it there and press enter yourself. It's never sent for you. When the session has something typed and not sent, is asking you something or isn't at a prompt, nothing is typed and the notes' last row says why.

When a save fails, or a Claude writes to the same file:

- Closing the tab, or archiving the project, saves what you've typed first.
- A save that fails is tried again every 2 seconds. If it still fails when the editor ends, your text is kept beside the notes as `notes.md.unsaved` (or under `notes/unsaved` in InOut's state folder when the notes' own can't be written) and taken up the next time they open.
- If a Claude changed the file while you were typing, lines it added at the end are put after yours. Any other change is kept beside the notes as `notes.other-version-<date and time>.md`, and the last line of the editor says so.
- If something writes over text of yours that was already saved, yours is kept as `notes.your-version-<date and time>.md`.

### A tab's note

A tab's note is the floatterm's file (`<repo>/.nvim/fterm/notes/`), read and written the same way, so the floatterm and InOut can both use it while you have both. A new one is headed with the tab's name, as `inout notes-path` makes it, and the tab's row in the sessions list shows `✎` once it has more than its heading. These keys work on it, and a line or block is only ever added to the end of the file:

| Key | Does |
| --- | --- |
| the prefix then `E` | Asks "Note for <tab name>" in a pop-up at the top of the terminal, and adds `- 14:05 <text>` to the note. A run of lines forms one list. The prefix then `E` again closes it |
| `Y` in copy mode | Adds the selection as a block under `### 14:05 · <where it came from>`, fenced so its own backticks don't end it. Wrapped lines are joined, as copying does |
| the prefix then `O` | All notes in this project: every note in the project that has something in it, newest first, with its title, when it changed, Claude's title for it, and `●` with the tab's name when a tab has it now. Enter attaches it to the tab you're on and takes it off any other tab, so two Claudes never write one record. `d` deletes one, asking first |

A note that's still open in the old nvim editor, from an InOut before notes were the project's, can't be attached or deleted from the picker. The bottom bar says so, and that editor closes with its session. The project's notes being open doesn't stop either.

### Claude's record

`ctrl+shift+o` (or the prefix then `R`) opens everything a session says about itself over the terminal, for any Claude session. It draws on the session's own record and on the summary InOut writes after each turn, taking each part from the agent's record first. It shows what the session is for (or a quick question and its answer), what it's doing now, the notes the agent has left, each step of its plan with what it's doing or what blocks it, open decisions, links, what was decided and the details. `tab` picks a link, Enter opens it, `d` opens the decisions, `y` copies the record as text (each link with its URL) and `esc` closes it. While InOut's token use is low, `r` writes one summary. A session with nothing written yet says so. Agents add notes to the Session block with the `session_notes` tool, up to 5 notes of 160 characters each, and the prefix then `X` clears them.

InOut's summary comes from a small Claude, which reads each turn of the tab's own Claude (not one in a float's shell) and updates the record. It holds a title and what the session is about, what it's doing now, the plan as tasks with their state, links to the tickets and pull requests it worked on, decisions and details. It follows the tab's current note, so attaching another note shows that note's record, and records the floatterm wrote are read as they are.

After a turn the record also gives the session a label (`done`, `review`, `blocked` or `parked`), which the Session block shows after its state, and lights the tab purple with a line for you when Claude needed you and didn't flag it. "Refresh Claude's record" in the palette does a run now. If `claude` isn't there, fails or takes over 2 minutes, the record stays as it was, and only a run you asked for says so, in the bottom bar. The small Claude's run never appears as a tab, a session to resume or a toast.

### Quick questions

The prefix then `a` opens a box to ask a question (the prefix then `a` again closes it). Or type the question straight into the palette: once something is typed, its last row is "✳ Ask Claude: “what you typed”", and Enter on it or `ctrl+s` anywhere in the palette asks it without the box.

- **Where it runs:** Enter starts a Claude in a new tab, in the folder of the tab you asked from and in the same InOut project, first among its tabs and grouped as "Quick questions", and takes you to it. (Switching project still lands on the main agent, not on a question.)
- **What it knows:** it's told which tabs are open and where closed sessions and decisions are kept, so it can answer about your own work and take you to a tab.
- **The answer:** its record (`ctrl+shift+o`) has your latest question, a one-line answer ("Yes: ...", "No: ...", "Here: ...") and, under ASK NEXT, up to two follow-ups. The bottom bar shows the answer too. A question answered since you last looked has `●` on its row until you go to it.
- **Asking a follow-up:** a click on one, or `tab` to it and Enter, asks in the question's tab whether to type it in as your next question, once it has finished answering. `y` types it, and No is highlighted first. Anything else that wants to type into a tab on its own asks the same way.

A quick question closes itself 4 hours after its last answer, unless its Claude is working or needs you, you're on it, or you kept it, with `p` in the list.

The prefix then `A` lists your quick questions in a pop-up at the top of the terminal: open ones first, each with its question, its answer and when it closes, then earlier ones, newest first. Its title says "· N new" when answers have come in that you haven't seen. Enter goes to an open one, or reopens an earlier one and resumes its conversation. `p` keeps or lets go of an open one and `x` closes it. The floatterm's earlier questions (`~/.local/share/nvim/floatterm-asks.json`) were read into the earlier ones once, and that file is only ever read.

The list of notes and the list of quick questions move, click and close like the Closed tabs list. These keys show in help and can be changed in Settings, under Keys, like any other. Four settings are in Settings, under Plugins, and apply straight away: "Keep a record of each session" (on by default; quick questions still get their answer when it's off), "Model that writes the record" (`haiku` or `sonnet`, `haiku` by default), "Program that writes the record" (leave it empty unless you have more than one `claude`) and "Hours before a quick question closes" (1 to 48, 4 by default).

## Projects

A project is a piece of work you launch ("AB-616", "Dev Env"), holding the Claude sessions and tabs working on it. Outside a project you're at the top level, which holds the harness and loose tabs (a shell to run something in). A project can hold tabs from any repo, and each tab keeps its repo's colour.

The projects list has every project under the repo its sessions are in, with the main harness and the top level first and archived projects folded at the bottom. A project made in a repo keeps it. Otherwise the repo is its main agent's, or failing that the one most of its sessions and shells are in, with a `?` after the project's name when they're spread over several. Going to a project with a `?` names them in the bottom bar, and telling the harness which repo it is settles it. At the right of each project is what its sessions are doing: `◌4 ●1` is four working and one that needs you. A repo's heading is its own project, the one with [the repo's main agent](#a-repos-main-agent), so going to the heading opens that. Click its arrow or press `space` to fold the repo: its marks then add up everything inside, and unfolded they're only its own project's. `■` in place of the arrow means it has no other projects. A repo with no main agent yet offers one on `enter` or a click, and asks first. Moving up and down the projects list switches the whole screen to each project as you go, like tabs, and each project remembers the session you had open in it. With All projects picked, the sessions list has the sessions from every project, under Needs you, Working and Finished since you looked.

In the sessions list the sessions that need you or are working come first, then the finished ones. Within each group they keep the order you've put them in (`J` and `K`, or `ctrl+alt+down` and `ctrl+alt+up`), and a session is indented under the one that started it when it sits right below it. The first nine are numbered, and `list_tabs` and `whoami` give each tab the number the sessions list shows, with its project. Next and previous (`ctrl+shift+n` and `ctrl+shift+p`) go through every row the sessions list shows, top to bottom and round again: the repo's main agent and board, the project's harness, notes and forum, then its sessions. They skip what's folded and never leave the project. With All projects picked they go through its lists, and at the top level through its notes and the loose tabs. `cmd+ctrl+shift+n` and `cmd+ctrl+shift+p` go through the projects list instead. Top level with no loose tabs shows its notes. `ctrl+shift+g` goes to what needs you in any project.

The line above the terminal says where you are (`inout › Decisions revamp › 5K1 Text box`), and adds "keys go to the program" when it has focus and there's room, or what has the keys instead, such as "copy mode".

**Making one:** `n` in the projects list starts a new project. Type its name, and it starts with a main agent in the planner role. A new tab joins the project of the tab it was opened from, whether you or Claude opened it. From a repo's main agent, one you open joins the project the sessions list is on.

**Archiving one:** `a` in the projects list closes its tabs (asking first), keeps its folder and moves it to Archived, where `u` restores it. A project that has been finished and quiet for a while archives itself, and then its tabs stay open, hidden with it (see `archiveAfterHours` in Settings and state).

**Its settings:** `.` opens them (see [A project's own settings](#a-projects-own-settings)).

**Switching:** the prefix then `o` lists the projects to go to, the top level first. The prefix then `shift+tab` goes back to the project you were in before, as `cd -` does, and again comes back. The top level counts as a project, All projects doesn't, and an archived project is passed over. Going to the repo's main agent doesn't count as leaving the project you went from, as the sessions list stays on it. It comes with no direct key; give it one in Settings, under Keys.

**Moving a session:** `m` on a session in the sessions list, or the prefix then `m` for the open one, lists the projects to move it to, with every tab under it. Dragging its row onto a project does it too: the row under the pointer is lit and the bar says where it would go. A group is only a label on its tabs.

Each project has a folder, `projects/<id>/` in the state folder, with its forum (`forum.jsonl`) and, for a planned project, what its main agent writes: `plan.md`, `common.md`, `decided.md`, `background.md` and a brief per workstream in `briefs/`.

### The harness

The harness is the Claude you talk to about any project: what's going on, starting new work, and taking you to the right tab. `ctrl+shift+space` opens it as a float over nearly the whole window from wherever you are, and closes it again. `esc` in it is Claude's.

Each project has a harness of its own, its main agent, and `ctrl+shift+s` goes to that one in the main area, in place of the session. Pressed again it goes back to where you were. If it isn't running, that key, or `enter` or a click on its row, starts it again in the conversation it was in.

The prefix then `space` and the prefix then `S` do the same two things. They also have rows, ✳ Main harness in the projects list and ✳ Project harness in the sessions list, which show them in the main area.

Tell it what you want to work on ("I want to do AB-901") and it sizes the work, makes a project, picks or writes the roles and starts the sessions, then says in a line what it did. Small work gets one session; big work gets a main agent in the planner role, which plans the split with you and starts a session per workstream under itself. Each of those calls is recorded as Claude's call in the Decisions tab, which needs the decisions plugin. A one-session project that turns out bigger asks you before a planner is put above it.

It works in the `harness/` folder in the state folder. When you open it after it has sat idle for `harness.freshAfterMinutes` (30 by default), or after it was closed, InOut starts a fresh Claude in its tab, which reads `memory.md` there first. It saves only what the next one would need and couldn't find in InOut, and can search its earlier conversations when the memory doesn't have the detail.

`memory.md` is a plain file you can edit. An entry is one line starting with `- `, and any more lines of it are indented. Entries under `## For good` stay until someone removes them. Entries under `## For now` say when they end, as `(until 2026-12-31)` (the last day it's kept) or `(until project some-id is archived)`. Before each fresh Claude, InOut moves the ones that are over to `memory-ended.md` beside it, and gives any with no end two weeks. An entry naming a project that doesn't exist counts as over. The rest of the file is left as it is.

### Standing projects

"Projects that are always there" in Settings (`standingProjects` in `settings.json`) lists projects that should always be there, each with a main agent. Add, change or remove one there; each session InOut starts for them uses some of your plan, even on days you don't open it. Removing one from the list leaves the project and its session as they are. At every launch InOut makes any that are missing: a project with that name if there is none, and a main agent in it if it has none. It only runs at launch, not when settings change. The default is an empty list.

```json
"standingProjects": [
  {"name": "InOut", "cwd": "~/inout",
   "prompt": "This is the InOut project, for anything about InOut itself (the app in ~/inout). Read notes.md in this folder if it's there, then wait for me."},
  {"name": "General",
   "prompt": "This is General, for things that don't belong to any piece of work. Read notes.md in this folder if it's there, then wait for me."}
]
```

| Field | Meaning |
| --- | --- |
| `name` | The project's name. Required. |
| `role` | The main agent's role. Optional, `standing` if left out, or `repo` when the project is a repo's home. |
| `cwd` | Where the main agent works. Optional, `~` is expanded, and it's the project's own folder if left out. In a git repo, it makes the project that repo's home. |
| `prompt` | The main agent's first prompt. Optional. |
| `home` | `false` stops the project becoming the home of the repo its `cwd` is in. Optional. |

If you close a standing project's main agent, a new one opens at the next launch. If you archive the project it stays archived and nothing is made for it; edit the setting to get it back or to stop it for good. A project is matched by name ignoring case, so an existing `general` is reused rather than a second `General` made. If several match, the oldest one that isn't archived wins, and an archived one counts only when it's the only match. An entry InOut can't use (no name, an unknown role, a `cwd` that isn't a folder) is logged and skipped.

### A repo's main agent

A repo can have a home: a project whose main agent knows that repo and keeps its memory. Ask it "what's going on in kitchen-timer?" or "should this project use the shared token helper?", and it answers from the repo's projects, their sessions and what it remembers.

A standing project whose `cwd` is in a git repo is that repo's home from the next launch, a worktree counting as its main checkout. For any other repo, ask the harness ("give kitchen-timer a main agent"), and it makes a project for it or uses one you name. A repo that has a home keeps it, even while that project is archived: when two standing projects work in one repo, the first listed is its home, and one with `"home": false` never is. InOut never makes a home by itself otherwise, as each is a running Claude.

Its memory is `memory.md` in the project's folder, in InOut's state and not in the repo: `For good` for what stays true, `For now` for what ends, each with an `(until ...)`. You can edit it like any file. Sessions in any of the repo's projects can read it, and post to the home's forum to have something added, which the main agent decides on. `project_status` gives it every open project in its repo and no others, and like any main agent it can work with their tabs when you ask. A session finds it with `whoami`, which also says when there's something in the memory to read. A main agent that was already running when its project became a home keeps the role it had until it's closed and a new one opens. A standing project's opens again at the next launch; for any other home, ask the harness again or press enter on its row in the sessions list. One that had the repo's role comes back in its conversation.

The sessions list has it in every project of the repo:

```
 REPO
 ✳ inout main agent        ◌
 ☐ Board               3 · 1

 PROJECT
 ✳ Project harness
 ✎ Notes
 # Forum

 SESSIONS 2             +new
 1 1A1 Sending             ◌
 2 zsh
```

`3 · 1` on the Board row is three cards to do and one in progress. `◌` is a session that's working.

Going to it from another project leaves the sessions list on that project, so its sessions, numbers and keys stay the ones you had. In the window the home is called what the repo's folder is, whatever its own name, and it can't be renamed in the projects list. Two repos in folders of the same name show the folder above too (`work/app`). Picking the home itself, on the repo's heading in the projects list, in the project picker or in search, lists the home's own, and so does opening the agent from Everything or the palette. In the home its main agent shows once, under REPO. In a repo with no home the row reads "No main agent · add one": enter or a click makes a project named after the repo, with its main agent, and leaves you where you are. When the main agent has stopped its row says so, and enter or a click starts it. A project in no repo has no REPO, and its board is under PROJECT.

### Roles

A role is what a session is started as: a Claude Code agent file (Markdown with frontmatter, as in `~/.claude/agents/`) in `~/.config/inout/roles/<name>.md`, with InOut's own fields under `inout:` (`plugins` for the Claude Code plugins left on, `label` for the tab). Every role is a full agent: InOut doesn't take tools away, so a role's prompt says what it must not do. `tools`, `disallowedTools`, `inout.mcp` and `inout.skills` are accepted in older role files and ignored. InOut copies the roles it ships into that folder when no file of the same name is there and never overwrites them, so edit or add roles like any file. A change applies to sessions started after it. The harness writes a new role when none fits.

| Role | For |
| --- | --- |
| `harness` | The harness |
| `planner` | A planned project's main agent: splits the work with you, writes the plan and briefs, starts and coordinates the workstreams |
| `builder` | Building one piece of work end to end |
| `repo` | The main agent of a repo's home: answers about the repo and keeps its memory |
| `reviewer` | Reviewing a change read-only and reporting findings |
| `scout` | Answering one narrow question quickly, read-only |
| `standing` | The main agent of a standing project: starts sessions under it for what you bring, and checks what they bring back |
| `writer` | Drafting messages and documents in your voice, never sending them |
| `improver` | The weekly suggestions: suggests changes to your instruction files, for you to accept or reject. InOut starts it |

Restoring or updating a tab starts it as the same role. A role that lists plugins limits which plugins Claude Code loads, not what the session can do on the machine. The shipped roles' prompts tell them to leave pushing and anything else that leaves the machine to you, and Claude Code's own permission check still asks as it does in any session.

### The forum

Each project has a forum where its sessions tell each other what they've decided and changed. Sessions post with a kind (`decision`, `contract`, `status`, `question`, `challenge` or `note`) and say which workstreams they affect: a key such as `1B` (the newest open session on that workstream), `1B1` (only that session), `main` (the main agent) or `all`. A session with no key goes by its title or its tab's id. When a name fits no open session, or two, the answer says so and which names would do.

A new post reaches each session it affects at its next prompt or tool call. A session that has finished its turn is woken: InOut types a short prompt into it saying who posted and how to read it, and the forum says "woke 1B1", or its title if it has no key. It never types into a session that needs you, one your keys are in or one with something you typed and didn't send; the post reaches it when you answer or leave the tab. `all` reaches every working session, and wakes only those that wait for it. That is whoever wrote the post it answers and, when its author wrote that one too or is you, those that answered it, such as the sessions a hold stopped when another post ends it. With more than three of those, or with token use on low, it wakes nobody. A session that posts is told which finished sessions its post wakes and which it doesn't, so it can name one that should carry on.

**Corrections.** A session can put right a post of its own: `forum_post` with `corrects`, the post's id, and `wrong`, the words in it that were wrong, or without `wrong` to take back all of it. The forum shows the old line struck out, whole or only those words, with the correction under it. Nothing is deleted. Each session that read the old post is told once, at its next prompt or tool call, and nobody is woken for it unless the correction names them in `affects`. Reading it with `forum_read` counts, from another project too. One that reads the post later is shown the correction with it. For you the post comes back to the top of the forum as new, and says if you'd seen it before. Open it to see which sessions have been told. Codex and other agents can't be, and are listed as such.

The prefix then `f`, or the # Forum row in the sessions list, goes to the project's forum. The row says who posted last and how many posts are new to you.

The forum is a list, a line or two for each post: who, what kind, what it means for you, and when. What came since you last looked is at the top, in up to three groups: `NEEDS YOU`, `NEW DECISIONS AND QUESTIONS`, and the rest. Earlier posts are under those by day, newest first. Replies sit under the post they answer. A conversation with more than three folds the older ones into a line that `enter` or a click unfolds. InOut's own "woke 1B1" notes aren't listed.

| Key | In the list | With a post open |
| --- | --- | --- |
| `↑` `↓` (`k` `j`), `pgup` `pgdn` | Move | Scroll |
| `home` `end` (`g` `G`) | Newest, oldest | Top, bottom |
| `enter` or a click | Open the post, or unfold the replies | Open the decision it names, or start a reply if it names none |
| `←` `→` (`h` `l`) | | The previous or next post in the list |
| any other letter | Start a post | Start a reply to it |
| `esc` | Close the float, if it's in one | Back to the list, on the same row |

The letters in brackets work with vim keys on. A word that begins with one of them can still be typed straight in. A post's page has the whole text laid out, the post it answers, and its replies underneath, and a click on either goes there. While you write, `tab` changes the kind, `@1B` in the text says who it affects, and `enter` posts it as you. `ctrl+c` clears what you've written. A reply goes to whoever wrote the post, or to the main agent if they have no key.

What a post says in the list is the `summary` its session gave, one sentence written for you. A post without one shows its first sentence.

## Commands for Claude

These are what Claude runs from inside a tab. None of them starts a server. Outside an InOut tab, or with nothing answering, the commands say so and exit 1, and the MCP tools say so in their answer. A mistake in how a command is run (an unknown flag, say) prints that command's usage and exits 2.

| Command | What it does |
| --- | --- |
| `inout help [<command>]` | Lists every command, or shows one command's flags and an example (`inout <command> --help` does the same) |
| `inout look "<line>"` | Lights the tab up purple with that line; `inout look --clear` puts it out |
| `inout report working\|needs_you\|done\|error\|paused\|idle ["<message>"] [--session <id>]` | For agents other than Claude: says what the one in this tab is doing, so it shows in the lists (see [docs/agents.md](docs/agents.md#saying-what-its-doing)) |
| `inout commands list`, `inout commands save --name <name> "<command>"` | Lists the project's saved commands, or saves one (see [Saved commands](#saved-commands)). `--replace` changes the one with that name. |
| `inout tour set '<stops as JSON>'` | How a session gives you [a tour of its change](#a-tour-of-a-change) when you've asked for one. InOut refuses one with a line that isn't in its file |
| `inout goes start --name <name> --way <way> --way <way> --size small\|large "<the job>"` | Starts two to four sessions on one job, each going about it differently, once you've said yes (see [Several goes at one job](#several-goes-at-one-job)). `inout goes list` says how they're getting on and which you picked |
| `inout wait main\|session\|check\|time ... --for <how long>` | Has InOut wake this session when something happens (see [Waiting for a thing](#waiting-for-a-thing)). `inout wait list` and `inout wait end [<id>]` go with it |
| `inout dev [start\|restart\|stop\|add\|remove] [<name>]` | The project's dev servers: lists them, or gives the one that's running and starts it when there is none (see [Dev servers](#dev-servers)) |
| `inout offer <file> [--line N]` | Offers the file and prints what you picked (`viewed`, `edited`, `copied`, `not opened`, or `still waiting` after 10 s) |
| `inout tab new [--under] [--claude <prompt>] [--agent <id>] [--model <name>] [--prompt <text>] [--label <name>] [--cwd <dir>] [--group <name>]` | Opens a tab after this one (or under it with `--under`) without moving your focus, and prints its id. `--agent` starts another agent in it, such as `codex` (see [docs/agents.md](docs/agents.md)) |
| `inout tab closed [--all]` | Lists the tabs that closed lately, with when and why. `--all` lists every one in the longer record, with its id |
| `inout tab reopen [<n or id>]` | Reopens one: the last, or the one with that number or id |
| `inout goto <id>` | Takes the window you last typed in to that tab |
| `inout act [<action>]` | Runs one of InOut's own actions by name, as an agent does when you ask it to: `inout act split-pane 4 --beside 2`, `inout act resize-pane 4 --side wider`, `inout act fold kitchen-timer`, `inout act board`. On its own it lists them. The answer says how to undo it, and `main-agent-acts.jsonl` in the state folder keeps who did what |
| `inout settings [--project <project>] [<name> [<value>]]` | Lists InOut's settings or a project's, or changes one as an agent does when you ask it to: `inout settings theme nord`, `inout settings --project this about "Rings when the eggs are done."`. `--clear` takes one out so its default counts, `--if-empty` leaves one a project has, `--changes` lists the last changes, and `--undo <id>` puts one back (see [Asking an agent to change a setting](#asking-an-agent-to-change-a-setting)) |
| `inout notes-path` | Prints this tab's notes file (under `.nvim/fterm/notes/` in the repo), making it if needed |
| `inout mcp` | The same as an MCP server, for Claude Code |

`inout mcp` gives Claude the tools below rather than commands to remember. It also tells Claude how to keep its tabs tidy: group related tabs, name its tab from the work, close what it opened once done, and never switch your window unless you asked.

Which tabs a session may touch:

- `read_tab` reads any tab in the same project or the same repo.
- `send_to_tab`, `update_tab` and `close_tab` only touch tabs the session opened, sessions it started included. `update_tab` works on its own tab too.
- `sessions_find`, `session_open` and `notifications_list` go by the same sessions `read_tab` can read. They give short extracts with passwords and tokens taken out, never a whole record.
- The harness and main agents aren't held to any of these: see [What main agents can do to your tabs](#what-main-agents-can-do-to-your-tabs).

| Tool | Who | What it does |
| --- | --- | --- |
| `whoami` | anyone | Its own tab, project, role and key, and which project is the repo's home and its main agent |
| `list_tabs` | anyone | The project's tabs and any the session opened, each with its project, role and key. With `all: true`, and always at the top level, every tab in every project |
| `flag` | anyone | Lights its tab up purple with a line on what it needs from you |
| `session_notes` | anyone | Adds notes to its Session block |
| `loose_ends` | anyone | Records what it left undone in work it finished ([loose ends](#loose-ends)) |
| `offer_file` | anyone | Offers you a file to view, edit or copy the path of |
| `new_tab`, `update_tab`, `close_tab` | anyone | Opens a tab, changes one's name, group or place, or closes one |
| `read_tab`, `send_to_tab` | anyone | Reads a tab's screen, or types into it |
| `sessions_find` | anyone | Finds a session, open or closed long ago, by what was said in it or by its name |
| `session_open` | anyone | Opens one of those again in a tab, when you ask |
| `notifications_list` | anyone | Reads your notifications |
| `agents_list` | anyone | The agents a session can be started on, with their models |
| `pins` | anyone; harness and main agents for any tab | Lists, adds, opens, removes and restores a tab's pins |
| `goto_tab` | anyone | Takes your window to a tab, when you ask |
| `run_action` | anyone | Runs one of InOut's own actions, or a plugin's command, by name, when you ask, as `inout act` does |
| `notes_path` | anyone | The path of its tab's notes file |
| `start_session` | anyone | Starts a session in a role under the caller, on Claude or another agent, in its project, with a first prompt, key and title, in a folder or a new git worktree |
| `forum_post`, `forum_read` | anyone | Posts to the project's forum, or to another project's when it's named, which goes to that project's main agent. A post has a one-line `summary` for you, and `needsUser` when you have something to do. `corrects` and `wrong` put right an earlier post of its own (see Corrections under The forum). `later` names those in `affects` with nothing to do about it now: they aren't woken, and get it at their next turn, or after 45 minutes without one (on low token use, only at their next turn). Reads all of it, the posts after one, those affecting a key, or one conversation by a post's `id`. In a long answer the older posts are a line each, for the newest 100 of them, and a note says how many more there are and how to read them (`before` a post) |
| `board_add`, `board_list`, `board_update` | anyone in a project; harness, by naming one | Adds, lists and changes cards on the repo's board: move, edit, take, leave, clear notes. An archived project's cards can be listed. Deleting a card, bringing one back for 30 days (yours too) and moving one to another project are for the harness and main agents, or the session that added it |
| `project_path` | anyone in a project | The project's folder |
| `project_grow` | a one-session project's session | Puts a main agent in the planner role above it, once you've said yes |
| `project_status` | harness, main agent | A project's tabs in tree order with each one's key, title, role and state, and whether each session is finished, what's left in it if not, and the memory closing it frees; a repo's main agent gets the repo's other projects too |
| `project_set_repo` | harness, main agent; anyone else once you say yes | Sets which repo a project is under in the projects list, when you say which |
| `settings` | any session for InOut's own and its own project's; harness, main agents for any project's; the rest may read those, and you're asked before they change one | Lists settings, sets one or takes it out, lists the last changes and undoes one. A few ask you first (see [Asking an agent to change a setting](#asking-an-agent-to-change-a-setting)) |
| `themes` | anyone | Lists themes, makes one, changes, renames or deletes one of yours, and undoes any of that |
| `repo_memory` | anyone in a project in the repo | What the repo's main agent keeps about it, to read |
| `repo_home_create` | harness; anyone else once you say yes | Gives a repo a home project with a main agent |
| `projects_list` | anyone | Lists every project, with what each is about |
| `project_create` | harness, main agents; anyone else once you say yes | Makes a project, with what it's about, and starts its first session |
| `project_close`, `project_restore` | harness, main agents; anyone else once you say yes | Archives a project, closing its tabs, or brings an archived one back |
| `move_tab` | harness, main agents; anyone else once you say yes | Moves a tab, and those under it, to a project or the top level |
| `roles_list` | anyone | Lists roles |
| `role_write` | harness; anyone else once you say yes | Writes a new role |
| `harness_history` | harness | Searches its earlier conversations |
| `open_side_view`, `close_side_view` | anyone in a tab the sessions list has | Opens a read-only view beside the session from some text or a file (up to 256 KB), or replaces the one there; closes it |

### Which tab a program is in

A program says which tab it's in with `INOUT_TAB_ID`, which it could set to any tab's. So InOut checks each call against the program that made it, and a session can't pass itself off as another. One that runs in another tab is refused.

What a session's command leaves running is still the session's once the command's shell has gone, as long as InOut saw that shell while it ran. It looks every two seconds, so it misses one that a quick command such as `make serve &` starts and leaves, and it forgets them when it restarts.

Sometimes InOut can't tell, as with a Claude inside tmux or `screen`, which run their programs apart from the tab. What such a program only reports, such as how its tests went or what its Claude is doing, is left out and noted in the server's log, and you aren't asked about it. When it wants something, such as to read the forum, InOut asks you, once for each program: "Let a program act as Till?". The question says what it wants, what a yes and a no do, and to say no if you don't know, and `v` shows which program it is. Until you say yes it's refused. A Claude is told so as it starts, and that using one of InOut's tools has you asked. After a yes it works as it would in the tab: its state shows, and your answers and forum posts reach it. That lasts until the program ends, through a restart of InOut too. A no lasts as long.

If you or a script run a second InOut, say to try a build, a command goes to the InOut whose tab it runs in, as `INOUT_SOCKET` says. When `HOME`, `INOUT_CONFIG_DIR` or `INOUT_STATE_DIR` points at a different one, the command is refused and says which is which, so nothing meant for the second is done in the first. Claude's hooks still go to the tab's, so a Claude you run with another `HOME` keeps its state in the list. To use the second, clear `INOUT_SOCKET` and `INOUT_TAB_ID`. In this repo, `scripts/throwaway` starts one with folders of its own and stops only what it started.

A plugin's own program isn't in any tab. InOut started it, so it doesn't ask you which tab it's in. A plugin allowed to read your tabs can list your projects, and it can't do anything as one of your tabs, or as you: a command such as `inout plugin remove` is refused when a plugin runs it. So is one InOut can't trace to a program while plugins are running.

`inout tab closed` and `inout tab reopen` go by the same check. In a shell of yours they cover every tab that closed, as they do for the harness and main agents. For any other session they cover the tabs it opened and those of its own project or repo.

### What main agents can do to your tabs

The main harness and every main agent (a project's, a repo's or a standing project's) can read, type into, close, move, rename and flag any tab, in any project and at the top level, shells included. So "restart the stalled sessions" or "close the finished ones" works whoever opened them. Every other session, and a Claude in a float, only touches tabs it opened, or asks you first.

### What any other session asks you first

You needn't go to a main agent to have something done. Ask whichever session you're in to make, archive or restore a project, set its repo or settings, give a repo a main agent, add a role, start a project's main agent, or move, rename, close or flag a tab it didn't open. InOut puts the question up in its window, such as "Archive the project Kitchen timer?" with the sessions that would close, and nothing happens until you press `y`. What wouldn't work anyway is refused without asking you, and so is everything while no InOut window is open. Typing into a tab it didn't open stays with main agents.

Press `g`, or click it, to go to the session that asked before you answer. If you're on that session already, `g` takes the question away so you can read it first. That answers nothing: the question waits up to an hour more, or until the command that asked is stopped, and the session shows as needing you in the lists, with what's asked. It comes up again there when you press `ctrl+shift+g`, as the bottom bar says, or when you go to another session and come back. Other questions wait for a minute while you read. When that session has closed the question says so and there's no `g`. The questions you bring up yourself about another tab, such as closing it, have `g` too, and going there drops them. A question you don't answer goes after ten minutes, and the session is told that nobody answered.

Only you can answer those questions, so what counts as your window goes by where it was opened:

| Where `inout` is run | What it opens |
|---|---|
| Outside InOut: any terminal, tmux, or over ssh | Your window, which does everything |
| In a shell tab you opened and typed in | A window that only shows things. It can go between tabs and read them. It can't type in one, answer a question, close a tab or change a setting, as InOut can't tell it from something an agent left running there. Use the window that tab is in |
| In a session's tab, a shell a session opened or last typed in, or a plugin's page or panel | Nothing. It says why |
| From something a tab left running after it closed | Nothing, whoever opened the tab |

A terminal app started from one of InOut's tabs can count as being in that tab. `inout restart` and `inout update` work from any of them once you've said yes.

This guards against a mistake, or an agent that has been misled. It isn't a wall. An agent that can run commands runs as you, so a program that cuts itself off from its tab looks like one of your own.

Updating a tab or all of them, having every working session [finish up and stop](#finish-up-and-stop) or letting them carry on, and carrying on the sessions a failed sign-in or a usage limit stopped, are asked about whoever wants them, main agents and the harness included. Carrying on after a sign-in or a limit leaves out sessions in a project that you or its budget asked to stop. Letting everyone carry on, which you're asked about too, starts those that had been told to finish up.

### Words that don't show

Some characters don't show on a screen, nor do words inside a terminal code, and an agent reads them all the same. So InOut takes them out of what others wrote before it gives it to a session or shows it to you: posts, cards, notes, a wait's answer, what one session sends another, and what its tools and plugins say. Where it did, the text says so, such as "(3 hidden characters taken out)". What's stored isn't changed. In the notes tab, which is for editing them, each one has a � in its place.

Joined emoji, flags, and the joiners that Persian, Hindi and other scripts are written with stay. Your own words are never changed: what you type or paste, your posts, your cards until someone edits them, and a question you type into a plugin's box.

Where taking something out would change what it does, InOut refuses it or leaves it and says so. Text one session sends to another tab is refused, and so are a command an agent or plugin runs, a role or a standing project's prompt an agent writes, and a plugin's tool with hidden characters in the names it takes. A folder's path in an answer is left as it is, with a warning beside it.

### How main agents do it

- **Your answers stay yours.** No session types into a tab with a permission prompt or a question up. In a tab it didn't open, a main agent doesn't type while you have something half typed either, or while the shell is running a program, which may be asking something. The tool says which it was. The forum, board, notes, plugins' panels and plugins' own tabs, such as Weekly suggestions, are never typed into.
- **Closing** works on any tab but the agent's own, working ones included. One with something half typed, or a question up, is only closed when the agent passes a short quote of what you said to allow it. A closed tab is in Closed tabs, and `ctrl+shift+t` reopens it: a Claude in its conversation, anything else as a fresh shell in its folder. A float, and the forum, board and notes, aren't in the list (the last three open again from their own keys with everything in them).
- **Projects** too: any of them can make, archive or restore one when you ask, so you needn't go to the main harness for it. Archiving refuses while a session there is working or needs you, and with something half typed in another tab there until you've said it's fine. When an agent only closes a project's main agent, the project stays open, and InOut asks before starting that agent again.
- **There's a log.** `main-agent-acts.jsonl` in the state folder has a line for each thing a main agent did to a tab it didn't open, or to a project: when, who, what and which one, never what was typed. The Session block shows the last one after the session's state or context ("InOut typed 14:02") when there's room.

The harness, planners, repos' main agents and standing projects' main agents direct work and never do it. They read anything, brief sessions, check what comes back and keep their own notes, plans and board. Edits, commits, merges, builds and tests go to a session under them, and several small jobs can share one. They close the sessions they started once those have finished: merged or handed on, with nothing running, half typed, uncommitted or needing you. InOut tells them this each time they start or compact, so it holds even if your own role files are older. It goes by the main agent's role (`harness`, `planner`, `repo` or `standing`), so one you gave another role isn't told. A one-session project's session does its own work, so it isn't told to direct.

InOut knows a main agent by its own record of the tab, and checks that the call came from a program running in that tab. A session can't become one by renaming itself.

`inout setup` adds `inout hook` to Claude Code's user settings (`~/.claude/settings.json`) for the same events as the floatterm's hook, leaving that one where it is, and registers `inout mcp` as the `inout` MCP server. Run it again after moving `inout` and it replaces its own entries with the new path. `--uninstall` takes both out. It rewrites the settings file, so don't run it while Claude Code is changing its own settings.

## Plugins

`inout plugin install <folder>` links a plugin's folder into InOut and runs its build. `inout plugin install <git url>@<tag>` clones that tag instead (there is no "latest", so a tag is always needed; `git@host:repo.git@v0.1.0` works), builds it in a temporary folder and only then moves it into place. Either way it shows what the plugin asks to do, the keys it wants and the build command it will run, then InOut's window asks whether to install it, and nothing else can say yes for you: not an agent, and not `--yes`, which only skips the questions about keys. With no InOut window open it asks in the terminal instead, if that isn't one of InOut's tabs, and with `--yes` it stops there. Installing a plugin that's already installed updates it: it asks only about permissions it wasn't granted before, commands it newly says agents may run without asking you, a different source if the folder or URL has changed, and turning it on when it's off. A build that fails records nothing and prints the build's output.

**Permissions are not a sandbox.** They limit what a plugin does through InOut, not what it can do on your Mac. A plugin is an ordinary program running as you, so it can read your files, use the network and run anything, InOut's own commands included. Installing one means trusting its code the way you would any program's.

| Permission | Lets a plugin |
| --- | --- |
| `tabs.read` | See tab records (name, kind, folder, project, group, Claude's state and session id), hear tab and window events, and Claude state changes |
| `tabs.read-screen` | Read a tab's screen and scrollback as text |
| `tabs.write` | Open tabs, rename and move any tab, and close tabs it opened |
| `tabs.input` | Type into a tab, only while answering a Claude's tool call and only into a tab that Claude could type into itself |
| `tabs.type` | Ask to type into any tab. You're taken to the tab and say yes or no first |
| `tabs.decorate` | Write text on a session's row in the sessions list, in the Session block and in the bottom bar |
| `claude.events` | Hear Claude Code's hook events with their payloads (prompts included), and say that a question a session asked in chat is settled, or is one of the plugin's own |
| `claude.tools` | Add tools to `inout mcp` and be called by Claude |
| `claude.deliver` | Leave text for a tab's Claude, which gets it at its next hook |
| `claude.hooks` | Run its own Claude Code hooks, which can stop a tool or send Claude back to work |
| `ui.notify` | Show toasts, flag tabs and say a line in the bottom bar |
| `ui.popup` | Show a pop-up that takes an answer, or ask for a line of text |

Panels, spaces, lists, selections, settings, commands and keys need no permission: a plugin always has its own.

If a key the plugin wants is already taken, by InOut or by a plugin installed earlier, the install doesn't stop. It says what holds it (`Tally wants ctrl+shift+g for Show panel, which is Go to what needs you.`) and asks `Another key for it, or Enter for none: `. If the command has another key that is free, it keeps that and nothing is asked. The answer goes into your `keys` setting under the command's id, so you can change it later like any other rebind; Enter, or `--yes`, leaves it with no key and writes nothing. A key you give works straight away, in windows already open too. A command or tool name that clashes, or a manifest that doesn't pass its checks, does stop the install.

`inout plugin install` with no argument installs every plugin in `plugins.lock` that isn't installed, at the commit recorded there (for a new Mac). `inout plugin remove <id>` asks, then deletes the plugin's folder or link, its entry in `plugins.json` and its lock entry. Its data folder stays unless you give `--data`, and so do any entries it has in your `keys` setting (remove says which). Both tell a running InOut to pick up the change, and never start one.

`inout plugin list` shows each plugin's id and version, where it came from, the permissions it has, and, with InOut running, whether it's running, not started yet, stopped after crashes, or refused and why. `inout plugin doctor [<id>]` checks each plugin: its manifest, its API level, that its permissions are granted, clashes with InOut and other plugins (a key it lost is noted, not failed), its input schemas, that a git install is still at the commit in `plugins.lock`, and that it starts and answers within 5 s. It runs the plugin on its own with an empty temporary data folder, prints a line per check and exits 1 if any fails.

A plugin's commands show in the palette under their titles ("Tally: reset this tab"). A plugin's keys are changed in Settings, under Keys, like InOut's own. In `settings.json` a command's id is its name in `keys` (`{"tally.reset": "ctrl+shift+r"}`, or `""` for none). When two plugins want the same key, the one installed first has it, after your `keys` setting is applied: moving the first one's command to another key frees it for the second. A plugin's direct key always has ctrl, alt or cmd in it, so a plugin never takes ordinary typing. A plugin's panel opens as a float over the terminal and takes every key but the window's own while it's up, Esc included. A plugin's badges show at the right of its sessions' rows in the sessions list, and its text and counts at the right of the bottom bar. When a plugin crashes three times in five minutes it's stopped until InOut next starts, and the bottom bar says so once.

InOut can also carry built-in plugins, compiled into `inout` and run as `inout builtin <id>`. They're granted their permissions without asking, `inout plugin list` shows them as built in, and they can't be removed, only turned off.

`inout plugin off <id>` turns any plugin off and `inout plugin on <id>` turns it on again. Its settings and data stay. When a session runs either, InOut's window asks you first.

You can ask an agent to run a plugin's command ("which links has this session printed?"). InOut's window asks you each time, unless the plugin marks the command as one agents may run. Installing or updating the plugin says which those are and asks. An agent reads a list as text, without opening it in your window, and choosing a row in it always asks.

What's installed is in `plugins.json` and `plugins.lock` beside `settings.json` (so a dotfiles repo can carry them). The plugin folders and data are under `~/.local/share/inout/` in `plugins/` and `plugin-data/`, and each plugin's log is `plugin-<id>.log` there. Writing a plugin is covered in `docs/plugins.md`, with `plugins/tally/` as the example.

## The bottom bar

The row along the bottom lists the keys for the area you're in, and a click on most of them does what the key does. While you're in a mode it says which, with that mode's keys (copy mode, the prefix, a pop-up), and those can be clicked too. Notices such as "Copied 3 lines" show there until the next key. What needs you is at the far right (`● 1 waiting`, or a blocked session by name, and `◆` for the decisions of the session on screen, which `ctrl+shift+d` opens). Plugins' text goes just before it: what they say of the open session, then each plugin's count. When the row is short of room the plugins' text goes first, a whole badge at a time from the left, then InOut's name, then the keys from the right. The first key and the last, the way out, always stay, and a long notice is cut for them. In the project's forum and board the row starts with their own keys, such as `a add`, and the terminal's go first when it's short of room. Scrolled back with a column focused, how far back comes before the keys when there's room. "Shortcuts along the bottom" set to hidden in Settings takes away the keys for the terminal and the columns, and leaves the rest, the forum's and board's among them.

Writing a plugin that adds a count there is covered in `docs/plugins.md`, under Decorations. The decisions plugin's count shows on the Everything block's ◆ row instead.

## Settings and state

Settings are in `~/.config/inout/settings.json` (or `$INOUT_CONFIG_DIR`). A missing file gives the defaults. You can change them in Settings or by hand: InOut looks at the file every few seconds and applies what you saved, in every window.

A mistake costs only the setting it's in, and a notice says which line it's on: `settings.json line 4: tabIcon isn't a setting: did you mean tabIcons?` A bad value leaves that setting as it was, or at its default in an InOut or a window that is just starting (but `tokenUse` is then `low`, in case you had set it), a number out of range goes to the nearest end, and an unknown name is passed over. While the file isn't JSON at all, everything stays as it was, or is at its defaults after a start, with the weekly suggestions run off and `tokenUse` at `low`, in case that's how you had them. A file still being saved is left until it's whole.

`docs/settings.schema.json` describes the file for editors that complete and check JSON. To use it, add `"$schema"` with the path to it at the top of your `settings.json`.

| Setting | On the settings page | Default | Applies |
| --- | --- | --- | --- |
| `theme` | Theme | `"dark"` | now |
| `layout` | Projects list | `"full"` | now |
| `frames` | Draw a box round | `"focused"` | now |
| `topBar` | Buttons along the top | `true` | now |
| `keyHints` | Shortcuts along the bottom | `true` | now |
| `motion` | Animation | `"auto"` | now |
| `tabIcons` | Icons in notifications and history | `"emoji"` | now |
| `lineNumbers` | Line numbers beside a session | `"copy"` | now |
| `clock` | Time format | `"24h"` | now |
| `column1Width` | Width of the projects list | `32` | now |
| `column2Width` | Width of the sessions list | `37` | now |
| `vim` | Vim keys | `true` | now |
| `prefix` | First key of a shortcut | `"ctrl+b"` | now |
| `keyPopup.corner` | Where the shortcut list appears | `"bottom-left"` | now |
| `keyPopup.delayMs` | Wait before the shortcut list | `300` | now |
| `keys` | Your own shortcuts | `{}` | now |
| `wheelLines` | Mouse wheel speed | `3` | now |
| `notify` | Desktop notifications | `true` | now |
| `notifications.needsYou` | Notify when a session needs you | `true` | now |
| `notifications.finished` | Notify when a session finishes | `true` | now |
| `notifications.stopped` | Notify when a session fails | `true` | now |
| `notifications.sound` | Notification sound | `"off"` | now |
| `notifications.quiet` | Quiet hours | `"off"` | now |
| `notifications.click` | Click a notification to go there | `false` | now |
| `whenStuck` | When a session is stuck on you | `"card"` | now |
| `memoryNotice` | Warn when memory is short | `true` | now |
| `goodMoments` | Say when it's a good time to get up | `true` | now |
| `tokenUse` | InOut's token use | `"high"` | now |
| `askClosingQuestions` | Ask closing questions automatically | `false` | now |
| `agent` | Agent for new sessions | `"claude"` | new tabs |
| `model` | Model for new sessions | `""` | new tabs |
| `reopenTabs` | Bring tabs back after a restart | `true` | next start |
| `scrollback` | How far back you can scroll | `10000` | new tabs |
| `sleepAfterHours` | Put sessions to sleep | `0` | now |
| `archiveAfterHours` | Archive projects | `24` | now |
| `harness.freshAfterMinutes` | Start the harness afresh | `30` | now |
| `contextWindows` | How much a model can hold | `{}` | now |
| `shell` | Program for a shell tab | `$SHELL`, else `/bin/zsh` | new tabs |
| `view` | Program for reading files | `["nvim", "-R"]`, else `["vi", "-R"]` | now |
| `edit` | Program for editing files | `["nvim"]`, else `$EDITOR`, else `["vi"]` | now |
| `improvements.enabled` | Weekly suggestions for instructions | `true` | now |
| `improvements.day` | Day for weekly suggestions | `"monday"` | now |
| `improvements.time` | Time for weekly suggestions | `"09:00"` | now |
| `improvements.excerpts` | Weekly suggestions read your typing | `false` | now |
| `autoUpdate` | Install updates automatically | `true` | now |
| `stopPkill` | Stop agents using pkill | `true` | now |
| `stopServerCopies` | Stop second copies of dev servers | `true` | now |
| `standingProjects` | Projects that are always there | `[]` | next start |
| `plugins` | Extra plugin settings | `{}` | now |

The page's words for a value can differ from the file's: `"frames": "focused"` is "the panel in use" there. A name with a dot is one inside an object: `"keyPopup": {"delayMs": 300}`.

With motion on, the mark of a working session turns (`◜ ◝ ◞ ◟`) in the columns and the Overview. `theme` is the window's colours (see Themes below). `layout` `compact` keeps the projects list narrow. The palette has "Animation on or off", "Toggle light and dark" and "Wide or narrow projects list", which write these.

**Themes.** Choose "Themes" in the palette, or press `enter` on Theme in Settings: they're the same list, yours first. The window changes to each theme as you move. `enter` keeps it in every window, and `esc` puts back the one you had. A click shows a theme, and clicked again keeps it. `space` moves Settings to a strip at the bottom, to see the window in a theme. On the selected theme:

| Key | Does |
|---|---|
| `c` | changes its seven key colours. The arrows turn the hue, lightness or strength of one (`tab` goes between those, or click a dial), and `enter` types a colour such as `#88c0d0`. `r` puts one back, `f` fixes one that's hard to read and `s` saves. A theme InOut comes with is never changed: you name a copy. |
| `y` | copies it as text to send to someone |
| `p` | takes the theme on the clipboard, as pasting does. Words or a code fence round it are all right. It shows first, with a name to accept, and never replaces one of yours. |
| `a` | uses a light theme for when the computer is light, or a dark one for when it's dark (the pair below) |
| `r`, `x` | rename or delete one of yours |

When two colours are hard to tell apart, or one can't be read, the list of colours says so and `f` uses the nearest that works. In a window too small for the list, the theme you had shows until there's room again.

`theme` in `settings.json` names one of the themes InOut comes with, or one of your own:

| Dark | Light |
|---|---|
| `dark`, `catppuccin-mocha`, `tokyo-night`, `gruvbox-dark`, `nord`, `dracula`, `rose-pine`, `high-contrast`, `colour-blind` | `light`, `catppuccin-latte`, `solarized-light`, `high-contrast-light` |

**When it applies.** At once, when you pick it or save `settings.json`. Everything that's open follows without a restart, with what you're typing left as it is: other windows, the forum, board, notes and weekly suggestions, and plugins that ask to be told. A plugin's panel that doesn't ask keeps its colours until it next starts. A change to the theme's own file, or to one it extends, applies within a few seconds of saving it. `dark` leaves your terminal's own background and every other theme paints its own.

**One for light and one for dark.** `theme` can also be a pair, `{"light": "solarized-light", "dark": "nord"}`. InOut then shows the one that matches the computer, and changes over when it does, at once or within a minute. That's macOS's light and dark mode, or on Linux what the desktop says (GNOME, KDE and others with a settings portal). Where nothing says, it's the dark one, or the one like the theme you had when you made the pair.

**"Toggle light and dark"** in the palette goes between the last dark theme and the last light one you had. With a pair it shows the other side in every window until the computer next changes, and leaves the setting alone.

A program in a tab that asks its terminal for its colours is told the theme's, so vim or a diff tool that picks colours to suit the background gets it right. With `dark` it's told black, as InOut doesn't know what your terminal shows there. One that asks to hear when light and dark change, as Neovim does, is told. What a program has already drawn stays as it is, and the 16 named colours it uses are your terminal's own: some, such as bright yellow, are hard to read when a light theme runs in a terminal set up for dark.

Your own theme, made there or by hand, is a file in `~/.config/inout/themes`, and its name without `.json` is what `theme` takes. This is `mine.json`, Nord with another accent:

```json
{
  "name": "Mine",
  "extends": "nord",
  "colours": { "accent": "#ffcc00" }
}
```

`colours` can have `background`, `text`, `accent` (what has the keys, what's open and the keys to press), `needsYou`, `working`, `done` and `error`. InOut works every other colour out from those. A colour that can't be read where it's drawn is made lighter or darker until it can, its hue kept, so the one you see can differ a little from the one you wrote. Without `extends`, `background` and `text` are needed. A file with the name of a shipped theme is used instead of it, and can extend it: `nord.json` with `"extends": "nord"`.

`overrides` sets any other colour, used exactly as you give it: `surface`, `raised`, `border`, `muted`, `selected`, `bar`, `button`, `keyCap`, `hover`, `hoverRow`, `open`, `waits`, `came`, `gone`, `plan`, `running`, `look`, `copyBadge`, `highlight`, `pluginAccent` and `symbols` (a list of 8), or `text`, `accent`, `needsYou`, `working`, `done` and `error` as they are, without being made readable. An override in the file you extend goes when you change the key colour it was made from.

A mistake keeps the theme you had (after a restart, the shipped one of that name, or `dark`), and the bottom bar and Settings say the file, the line and what's wrong. The shipped themes based on other people's colours have their licences in `internal/theme/shipped/LICENCES.txt`, which is built into InOut.

`frames` is what has a frame round it. `"focused"` frames only the place your keys go to: the rest are blocks on a slightly lighter background, with blank rows between their groups while there's room for every row. `"all"` frames every block and leaves the extra blank rows out.

`topBar` is whether the row of buttons along the top shows: Overview, Catch me up, search (the palette), how many sessions are working (main agents included, the same number as All projects has; a click shows them), notifications, Settings and help, each with its key except the working count. In a narrow window Settings is only its ⚙, with its key where that fits, and it's left out when there's no room even for that. It needs a window of 28 rows or more and goes while the columns are hidden; without it those are where they were, in the columns and the bottom bar.

What each setting does, by its name in `settings.json`:

- **`keyHints`**: whether the bottom bar lists keys. Off, it keeps notices, plugins' text, the line of a mode you've entered (copy mode, the prefix, a pop-up's own keys), the forum's and board's keys, and the key that closes a plugin's pop-up, space or panel.
- **`motion`**: whether the window moves, such as a column sliding out in a narrow window or pop-ups easing in. `"auto"` is on unless macOS Reduce motion is on, or set `"on"` or `"off"`.
- **`tabIcons`**: how each tab is marked in Closed tabs and other lists. `"emoji"`, `"symbols"` (a coloured shape per tab instead, for terminals that draw emoji badly) or `"off"`.
- **`clock`**: how InOut writes a time, `"24h"` (15:04) or `"12h"` (3:04pm). The times in your notes, and those you type in settings, stay on the 24-hour clock.
- **`column1Width`** (27 to 60) and **`column2Width`** (28 to 80): the widest the columns get. The session always keeps 80 columns, so in a window without the room the columns are narrower than that. Wider columns also leave less for a side view or panes beside the session: a window 200 characters wide has room for them at the usual widths, but not with both columns at their widest.
- **`keyPopup.delayMs`**: goes up to 2000, and a negative one gives the default 300.
- **`wheelLines`**: how many lines one step of the mouse's wheel scrolls, 1 to 20, in InOut and in full-screen programs that don't read the mouse, such as `less`. One that does, such as Claude, decides for itself.
- **`notify`**: whether InOut sends desktop notifications at all (macOS, or Linux through D-Bus). It doesn't change the notices inside InOut or the list of notifications.
- **`notifications.needsYou`**, **`notifications.finished`** and **`notifications.stopped`**: which ones you get. With only `finished` off you hear when a session is stuck but not each time one is done. The weekly suggestions' own notices have no switch here, but go by `notify`, the sound and the quiet time.
- **`notifications.sound`**: `"off"` or one of the Mac's sounds, such as `"Glass"`. macOS shows InOut's notifications as Script Editor's (or terminal-notifier's, with `notifications.click` on), so that needs sounds allowed in System Settings. On Linux any of them is the desktop's message sound.
- **`notifications.quiet`**: a time of day when nothing is sent, such as `"22:00-07:00"`, or `"off"`. It goes by the clock on the wall, so the night the clocks change it still ends at 07:00. It holds for a session that needs you too, and nothing is sent afterwards: the notifications list has what your sessions did, and those that still need you are marked as they always are.
- **`notifications.click`**: clicking a notification brings your terminal to the front and takes InOut to the session it's about. It's for a Mac with [terminal-notifier](https://github.com/julienxx/terminal-notifier) (`brew install terminal-notifier`), as the Mac's own way to show one has nothing behind a click. Turning it on sends one to try. If you don't see it, allow terminal-notifier under Notifications in System Settings: macOS drops its notifications without a word until then, so you'd get none. In Warp the click goes to the pane InOut is in, elsewhere to the terminal's app. It needs an InOut window open.
- **`agent`** and **`model`**: what a new session runs when it, its role and its project don't say (see [docs/agents.md](docs/agents.md)).
- **`reopenTabs`**: whether tabs whose programs were lost (after a Mac restart or a crash) start again when the server starts. Tabs whose programs still run always come back. With it off, those tabs go to Closed tabs instead, so `ctrl+shift+t` or the prefix then `H` brings back any of them, and a float's shell whose program was lost isn't started again either. A tab whose plugin space still runs is started again anyway, so that program isn't stopped.
- **`scrollback`**: how many lines each tab keeps to scroll back through, from 1000 to 100000. A change is for tabs opened from then on, and for every tab once InOut's server restarts.
- **`tokenUse`**: `low` stops what InOut spends of your plan by itself, for when you're near a limit. It's off straight away, and `high` turns it all on again without making up for what was missed. What your own sessions use doesn't change, and that's usually far more. Settings says about how much InOut's own calls come to in a day, once it has counted a full one. On `low`:
  - No session's summary is written, and no quick question's answer card. The last one stays, with the time it was written. "Summary off: token use is low" stands where one is missing, and clicking it opens the setting. `r` in the session's record writes one now.
  - No session is asked its [closing questions](#closing-questions) by itself, even with `askClosingQuestions` on. You can still ask one by hand.
  - Sessions aren't told to record their [loose ends](#loose-ends). Those already recorded still show, and you can still send a session back to finish them.
  - No session is asked to answer your message point by point.
  - A main agent isn't told that a session under it has [a command starting programs without end](#a-command-that-starts-programs-without-end). You still are.
  - The weekly suggestions don't start by themselves, and one InOut had started ends. `inout improve run` still starts one when you run it yourself, and that one carries on.
  - The harness and your standing projects' main agents open without their first message, and wait for yours. A main agent isn't asked to write what its project is about.
  - A session about to change what another has already changed isn't told. Both rows still get their `≈`.
  - A forum post its author marked as able to wait doesn't wake that session, and comes with its next turn however long that is. Other posts still wake the sessions they're for, as they do on `high`.
  - A session that read a forum post since corrected is told in fewer words, without the old ones.
  - Everything you ask for still goes ahead, such as improving a prompt. So does what keeps your work safe: a main agent is still told when a session under it stops part way.
  - A plugin is told the setting, and what it spends is up to whoever wrote it.
- **`askClosingQuestions`**: whether InOut asks quiet sessions their [closing questions](#closing-questions) by itself. It spends your plan, so it's off until you turn it on, and it never asks by itself while `tokenUse` is `low`. That section has what it's reckoned to cost, and what it really cost shows beside the answers when InOut can work it out.
- **`sleepAfterHours`**: how many hours a Claude session can sit idle before InOut ends its Claude to free its memory, up to 168. 0 is never. The tab stays where it is and resumes its conversation when you open it, or when a forum post or an answered decision is for it. One whose git worktree has gone since waits for you to say where it opens. A session never sleeps while it's working, needs you, is flagged or showing, holds something half typed or runs something it started. Nor does a project's main agent.
- **`archiveAfterHours`**: how many hours a project has to be finished and quiet before it archives itself, up to 720. 0 is never. Its tabs stay open, hidden with it, and `u` in Archived brings it back. A repo's own project and standing projects never archive themselves.
- **`harness.freshAfterMinutes`**: how long the harness can sit idle before opening it starts a fresh Claude in its tab, from 0 to 1440. 0 starts it fresh every time it's opened while idle.
- **`contextWindows`**: a model's context window in tokens for the context figure, for example `{"<model id>": 400000}`. A model not listed gets 200k, or 1M for a 1M-context model.
- **`improvements.enabled`**: whether InOut starts a run each week that suggests changes to your instruction files. With it off, `inout improve run --force` still starts one. It's also off after a start while `settings.json` can't be read, or while this setting itself has a mistake in it. A run's session is in the Weekly suggestions project. InOut called that one Weekly improvements before, and renames it as it starts, unless you've renamed it yourself or have had it in `standingProjects`.
- **`improvements.day`** and **`improvements.time`**: when the run is due, in local time. If InOut isn't running then, it starts when InOut next does. With a mistake in one of them, the Weekly suggestions page and `inout improve status` say what it is rather than when the next run is.
- **`improvements.excerpts`**: whether the weekly digest of your Claude transcripts (`inout improve digest`) may quote short redacted lines of what you typed, for the weekly session to read. Off, as it is until you switch it on, the digest has only counts and labels.
- **`autoUpdate`**: whether a released build updates itself. `inout update` works either way.

`tabBarWidth`, from an older InOut, does nothing now. A file that still has it loads as it did.

If InOut starts while `settings.json` can't be read, it neither updates nor archives by itself. The same goes for either one alone when what it's set to can't be read. A project with its own `archiveAfterHours` still goes by that. One whose own can't be read isn't archived, and in the same way its sessions aren't put to sleep while its `sleepAfterHours` can't be read.

### Your own shortcuts

Change a key in Settings, in the Keys group. It has a row for everything InOut and your plugins can do, with its direct key (any time) and its key after the prefix.

1. Go to the row and press `enter`, then the new key. That sets the direct key.
2. For the key after the prefix, press `right` on the row in the list instead of `enter`, then the key. If you're already in the row, `down` then `enter` does it.
3. If nothing else has the key, it's set at once, and it works and shows everywhere straight away.

- **While it waits,** the next key you press is the new one, even one InOut uses. A direct key needs ctrl, alt or cmd, or to be a function key. If a key can't be used, it says why and goes on waiting. `esc` or a click anywhere stops it.
- **If something else has the key,** you're told what, and can use it here, swap the two (when this one has a key to give), press a different key or leave both as they were.
- **You're also asked** when the action would lose another key of its own, and before it takes `ctrl+d` or `ctrl+z`.
- **A key that shells and Claude use** is set, and the row says what your sessions no longer get.
- **To take a key away,** press `enter` on the row, `esc` to stop it waiting, then `backspace`. `up` and `down` go between the row's keys, "Use default" puts them back and `ctrl+z` undoes the last change.
- **The prefix** is "First key of a shortcut" there. It needs ctrl or alt, and you're shown what changes before it does.
- **If you get stuck,** the prefix then `:` always opens the palette, and Settings is in it.

**In `settings.json`,** `keys` is what that writes, by the action's name:

| In `keys` | What it does |
| --- | --- |
| `{"new-tab": "ctrl+n"}` | Gives it another direct key |
| `{"new-tab": ""}` | Leaves it without a direct key |
| `{"forum": "prefix F"}` | Gives it another key after the prefix, in place of the one it had |
| `{"forum": "ctrl+n prefix F"}` | Does both |
| `{"forum": "none prefix F"}` | Takes the direct key away and changes the other |
| `{"forum": "prefix none"}` | Leaves it without a key after the prefix |

- **A direct key that's ordinary typing,** such as `g`, works when it's set in the file, but you can't type it in a session any more, and a notice says so. Modifiers go in any order, and `cmd` works for `super`.
- **A key you take from another action:** the one that has it by default then has none after the prefix until you give it one. It's still in the palette.
- **For a character shift makes,** write the character: `prefix !`, not `prefix shift+1`.
- **Keys you can't have after the prefix:** `:` is always the palette's (unless `:` is the prefix), and the prefix itself and `esc` can't be given to anything. A notice says so, and the action keeps the key it had.
- **Two of yours with the same key:** a notice says which has it. None can be the prefix.

**Action names.** The names are `new-tab`, `new-claude-tab`, `new-agent-tab`, `reopen-tab`, `go-to-needs-you`, `stuck-card`, `stop-programs`, `carry-on-at`, `finish-up`, `start-goes`, `compare-goes`, `save-command`, `usage-budget`, `closing-questions`, `loose-ends`, `tour`, `last-project`, `go-back`, `session-decisions`, `what-it-decides`, `toggle-motion`, `toggle-theme`, `change-layout`, `group-by-stage`, `notifications`, `tab-history`, `next-tab`, `prev-tab`, `next-place`, `prev-place`, `move-tab-earlier`, `move-tab-later`, `go-to-tab-1` to `go-to-tab-9`, `close-tab`, `rename-tab`, `clear-agent-notes`, `reload-tab`, `reload-all-tabs`, `carry-on`, `focus-project`, `leave-focus`, `stop-good-moments`, `copy-mode`, `grab`, `copy-menu`, `rewind`, `pins`, `pin-copied`, `side-view`, `split-pane`, `split-with-last`, `split-with-main`, `new-shell-right`, `new-shell-below`, `new-claude-beside`, `arrange-panes`, `resize-left`, `resize-down`, `resize-up`, `resize-right`, `fill-panel`, `take-out-pane`, `even-panes`, `last-pane`, `swap-pane-previous`, `swap-pane-next`, `previous-session`, `overview`, `catch-up`, `while-away`, `who-waits`, `end-wait`, `palette`, `float`, `global-float`, `zoom`, `help`, `settings`, `project-settings`, `themes`, `reload-settings`, `save-setup`, `load-setup`, `undo-setup`, `harness`, `top-harness`, `project-picker`, `move-tab`, `forum`, `board`, `notes`, `record-float`, `session-timeline`, `improve-prompt`, `project-changes`, `focus-left`, `focus-down`, `focus-up`, `focus-right`, `focus-list`, `detach` and `quit-all`. A plugin command's id (`tally.reset`) works the same way, but it can't take a key InOut has.

### Plugins' own settings

`plugins` holds each plugin's own settings by its id, for example `{"tally": {...}}`. InOut passes a plugin its entry untouched, when it starts and again whenever it changes, so a change applies without a restart. A plugin's value is only shown when the plugin says it's a switch, a number, one of a few choices or a text that may be shown, and it is one. A text that looks like a password isn't shown even then. Anything else could be a password, so Settings, the list of changes and `inout config` say "set, not shown". Changing one starts from an empty box, and `enter` on nothing keeps what it has. A number out of range shows the same way, with what it has to be, and the plugin still gets what's in the file.

### The Settings page

The prefix then `,` (or `ctrl+shift+,`, or "Settings" in the palette) opens Settings, the last tab of the global float before its shells. ⚙ in the bar along the top does too. The same key closes it. So does `esc` from its list: with vim keys on, press it twice, as the first stops the typing.

Its groups are down the left, a group's settings are in the middle, and at the right is the selected one: what it does, its choices, its default, and when a change takes effect if that isn't at once. The ones that change the look have a small picture of what you'll see. In a small window the selected one is under the list, and going into it gives it all the room.

A right click opens Settings on what it's about, in a terminal that passes right clicks on (iTerm2 keeps them for its own menu):

| Right-click | Opens |
|---|---|
| A notification popping up, one in the list, or 🔔 | Notifications |
| A project's name in the projects list | That project's own settings, on its colour |
| A shortcut in the bottom bar | That shortcut, to change its key |

Everything else gets its right clicks as before, a program in a tab included.

Start typing to find a setting, by its name, by what it does, by one of its choices or by its name in `settings.json`. Settings opens with nothing typed, on the setting you were last on, or as you left it when there's something in it you haven't saved. It finds one with a letter wrong or missing too. `esc` clears what you typed. With vim keys on, that's the second `esc`.

| In the list | |
|---|---|
| Letters | Type in the finding line |
| `up` / `down`, `ctrl+k` / `ctrl+j` | Move |
| `left` / `right` | Change the selected one: the next choice, or a step up or down. On a theme, a setup to save or load, a shortcut, a model, a project that's always there or a plugin's setting InOut doesn't know, `right` goes into it |
| `enter` | Go into it. One that's typed (a number, a name, a description) opens its box, ready to type in. In one with choices, letters are keys |
| `tab` / `shift+tab` | The next group or the one before. From what you've found, the group it's in |
| `esc` | With vim keys on, stop typing: `j`, `k`, `gg`, `G`, `ctrl+d` and `ctrl+u` then move, `i`, `a` or `/` types again, and no other letter does anything |

| Inside a setting | |
|---|---|
| Arrows (`hjkl` with vim keys) | Move between its choices. A number changes with `left` and `right` in the list, and with its `‹ ›`. With nothing to choose between, up and down go to the next setting |
| `enter` | Use that choice, or save what's typed. For one that can't be empty, `enter` on an empty box puts it back to the default |
| `shift+enter` | In a description, a new line |
| `tab` | In the empty box of a project's model or description, put it back: the model to your main settings', and the description to one nobody has written, which an agent still can. `enter` there means none |
| `u` | In one with choices, use the default. For any other there's a button |
| `space` | For one with choices to pick from, move Settings to a few rows at the bottom to see the window. `left` and `right` go on changing it, `up` and `down` go to another setting, and `space` or `esc` brings Settings back |
| `esc` | Back to the list. If something's typed and not saved it says so first, and a second `esc` leaves without it. A project's text that's being saved can be left, and if it's refused, it's in its box when you go back. With vim keys on, the first one in a line only stops the typing |

By mouse, a click on a value in the list turns over one that has two choices, and goes into any other. A click on a name only selects it, and one on "3 more" under a list shows more of it. Going anywhere else with something typed asks first, each time it's somewhere new, and closing Settings keeps what's typed. A setting that isn't what InOut comes with has a `*`, each group says how many of those it has, and Changed at the top lists them all. One with a mistake in the file has a `!`, and says what's wrong and on which line.

`ctrl+z` undoes the last change, then the one before it, whichever group it was in and whether it was one of your own settings or a project's. A wide window has the last change along the bottom with an Undo button, and a small one says it in the bottom bar.

- **What counts as one change:** pressing an arrow a few times on one setting, less than five seconds apart, is one.
- **Undoing one alone:** Changed also lists what was changed, by whom and when, and `⏎` on one undoes that one.
- **Changed again since:** if another window, an agent or an edit by hand has changed the setting since, undo leaves it as it is, says so, and offers the one before.
- **While a change is still being saved,** undo does nothing and says so. While a text box is up `ctrl+z` doesn't undo a setting.
- **"Put all back to how InOut comes"** is in Changed too. It asks first, leaves projects' own settings and your plugins' extra ones alone, and one undo brings it all back. A setting whose value isn't kept (see the next line) stays as it is and is named there, and if the file has got one since, nothing is changed and it says which.
- **Never kept:** a value that looks like a password or key isn't kept in the list, and neither is a plugin's text unless the plugin says it may be shown (see Plugins' own settings), so that change can't be undone.

The list is `setting-changes.jsonl` in InOut's state folder, not in `settings.json`. A change goes in it just before it's made, so if InOut is stopped in between you don't lose an undo. A change that was never made is taken out of the list when InOut next starts.

If you close the window while another InOut is saving settings, it waits up to 10 seconds to save yours, says so, and tells you if it couldn't.

Each change is written to `settings.json` straight away and applied in every window. Only that setting changes: the file's order and anything InOut doesn't know stay as they are. Putting one back takes it out of the file.

- **A change that can't be saved** says why beside the setting, and the old value comes back. A number out of range is refused, and so is a change that would put a mistake in the file.
- **A `settings.json` that doesn't parse** is never written. Settings shows what InOut is using and says why.
- **Shortcuts,** the prefix among them, are in the Keys group: see [Your own shortcuts](#your-own-shortcuts).
- **To see the file itself,** click "In settings.json" at the foot of a setting, where there's room for it, and it opens in the `edit` program as a new tab. No letter opens it. You don't have to: every setting can be changed in Settings. "Reload settings" in the palette applies a hand edit at once.
- **Leaving:** closing Settings keeps what you were typing, and going to another setting asks before it drops it. Once `esc` has closed Settings, another within half a second is dropped, so that one too many doesn't stop a session.
- **"How much a model can hold"** has a row for each model your open and recently closed sessions used, and each in the file. Pick 200,000 or 1,000,000 tokens, type a size such as `400k` or `2M`, or let InOut work it out. "Another model" takes one that isn't listed.
- **"Projects that are always there"** has a row for each project and one to add another, with its name, folder, role and first message. `home`, and anything else InOut doesn't show, stays in the file as it was.
- **In both,** `tab` goes to the next box or button, `enter` saves, and `esc` leaves, asking first if something isn't saved. One with a mistake in the file has its own `!`, and is put right there.
- **Each plugin** has its settings under its name. What it has in the file but doesn't declare is there too, as "set, not shown": type a new one or take it out. "Set something not listed" is for a setting only the plugin's instructions name. What's kept for a plugin that isn't installed is under its id.

"Switch with light and dark mode", beside Theme, makes `theme` a pair. Your theme goes on the side it's like, with the last one you used on the other, and each side then has its own row. Off, it's the theme that's showing.

### Asking an agent to change a setting

Tell any session what you want: "make my theme Nord", "no notifications after ten", "put sessions to sleep after a day". It changes the setting with the `settings` tool or `inout settings`, it applies as if you'd done it on the settings page, and the change is in the same list, with the session's name. "Undo that" puts it back, and so does `ctrl+z` on the settings page. An agent can also undo a change you made, but only when it gives that change's id.

These ask you first, in a box in InOut's window with the old value and the new one, because they stop agents doing something, decide which programs run, let an agent do more, send more to a model, could leave you without your shortcuts, or could hide a session that's stuck on you: `whenStuck`, `stopPkill`, `stopServerCopies`, `shell`, `view`, `edit`, `agent`, `plugins`, `standingProjects`, `autoUpdate`, `improvements.enabled`, `improvements.excerpts`, `askClosingQuestions`, `tokenUse` (unless to `low`), `prefix` and `keys`. Undoing one asks as well. With no window open the agent is told so and nothing changes. The box guards against a mistake or an agent that has been misled. An agent that can run commands runs as you, so it could still edit the file itself.

"Put all my settings back as InOut comes" is one change, asked about once and undone by one id (`inout settings all --clear`). A setting whose value isn't kept for undo stays, and the agent says which.

"Make me a warmer Nord" works too. An agent can make a theme from another, and change, rename or delete one of yours, with the `themes` tool. Each can be undone, InOut's own themes never change, and you aren't asked first. "Show me the light one" flips a light and dark pair until the computer next changes.

A list or a table, such as `edit` or `keys`, is given whole, so an agent reads what's there first. A value that looks like a password or key isn't shown to the agent, and changing one can't be undone, which the box says. An always-there project's prompt that has a word like password, key or token in it isn't shown either, as InOut can't tell which words are the password. The agent can't write over it by giving back what it was shown or leaving it out.

A plugin may keep a password under any name, so an agent only sees a plugin's setting when the plugin says it's a switch, a number, one of a list of choices or a text that may be shown. Any other is "set, not shown", and changing one can't be undone, as the old text isn't kept. The box says so, and how long the new text is: `v` shows it, there only, and `v` again hides it.

### Moving a setup to another computer

`inout config save` writes your setup to `~/inout-setup.json`, or to a file you name: your settings, your own themes and agents, and the roles you wrote or changed. Copy it to the other computer and run `inout config load <file>` there. It shows each thing that would change with what it is now, what the file could start or tell Claude to do, and what doesn't fit that computer, and changes nothing until you say yes. `inout config undo` puts back what was there, and run again it brings the loaded setup back. Settings has all three under Setup, and the palette opens each there: "Save this setup to a file", "Load a setup from a file" and "Undo the last setup loaded". Loading and undoing show there what they would do, and `y` does it only once you've been to the end of that. `r` shows any roles in full.

- Loading joins. The file wins where both computers have something, one key, one plugin setting and one standing project at a time, and what only that computer has stays.
- Settings you never changed aren't in the file, so each computer keeps its own default shell and editor.
- What doesn't fit is left as it is there: a program or plugin that isn't installed, a standing project whose folder or role isn't there, a role for an agent that isn't there, or something that InOut is too old to know.
- An agent of yours whose program isn't installed there is loaded, and `load` says so, but new sessions keep the agent that computer has. One that would stop an agent that works there now is left out. The default model goes with the default agent: if one is left out, so is the other.
- Projects, sessions, notes, history, projects' own settings and which plugins are installed aren't in it. Nor is anything that looks like a password, key or token, or a plugin's value that Settings doesn't show, all of which `save` names. What was left out stays as it is on the computer you load the file on. An always-there project is saved without its prompt when that has a word like password, key or token in it. The file has its name under `promptsLeftOut`, and loading it keeps the prompt that computer has. An InOut from before this says it can't read such a file. The check for passwords can miss one outside a plugin's settings, so read the file before you give it to anyone.
- A setup can name programs to start, agents included, and hold roles, which tell an agent what to do. Only load one from someone you trust. A theme on its own can only set colours: copy and paste one from the list of themes instead.
- Without a terminal to ask on, `load` only shows what it would do.

What was there before a load is kept in `setups/` in the state folder.

If you keep `~/.config` in a dotfiles repo, that works too: `settings.json` and the files in `themes/`, `agents/` and `roles/` can be links, and InOut writes through them. Leave `inout.sock` out of the repo. Changes then go both ways, without the checks above.

State is in `~/.local/share/inout/` (or `$INOUT_STATE_DIR`), such as `tabs.json`, `repos.json` (each repo's colour, called `projects.json` before projects and moved on first start), `work.json` (every project), a `projects/` folder with each project's own folder, a `harness/` folder (the harness's working folder, with `memory.md` and `memory-ended.md`), `notifications.json` (the notification list's history), `closed.json` (the recently closed tabs), `steps-said.json` (how much each project and session decided when InOut last heard), `plugin-calls.json` (when each plugin began calling for you on a tab), `tab-record.jsonl` (every tab that opened or closed), `tabs-copies/` (dated copies of `tabs.json`), `app.json` (what's folded in the lists, whether sessions are grouped by stage, which notifications you've read, and the last dark and light themes), `theme-side.json` (which theme of a light and dark pair shows), `server.log`, `app.log`, a `perf/` folder with the log of slow moments (see When it's slow), a `plugin-<id>.log` per plugin, a `holders/` folder with one holder per tab, a `bin/` folder with the small program that holds a tab (the server writes it from inside `inout`, tries it, and deletes other builds'), a `zsh/` folder with the lines InOut starts zsh with, a `side/` folder with each session's side view, `splits.json` (the splits, while there are any), `finishing.json` (the sessions asked to finish up and stop, while there are any), and a `pins/` folder with the text of each pin open in a space tab. The server's socket is `inout.sock` in the config folder, and roles are in its `roles/` folder.

### Carrying a project out

`inout project export "Recipe app"` writes a project to `~/recipe-app-project`, or to a folder you name: files you can read, search and keep without InOut.

| In the folder | What it is |
|---|---|
| `brief.md` | What the project is for, its repo and its own settings |
| `notes.md` | The project's notes |
| `forum.md`, `board.md` | Every post and card |
| `decisions.md` | Each decision, what was chosen and why |
| `sessions/` | A page for each session: what it was for, where it got to, its plan and its branch |
| `files/` | The project's other markdown, such as its plan and briefs |
| `data/` | The same again as JSON, for programs |

- **It takes out what looks like a password, key or token**, with the check `inout config save` uses, and says where each was. It can miss one, so read the folder through before you give it to anyone. It can also take ordinary words for one, mostly in writing about tokens, and a line with something like `key=value` or `--auth basic` in it can go whole. What's after "credentials:" goes to the end of its line. The project itself isn't changed.
- **Not in it:** the conversations, saved commands, files that aren't markdown, links to other files, and where things were on this computer. The output and the folder's `README.md` list what was left out. Your own notes about the project are only in it with `--my-notes`.
- **A session is in the project it's in now.** One that was moved to another project, or whose conversation was carried on in one, takes its account and all its decisions there, those from before too. A git repo inside the project's folder isn't the project's, so it's left out.
- **It's written to a new or empty folder**, and not inside a git repo, where it could be pushed with everything else (your home folder can be one). Nor is it written in a folder InOut or the decisions pane keeps things in. InOut never sends it anywhere.

InOut can't make a project from one.

### A project's own settings

The prefix then `.` opens the settings of the project you're in, and so do `.` on its row in the projects list, a click on its name at the top of the sessions list, and "Open ...'s project settings" in the palette. It's Settings again, on the last group, This project, and the same keys work. What the project has of its own is first, with a `*`, and then what it has from the main settings. Beside each is where its value comes from, and for one of its own what it would be without it: "Use main settings", or `u` inside the setting, goes back to that. `enter` on a box you haven't changed saves nothing.

| Setting | What it is | When it's left out |
| --- | --- | --- |
| Name | What the project is called. A repo's own project is named after the repo's folder and can't be renamed | It always has one |
| What it's for (`about`) | A sentence or two on what the project is for, at most 500 characters. `enter` opens a box for it, where `shift+enter` is a new line and `enter` saves | "No description yet" |
| Colour (`colour`) | The project's colour, as `"#rrggbb"`: `←`/`→` go through a few, and `enter` mixes another: type it, or turn the dials for hue, lightness and strength under the rows (`←`/`→` turn, `tab` goes to the next, or click). A `▪` goes before the project in the projects list, and its name at the top of the sessions list takes the colour. On a repo's own project it colours the heading. It's adjusted to read in the theme you have, and the page says when it's like the colour of a state, such as needs you | It looks as it did |
| Git repo | The repo it's under in the projects list: type a repo's name or any folder in it | The one its sessions are in |
| Agent for new sessions (`agent`) | The id of the agent its new sessions run, for example `"codex"`, unless their role says. Harnesses always run Claude | The one in your `settings.json`, else `claude` |
| Model for new sessions (`model`) | That agent's model. `""` is the agent's own default | The one in your `settings.json`, unless the project has an agent of its own |
| Desktop notifications (`notify`) | Whether its sessions send desktop notifications. On here, they send even when the main setting is off | The one in your `settings.json` |
| Put sessions to sleep (`sleepAfterHours`) | How long one of its sessions sits idle before it sleeps, 0 to 168 hours. `0` is never | The one in your `settings.json` |
| Archive projects (`archiveAfterHours`) | How long it has to be finished and quiet before it archives itself, 0 to 720 hours. `0` is never. A repo's own project and standing ones never do | The one in your `settings.json` |
| When a session is stuck on you (`whenStuck`) | `"notification"`, `"card"` or `"box"` (see [How much a session decides](#how-much-a-session-decides)). A session can have its own | The one in your `settings.json` |
| Stop project at % of account usage (`weekBudget`) | Its sessions stop once this much of your weekly Claude usage is gone, 1 to 100. `0` is never, so no budget (see [A usage budget](#a-usage-budget)) | Never |
| How to stop at that usage (`weekBudgetStop`) | `"finish"` has each session finish its step, commit and leave a file, starting 2% before. `"now"` pauses each where it is | `"finish"` |

What's set here is kept in a `settings.json` in the project's own folder (the one `project_path` gives), with only what differs from yours, and a click on "In this project's settings.json" at the foot of one opens it. The name and repo aren't in it: they're the project's own record, the same as a rename in the projects list or `project_set_repo` changes. The top level isn't a project, so there the prefix then `.` opens the main settings and says so. A repo with no project of its own has no settings either.

`about` is what a project is for, true for its whole life, and never how far it has got. The sessions list has it under the project's name, with what the main agent is doing now under that, quieter (`Now: prefix s being fixed after review`). It's also beside the project in the project picker, under the list for a project in the palette, and on its main agent's card in the Overview. Each session in the project is told it when it starts. `project_create` takes it, for a project that has none. When a project has none, InOut asks its main agent to write one, once, along with the next prompt it gets. If you've written one by the time it answers, yours stays. Tell an agent to change it and it does. Setting it to `""` keeps it empty, and then nothing asks. A main agent that was already running when you updated InOut hasn't the `settings` tool, and reloading its tab doesn't give it one. It's asked once it has been started again: closed and reopened, or woken after sleeping.

Any session in the project can change them for you with the `settings` tool or `inout settings`, and any main agent can in every project: "make this project's colour green", "stop notifications from the kitchen timer project". The answer has the change's id, which puts the old value back. A change to the usage budget may ask you first, and so does one from a session outside the project. Changing the agent takes out the model chosen for the old one. You can edit the file by hand too: the server looks at it every few seconds. Any other setting there is ignored with a notice, `shell`, `view` and `edit` above all, because agents can write to that folder and those run commands. A bad value costs only itself. While the file isn't JSON, the project keeps the settings it had, or after a restart of InOut's server follows yours. An archived project keeps its settings.

## Commands

The ones you'd run yourself. `inout help <command>` has each one's flags. What Claude runs is in Commands for Claude.

| Command | What it does |
| --- | --- |
| `inout` | Opens the window |
| `inout restart` | Swaps a running server for the installed build. Tabs carry on |
| `inout version` | Prints the version |
| `inout keys` | Shows what key names the terminal sends for each key you press, which is useful for `keys` in settings |
| `inout config save`, `load`, `undo` | Move your setup to another computer (see Moving a setup to another computer) |
| `inout project export` | Write a project to a plain folder (see Carrying a project out) |
| `inout setup` | Sets up Claude Code, or says which other agents it found, and on Linux emoji and copying. `--uninstall` takes Claude Code's part out and `--undo-emoji-font` the emoji one. `inout install-claude` is another name for it |
| `inout update` | Installs a new release. `--check` only looks, and `--undo` goes back to the build before |
| `inout plugin install`, `list`, `remove`, `off`, `on`, `doctor` | Manage plugins (see Plugins) |
| `inout perf` | Says when InOut was slow, and why (see When it's slow) |
| `inout improve` | Keeps the history of your instruction files and handles the weekly suggestions: `commit`, `diff`, `apply`, `digest`, `run`, `ready` and `status` |
| `inout help` | Lists every command, or one command's flags |

## When it's slow

`inout perf` says when InOut was slow in the last hour and what it's put down to. For a time, give one: `inout perf 15:00` looks at a quarter of an hour on each side of it, `--for 2h` at more, and `--days 3` at the last three days.

```
15:02 to 15:05: Keys took up to 180 ms. InOut was kept waiting while the computer was swapping, 41 MB a second in and 12 out.
```

It tells apart InOut's window, InOut's server, a computer with too much to do, one short of memory, a slow program in the tab and a terminal that is slow or has stopped reading, as one can while the screen is off. The program in the tab is only blamed when nothing in InOut's window or server was slow, and it can also be the program that holds the tab, which the log knows nothing of, or a server that was stopped for a second or two, which the log can miss. A click or a scroll with nothing new from the program for a second or more is counted apart, as programs ignore many of them. After the words come the figures, with keys while the computer was swapping kept apart from the rest. It can't see a key before it reaches InOut, or what the terminal does with a drawing once it has it.

A Claude told that InOut is slow, or was at some time, should run `inout perf <time> --json`. Each slow moment in it has a `cause` (`inout`, `server`, `memory`, `busy`, `program`, `terminal`, `starting` when the computer, or the shell that became InOut, was slow to start it, or `not known`), a `why`, what InOut used of the processor, `tab`, the sort of tab it went to (`claude`, `codex`, `shell` or `other`), and `mac`, with how much was going in and out of swap at the time. `cutShort` says the next key or click came before that one was on screen. The clicks and scrolls counted apart are under `nothing`.

The log is always kept, in `perf/` in the state folder, for 7 days or 8 MB. It has kinds, counts, sizes and times, the sort of tab a slow key went to among them, and nothing you typed, saw or named. `INOUT_PERF_LOG=off` in the environment InOut starts in turns it off.

When memory has been very short for a while, a toast says so and what would free the most: the sessions idle for two hours or more, or the biggest other program. For sessions it points to `x` in the [Overview](#overview), which lists those ready to close. It comes at most every four hours while InOut's server runs, and `memoryNotice` turns it off.

### A command that starts programs without end

A script that calls itself by mistake can start thousands of programs in a few minutes. Then the computer refuses to start any more, in any tab, and the session can't be reached as it's still inside that command. So InOut warns you well before:

- **The red line:** the bottom bar says which session it is and how many programs it has, such as "✗ 612 programs running in till", over a float and with focus mode on too. It stays until they've gone.
- **`ctrl+shift+g`** (or the prefix then `g`) goes to that session, before anything else that needs you.
- **The prefix then `k`** asks whether to stop the command, by its name, and a yes ends that one and everything it started. If it isn't running any more by then, nothing is stopped. The session's Claude or shell carries on, and so does whatever else it started. InOut never stops anything by itself. A Claude whose command you stop is told so with that command's result, in about 40 tokens and with `tokenUse` on `low` too, as otherwise it only sees that the command failed and may run it again.
- **A desktop notification** comes once, if you have those on, and not again for that session within ten minutes. When there may be no room left for the program that shows it, InOut asks the terminal to show it instead, which iTerm2, Ghostty and Warp can do.
- **The project's main agent** is told once, in the forum, unless `tokenUse` is `low`.

500 programs in one session is too many, seen on two looks two seconds apart, or 1,000 on one. The most a real one came to when it was measured was 177, with `make -j64`. A computer that allows fewer than 2,000 warns at a quarter of what it allows, and never at fewer than 200. The looks cost next to nothing: every two seconds InOut asks only how many programs there are, and which they are when that has gone up by a hundred.

Sometimes InOut can't tell what to stop, and then it warns without the key to:

- **A command that starts others and ends at once** leaves nothing to say which session it came from. All there is to go by is the folder they run in, so the line names that and each session with an agent there: "✗ 612 programs running in till, maybe from 1B1 or 1B2". They could also be from another app. When no session's agent works in that folder it gives the folder and the program's name alone: "✗ 612 programs running in till: sh loop.sh". An app's own programs aren't counted for that, as a browser can have hundreds.
- **Many small commands** rather than one big one, such as a loop typed straight into a shell. Go there and press `ctrl+c`.

## What's coming

The roadmap is at `docs/roadmap.md`. The floatterm stays the reference for what's coming.
