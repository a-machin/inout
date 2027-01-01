# Sessions

What a Claude session shows, and what you can do with one.

## Claude in a tab

A Claude tab is one opened with the prefix (`ctrl+b`) then `c`, or a tab where you start `claude` from its shell. Claude Code's hooks tell InOut what Claude is doing (`inout setup` sets them up), and its row in the sessions list shows it at the right:

| At the right | Means |
| --- | --- |
| `●` | Claude needs you: a permission prompt or a question. It shows as soon as the prompt does and goes once it's answered. A Claude Code too old to say so itself shows about six seconds after the prompt, and typing in its tab sets it back to working. One that [asked in its reply](#a-question-in-a-reply) waits for your answer there |
| `◌4m` | Working, and for how long |
| `✗` | Stopped part way through: a request failed or it reached a usage limit. The Session block says which (`✗ stopped: usage limit until 9pm`) |
| `‖` | Paused: you stopped it with `esc` |
| `◷38m` | Its turn is over and it's waiting for something, which InOut wakes it for (see [Waiting for a thing](#waiting-for-a-thing)) |
| `✓` | Finished its turn |
| `✦` | It flagged itself for you (see [Notifications](#notifications)) |
| `◆` | It's waiting for you to answer a decision. A number after it is how many. When they're all one session's and none holds it up, only its row counts them, and [the project's summary](projects.md#the-projects-summary) does while that row is folded away |

Other marks: `↻` before a name is a tab on an older build of InOut, `✎` is a session with a note of its own, `◧` is a tab in a split, and `◫` in a session's title is a side view that isn't showing.

`≈2` at the right means this session and the one numbered 2 both have unmerged changes in the same place: the same function in a Go file, or lines within 3 of each other in any file. It's only `≈` when the other is in another project. The first of the two to edit there is told by InOut as it does, once for each file, and its edit goes ahead. While [token use](settings.md#settings-and-state) is low neither is told, and the Session block says so. Only Claude sessions open in InOut, each in its own worktree of the same repo, are compared. The mark goes once one is merged into the repo's main branch, or closed.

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

The Session block, under the sessions list, is a line or two on the open session, or on a harness while its row is highlighted: what it's doing, its step of how many, and how full its context is (`◌ working 9m · context 24%`), which is left out when it doesn't fit, as the session's row has it. A question or a flag shows whole. With nothing asked, it also says when your budget has stopped the project (`The week is at 85%. Stopped by your budget.`) and when its sessions carry on (`Carrying on at 23:00`). When it's the only one in its project, [the project's summary](projects.md#the-projects-summary) says what it's doing and the block doesn't say it again.

Click the block, or go down to it from the end of the list, and it opens to say the rest. The prefix then `'` keeps it open for every session, and again closes it. Open, it has:

- its state in words, with the tool it's running (`◌ working 2m · Edit text.go`)
- how far its work has got and why (`Building: 3 files not committed, changed since its last tests`)
- which session has unmerged changes in the same place, with the file and function (`≈ Same function as 2 Photo upload`)
- what it's for, and what it's doing now or the question it's asking
- how far through its plan it is, with the steps themselves (cut to the ones round the current step when the column is short)
- the notes Claude has left, and how full its context is
- once it has finished, what's known of the tests that failed in its last run of `scripts/test` (`Tests at 14:02: TestSaveDraft failed, and passes without its change`)

Open, it takes up to three eighths of the column, and up to half while it has the keys. A flag's text stays in it after you open the session, until you type there. Its links and branch are in Claude's record.

Send a message with 3 to 20 separate things in it (numbered, or a line each starting with `-`) and the block keeps them as a list: "You said 5 things · 1 no answer · 4 done", then the ones not settled. The session is asked to answer each by its number, and InOut reads the answers from its reply. A point is only done when the reply says "done" or "answered" by its number, so one answered in other words shows as no answer. `p` on the block, or a click on the line, opens them in full with what the session said of each: `m` shows your whole message, `x` dismisses a point and `X` all of that message's. `?1` on the session's row means it finished with one of them unanswered, and goes with your next message. Points not settled stay until they are or you dismiss them. Messages with no list, or with more than 20 things, and what agents type aren't tracked. While token use is low the session isn't asked, so a point it doesn't happen to answer by number shows as "not matched". Asking takes about 90 tokens when your message has its own numbers. Without them the session is given some, which takes about 125 for 3 points and 340 for 20.

After going to what needs you, the bottom bar offers the way back to where you started (the prefix then `G`, or click it), and a click on `● n waiting` goes to the next one. The `+new` at the right of the SESSIONS heading opens a new shell when clicked; a click elsewhere on the heading folds the list. Purple always means you, and it climbs: a session that needs you marks its project's row purple too, and its repo's heading while the repo is folded.

Only the Claude started in the tab changes its state. A `claude -p` or subagent that Claude runs is left out.

When Claude's sign-in expires every session stops, each at its next request. InOut says so once for all of them: a toast, one notification half a minute after the first ("Signed out: 6 sessions stopped so far. Type /login in one, then "Carry on stopped sessions" in the palette") and one row in Notifications, which opens the first that stopped. Type `/login` in any one session, then pick "Carry on stopped sessions" in the palette, or ask a session that's working to do it and press `y` when InOut asks. It types "carry on" into every session that stopped for this, in every project, main agents included, and says how many. One where something is half typed, or that isn't at its prompt box, is left alone and named, with its project when another session has the same name. The palette only has it while there are some.

A usage limit is said once too, with when it lifts: "Usage limit until 6:30pm: 8 sessions stopped so far. They should carry on by themselves then". Claude Code starts them again itself, usually within two minutes. It doesn't for one that was restarted while it waited. Any still stopped three minutes after the limit lifts are said as that in Notifications, and "Carry on stopped sessions" starts them.

### Notifications

When Claude is actually stuck on you (a question it needs answered, something held for your OK, something only you can do, a failure it can't fix) it runs `inout look "<what it is>"` and the session turns purple with a `✦`, and a toast shows that line. Going to the session shows the line in a toast at the top right for 6 s, and nothing calls out about it after that. It goes on counting as needing you, with its `✦`, until you answer, it's settled or you [dismiss its card](#a-session-stuck-on-you). If you're already on it, you just get the toast. A session clears its own flag with `inout look --clear` once it's settled some other way, and a main agent can clear one on any session. Claude is told not to flag progress updates, status reports or work still running in the background.

When Claude wants to show you a file (a plan to approve, say) it runs `inout offer <file>` rather than opening it itself. On the tab you get a pop-up over the dimmed screen with `v` View, `e` Edit, `y` Copy full path and `n` Don't open (Esc is `n`). Keys do nothing for its first 0.4 s, and one that another follows within just over half a second picks nothing, so you can't pick something while typing. A plugin's pop-up is the same. View and Edit open the file in a new tab after this one, with the `view` and `edit` settings. An offer from a session you're not on waits until you go there.

When another session needs you, flags itself or finishes, a toast shows at the top right of the terminal for 4 s: a purple edge, the session's name with what happened, and the message under it. It doesn't dim anything or take keys. A click on it goes there. Plugins' toasts look the same, titled with the plugin's name. `ctrl+shift+g` (or the prefix then `g`) goes to the toast's session while one shows, otherwise round the sessions that need you, longest wait first, other than the one you're on. A Claude waiting in a float's shell is one of them, and opens in that float. The Everything block lists them all, longest waiting first. Opening InOut goes straight to the session that's been waiting longest, or to the main harness when none is.

When an agent opens a session, a tab or a project, the bottom bar says "just opened Photo prototype" for a minute, or until you've been there. With nothing waiting on you, `ctrl+shift+g` (or the prefix then `g`) goes there, and the prefix then `G` comes back. When agents have opened several, it says how many ("just opened 6 sessions in Recipe app") and the key lists them to pick from, newest first. While something needs you the key goes there instead, and the line has no key, but a click on it still works. The palette has it as its first row too, one up from where the highlight starts. Tabs you open yourself aren't in it.

When you ask an agent to take you somewhere and you're still typing six seconds later, your window stays where it is and the bottom bar offers it: "Builder wants to show you Bakery's board". `ctrl+shift+g` goes there when you're ready, even while sessions are waiting on you: press it again for those. Only the newest offer is kept, for five minutes, or until you've been there or the tab closes.

**Focus mode** keeps the window to one project. "Focus on this project, hide others" in the palette turns it on for the project you're in: the other projects' rows and counts go, and so do their toasts, their entries in Notifications and their desktop notifications. Their sessions carry on working, and one that stops with an error is held back too. The project's own sessions show and ask as ever. While it's on the bottom bar says "Focus mode: Recipe app", with how many sessions elsewhere need you. A project its budget has stopped counts as one of them: "2 need you elsewhere (1 budget stop)". "Leave focus mode, show every project" in the palette, or a click on that, turns it off and lists the sessions in other projects that asked for you meanwhile: those still waiting, with for how long, then a session of each project its budget stopped, then those that no longer wait. One that has closed since is only in Notifications. Enter on one goes there. A new window opens in the focused project, and InOut never moves the window by itself onto a session elsewhere that's waiting for you, as arriving there would put its flag out. The palette, Find and Overview still have every project, as you open those to look for something. You can also ask any session to turn it on or off. It's for every window, and lasts until you leave it or InOut's server restarts. A failed sign-in or a usage limit still says so, as it stops this project too.

**A good moment to get up.** When sessions are working and nothing has needed you for 25 minutes, a grey line in the empty part of the bottom bar says "Nothing has needed you for 25 minutes. A good moment to get up". Needing you is a question, a flag, a decision still open, a session that stopped on an error, a budget reached, or your own last message not answered yet, in any project. It comes at most once an hour, once you've pressed nothing for 3 minutes. It goes at your next key or click, when something needs you, or after 5 minutes. If you've pressed nothing for 10 minutes it takes you to have been away, and doesn't come in the first half hour you're back. Where it doesn't fit beside the keys along the bottom, as in an 80 column window, only the key that lists the others stays until it goes. Where the bar is still too full it isn't there. It doesn't say how long you have, as InOut can't tell that well enough, and it makes no sound: [desktop notifications](#notifications) tell you when a session needs you. A click on it stops it until 4 the next morning, and so does "Stop saying when to get up today" in the palette. `goodMoments` in Settings turns it off for good. It uses no tokens.

To go back to one you missed, press the prefix then `N`, or take "Notifications" in the palette, or click the 🔔 button along the top. It opens the global float on its Notifications tab: today's notifications in two groups, NEEDS YOU and SINCE YOU LOOKED. A row has a symbol for what happened, the session and its project, what it said, and when. Forum posts are folded into one row for each forum.

The arrows move, `enter` or a click goes to the row's session, and `esc` or the prefix then `N` again closes the float. `ctrl+shift+g` while it shows goes to the top unread one that needs you. A session that has closed says so.

An entry counts as read once you've been to its session, and the 🔔 button counts the unread ones. With the buttons along the top off, or in a window under 28 rows, a 🔔 row shows in the Everything block instead when something is new.

The global float has a Decisions tab after Notifications, unless you've turned the decisions plugin off (`inout plugin off decisions`): the ◆ row in the Everything block and the prefix then `D` open it, and `D` does from the decisions strip that `ctrl+shift+d` opens. It's where you read and answer what your sessions have asked, and its row says how many are waiting. Pick an option with its number and press `enter` to send it. `u` takes an answer back for a few seconds, `t` asks Claude about the decision, and `esc` goes back. [The Decisions page](../internal/builtin/decisions/README.md) has every key. An answer you've half typed is still there when you come back.

The prefix then `I` (or "Weekly suggestions" in the palette) opens the global float on what the latest weekly run suggests changing in your instruction files (CLAUDE.md, skills, memory, roles and settings): a short summary, then a diff. The up and down arrows move between changes, and with shift between files (with vim keys on, `j` and `k`, and `J` and `K`, do too). `a` accepts a change and `r` rejects it, `A` and `R` do the rest of the file, and `E` accepts everything left except changes that can run something on your machine: either settings file, a skill's scripts, and a skill's hooks or allowed tools. When the session brings back something on lines where you rejected a change before, it says so, and only `a` accepts it. These only mark: `enter` then `y` writes the accepted ones to your files as one commit. `s` goes to the session that made the changes, which knows the one you were on, and `ctrl+|` comes back. While the weekly run is off, the tab and the notice when a run finishes say so, and `M` in the tab turns it on once you've said yes.

The prefix then `H` (or "Closed tabs" in the palette) lists the tabs that closed lately in a pop-up at the top of the terminal, newest first: when each closed (the time today, "yesterday", else the day and month), its emoji and name, and its folder. The arrows (or `j`/`k` with vim on) move, `enter` or a click reopens that tab and closes the list, and `esc`, the prefix then `H` again, or a click outside closes it. With none it says "No closed tabs". See [Closed tabs](window.md#closed-tabs) for what comes back.

When no window is on the tab, or InOut is behind another app, a session that needs you, finishes or stops unexpectedly also sends a notification to the Mac (or the Linux desktop), whether or not InOut is open. Its title has the session's project. One that needs you has asked something, flagged its tab, or is held up on a decision. A question box or a permission prompt always sends one. A flag, a decision and a question in a reply within ten seconds of each other send one between them, and finishing just after either doesn't add another. A second decision while the first is still open doesn't either. A Claude tab that closes with its Claude sends one even with a window on it. `notifications` says which of these you get, with what sound, when it's quiet and whether clicking one goes to its session, and "Desktop notifications" off in Settings stops them, except for a project with its own set to on.

### Links

The prefix then `l` (or "Links" in the palette) lists every link that has appeared in the tab you're on, in the same kind of pop-up, newest first: web links, pull requests (GitHub, GitHub Enterprise and GitLab, on any host), claude.ai artifacts, and files that exist.

- **Where they come from:** the tab's scrollback, and in a Claude tab Claude's transcript too, so a pull request URL that only showed in a collapsed tool result is there. File paths come from the scrollback (in a shell, files in grep output count if they exist) and, in a Claude tab, from what you or Claude wrote in the transcript, not from its tool results.
- **Opening one:** `enter` or a click opens a web link in the browser, and a file in your editor (the `edit` setting, else `$EDITOR`, else `vi`) at its line if the editor takes one, in a `File` float over the terminal. `enter` on the file already open there just shows it, and another file replaces it.

Typing searches the list as you go, on the text each row shows (a pull request shows as `o/r #41`), ignoring case, and backspace widens it again. `tab` and `shift+tab` switch between All, URLs (web links, pull requests and artifacts) and Files, shown in the box's bottom edge. Esc clears what you've typed, and a second Esc closes the list. Since letters type, the arrows move (and `ctrl+n` down), even with vim on.

`ctrl+p` on the highlighted link, or clicking the 📌 at the right of its row, pins it to the top of the list in the accent colour, and the same again unpins it. Pins survive restarts and stay after the link has scrolled away. In a Claude tab they belong to the Claude session, otherwise to the tab. A pin made in a tab before Claude started there belongs to the tab, so once Claude runs the list shows the session's pins instead and that pin can seem to vanish until Claude leaves. Claude's record keeps its own links section of tickets and pull requests, as before.

### Typing to Claude, and questions as it starts

In Claude's prompt box, use Claude Code's own vim mode (its `editorMode` setting set to `"vim"`, which `/vim` turns on and off). InOut passes the keys straight through and draws no editor over it.

A session InOut started can also stop at a question before it does anything, such as whether you trust the repo, or to sign in. It needs you too, within about 10 seconds, and its row says what it asks. InOut never answers it. A `claude` you typed in a shell yourself isn't marked until it has started.

### A session stuck on you

When a session that works by itself can't go on without you, a card says so at the top left of the window, over whatever is there: which session, what it's working on and what it's stuck on. It stays until you answer, dismiss it or it's settled some other way, and it's still there after InOut restarts. It never takes the keyboard. If you're typing on a line it would cover, it goes to the bottom left. It's never over the palette, a tour, the two sliders or a session's loose ends: with no corner clear of them it waits until they've closed. Nor is it over Catch me up or the overview for a session they list as needing you: its row says what the card would have, as far as it fits. The corner still says when a session gets stuck while you're there. A corner message with the same flag or decision isn't shown as well, nor one for a question the session ends that reply with, or for it finishing then.

A session brings one when it flags its tab, or when a decision that blocks it waits for you. A finished turn, a permission question, a question in a reply or a decision it's carrying on without doesn't. Nor does the session you're looking at. One you prompted yourself in the last 5 minutes has its card after that, if it's still stuck.

`ctrl+shift+g` goes to the session, and to the decision if that's what it is. The prefix then `j` gives the card the keys: `g` goes there, `x` dismisses it, `n` and `p` step through several, and `esc` gives the keys back. With the mouse, click the card to go, `×` to dismiss it, or `+2 more ›` for the next. Dismissing answers nothing. A flag stops counting as needing you, once you've been to the session, and the same question in the same words brings no second card. A decision goes on waiting in the decisions pane, and its session with it. Your next message to the session answers what it flagged, and so does picking an answer in its question box, or pressing Enter in the tab of an agent that isn't Claude or of a shell. With no card to dismiss, on `"notification"`, a flag counts until you do one of those or the session clears it. A command like `/model` doesn't. Set `whenStuck` to `"notification"` for no cards, or to `"box"` for a popup box.

### How much a session decides

Each project says how much its sessions decide without you, and how they tell you when they're stuck. Both are set for the project, and every session in it follows them unless you give one its own.

They're on screen as buttons in two places:

- **At the top of the sessions list**, under what the project is about: `Decides: easy · Tells you: card`, which opens two sliders, and `Project settings`, which opens the project's settings page.
- **In the bottom border of the decisions strip**, under every session in the project and with nothing waiting too, and of the Decisions tab for the one you're looking at there: `Project decides:` with the slider's stops. Click a stop to move the project's. `Tells you: card` and `Change` open the sliders, and `Project settings` the settings page. With less room it says less.

If the session you're in has its own, the line says so: `this session: everything it can`. Click that to change it. Under a project's main agent it also says how many sessions have their own, such as "2 have their own".

The prefix then `U`, or "How much sessions decide" in the palette, opens the sliders on the whole project, and `tab` in there goes to just this session. For a session in no project, the line and the sliders are its own.

While token use is low the line says that sessions settle nothing, as no model checks a decision then.

| What it decides without you | What that means |
| --- | --- |
| Nothing | It asks you everything |
| The easy ones | It settles what's easy to undo, such as a file's name |
| All but what's hard to undo | It asks only about things like deleting old data |
| Everything it can | It settles anything that stays on this computer. It still asks before a push, a pull request, a deploy or a message to somebody |

A project starts on "The easy ones", and its sessions follow it unless you give one its own.

| When it's stuck on you | What that means |
| --- | --- |
| Notification | Its row turns purple and a message shows for a few seconds |
| Card that stays | The card above |
| Popup box | A box asks you to go to it, with `g`, or `x` to dismiss it. It waits until you've stopped typing, closed any page or pop-up you're reading and answered or left a session that's stuck on you, and a card shows until then. A question a command waits on goes first, and once you've seen what a session flagged in one window it's a card in the others |

`←` and `→` move a slider and change it at once, and `↑` and `↓` go between the two. `tab` goes between the whole project and just this session. A session with its own goes back to its project's with `u`.

The first slider is the Decisions plugin's, so it's the same as what `t` on a project's row changes there. With the plugin off it says so, and the second still works. When an agent moves, starts or reopens a session, that never lets it decide more than it could: the slider says when a step was kept for that. When InOut can't tell who opened a session, or something other than you opened it from a shell that has never had Claude in it, it's kept to the easy ones or lower. When it can't tell who moved or reopened one, that never raises its step. The slider says so each time.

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

**What it costs.** It's asked while the conversation is still cached, which lasts an hour, and never later: not after the computer has slept through it, and not when Claude Code is using its five-minute cache or InOut can't tell. These are estimates, in input-token equivalents, by Claude's published prices.

| | Typical session |
|---|---|
| The message | about 90 tokens |
| Asked while cached | 15,000, or 22,000 if it thinks a lot first |
| Asked once the cache has gone | about 480,000 |
| Asking all the sessions that did real work, once each | 0.3% to 0.5% of what all main sessions used. Twice each at most, so about 1% at worst |

InOut keeps what each one used. The Session block says it under the answers ("asked at 15:40 · about 4,000 tokens"), the record has the counts, and neither says anything when they can't be read. How the weekly limit weighs cached reads isn't known. With [`tokenUse`](settings.md#settings-and-state) on `low` nobody is asked by itself, and with the setting on the block says so.

## Several goes at one job

For a job that could go several ways: "I don't know if I want the filter as a float, a row or a page. I'd know in five seconds if I could see all three." InOut starts two to four sessions on it, each told to go about it differently in a folder and branch of its own, and shows what they came to side by side.

**It costs about as many times one session as there are goes.** So it's worth it for something small, or for something larger once you know where it should go and only the way there is open. Nothing starts a set by itself. An agent's is always asked about first, a main agent's too, and with [`tokenUse`](settings.md#settings-and-state) on `low` the question says so.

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

**It doesn't wake your computer.** If it's asleep or InOut is closed at the time, the sessions start once it's back, one time only, and it says it was late.

It never lifts a budget: a project still stopped by one stays stopped, and it says so. A budget from a week that has ended doesn't count.

Each session it starts reads its whole conversation again, so one holding 100,000 tokens uses about that much to start. Nothing is used while it waits. For the reset times your status line script has to run `inout usage`, as in [A usage budget](#a-usage-budget).

## Waiting for a thing

A session that needs something to happen first runs `inout wait` and ends its turn. InOut watches, and wakes it with one message. It uses no tokens meanwhile, and a restart of InOut doesn't lose it.

| Command | Wakes it when |
| --- | --- |
| `inout wait main offline-mode --for 60m` | the branch, or a commit, is in `main` on this computer (`--into` names another branch) |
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

If InOut loses touch with a server's tab, stopping or restarting it ends the program by its process id. InOut does that only when the program still started when InOut's own did, leads its own group, is still held by that tab, and still runs in the folder it was started in. Otherwise it ends nothing and says why. A session that asks for it always needs your yes.

A session in a project with a server you've said yes to is told their names as it starts, and again after `/clear` or a compact, in at most 60 tokens. With `tokenUse` on `low` it isn't told, and SERVERS says so. One stopped from starting a second copy is told in at most 150 tokens, or 50 on `low`, which leaves out the folder and commit.

The list is `servers.json` in the project's folder. What you've agreed to and what's running are in `dev-servers.json` in the state folder.

## Improve a prompt while you write it

Type a rough prompt to a Claude, don't press enter, and press `ctrl+b` then `W` ("Improve prompt" in the palette). A float shows your draft beside a full brief written from it: new words are green, words that went are crossed out in your draft, and anything it needs from you is left as a `(Question: which test?)`. It takes about 10 seconds.

- `enter` puts the brief in Claude's box in place of your draft. It isn't sent, so you can fill in the questions first. `ctrl+_` in Claude brings your draft back.
- `esc` keeps your draft as it is, and stops it while it's still being written.
- `y` copies the brief. The arrows and the wheel scroll.

The brief is written by Claude (Sonnet) from your draft, the session's project, repo, branch, summary and last few messages, and your own `~/.claude/CLAUDE.md` for how you like things written. If it names a file, link, ticket or number that's in none of those, the float says which. A command such as `/loop` at the start stays as it is, and so do images and files you name. In a long draft, a pasted log or code is put back from your draft line for line rather than written out again. Check the crossed-out words for anything you want kept.

InOut reads and replaces the draft through Claude's own `ctrl+g` (edit in your editor), so it works only in Claude tabs InOut opened, and not in a Claude you started by typing `claude` in a shell. Your own `ctrl+g` opens your usual editor as before.

## Timeline and project changes

Press `ctrl+b` then `Y` for the timeline of the session you're on. For the edits the project's Claude sessions have made, press `ctrl+b` then `V`, or take "Open <project>'s changes" in the palette. Changes has no row in the sessions list. Both views are also in the palette by name.

Changes is a page in the session panel, with the columns and the bottom bar still showing. The timeline is a float, with a track along its bottom to click for an earlier or later event.

In Changes, edits are grouped by session, with its branch. The session you're on is first, then the one with the newest edit:

- `enter` or a click opens one edit's patch in place, and again folds it.
- The arrows move, and scroll a long patch. With vim keys on, `j`/`k` do too.
- `s` puts the old and new side by side, on a page 90 columns or wider.
- `/` searches by file, session or branch.
- `t` opens the session's timeline and `o` goes to the session.
- `r` reads again and `esc` closes.

The search, the open edit and side by side are kept for each project while the window is up. Next and previous tab (`ctrl+shift+n` and `ctrl+shift+p`) never open Changes, and from it they go to the tab after or before the one it was opened over.

Changes shows successful `Edit`, `MultiEdit` and `Write` calls, a subagent's marked as one, from the local transcripts of the Claude sessions in open tabs. A written file shows only what was written, as what it held before isn't recorded. Under the edits it lists what `git status` has in the project's checkouts that no session recorded, such as files changed by shell commands or other editors. Each session's edits show as they're read, the session you're on first, and the line at the top says how many have been read. Git's part follows once they all are. InOut keeps what it has read in memory, so opening Changes again shows it at once and reads only the sessions that have done something since. If git hasn't answered for a checkout in 30 seconds the page says so, and `r` asks again. In a checkout that is your home folder, new files aren't listed, as finding them takes git a minute.

In the timeline, use the arrows to move, Enter for details, `/` to search, `r` to read again and Esc to go back. In an event's details, `←`/`→` (`h`/`l` with vim on) step through the events, and `c` on an edit opens Changes with that edit open.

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

A tab's note is a file in InOut's own folder, `~/.local/share/inout/tab-notes/`, where each repo has a folder. A repo's worktrees share its folder. If you move or rename a repo, its new notes start in a new folder and the old ones stay where they were. A new one is headed with the tab's name, as `inout notes-path` makes it, and the tab's row in the sessions list shows `✎` once it has more than its heading. These keys work on it, and a line or block is only ever added to the end of the file:

| Key | Does |
| --- | --- |
| the prefix then `E` | Asks "Note for <tab name>" in a pop-up at the top of the terminal, and adds `- 14:05 <text>` to the note. A run of lines forms one list. The prefix then `E` again closes it |
| `Y` in copy mode | Adds the selection as a block under `### 14:05 · <where it came from>`, fenced so its own backticks don't end it. Wrapped lines are joined, as copying does |
| the prefix then `O` | All notes in this project: every note in the project that has something in it, newest first, with its title, when it changed, Claude's title for it, and `●` with the tab's name when a tab has it now. Enter attaches it to the tab you're on and takes it off any other tab, so two Claudes never write one record. `d` deletes one, asking first |

### Claude's record

`ctrl+shift+o` (or the prefix then `R`) opens everything a session says about itself over the terminal, for any Claude session. It draws on the session's own record and on the summary InOut writes after each turn, taking each part from the agent's record first. It shows what the session is for (or a quick question and its answer), what it's doing now, the notes the agent has left, each step of its plan with what it's doing or what blocks it, open decisions, links, what was decided and the details. `tab` picks a link, Enter opens it, `d` opens the decisions, `y` copies the record as text (each link with its URL) and `esc` closes it. While InOut's token use is low, `r` writes one summary. A session with nothing written yet says so. Agents add notes to the Session block with the `session_notes` tool, up to 5 notes of 160 characters each, and the prefix then `X` clears them.

InOut's summary comes from a small Claude, which reads each turn of the tab's own Claude (not one in a float's shell) and updates the record. It holds a title and what the session is about, what it's doing now, the plan as tasks with their state, links to the tickets and pull requests it worked on, decisions and details. It follows the tab's current note, so attaching another note shows that note's record.

After a turn the record also gives the session a label (`done`, `review`, `blocked` or `parked`), which the Session block shows after its state, and lights the tab purple with a line for you when Claude needed you and didn't flag it. "Refresh Claude's record" in the palette does a run now. If `claude` isn't there, fails or takes over 2 minutes, the record stays as it was, and only a run you asked for says so, in the bottom bar. The small Claude's run never appears as a tab, a session to resume or a toast.

### Quick questions

The prefix then `a` opens a box to ask a question (the prefix then `a` again closes it). Or type the question straight into the palette: once something is typed, its last row is "✳ Ask Claude: “what you typed”", and Enter on it or `ctrl+s` anywhere in the palette asks it without the box.

- **Where it runs:** Enter starts a Claude in a new tab, in the folder of the tab you asked from and in the same InOut project, first among its tabs and grouped as "Quick questions", and takes you to it. (Switching project still lands on the main agent, not on a question.)
- **What it knows:** it's told which tabs are open and where closed sessions and decisions are kept, so it can answer about your own work and take you to a tab.
- **The answer:** its record (`ctrl+shift+o`) has your latest question, a one-line answer ("Yes: ...", "No: ...", "Here: ...") and, under ASK NEXT, up to two follow-ups. The bottom bar shows the answer too. A question answered since you last looked has `●` on its row until you go to it.
- **Asking a follow-up:** a click on one, or `tab` to it and Enter, asks in the question's tab whether to type it in as your next question, once it has finished answering. `y` types it, and No is highlighted first. Anything else that wants to type into a tab on its own asks the same way.

A quick question closes itself 4 hours after its last answer, unless its Claude is working or needs you, you're on it, or you kept it, with `p` in the list.

The prefix then `A` lists your quick questions in a pop-up at the top of the terminal: open ones first, each with its question, its answer and when it closes, then earlier ones, newest first. Its title says "· N new" when answers have come in that you haven't seen. Enter goes to an open one, or reopens an earlier one and resumes its conversation. `p` keeps or lets go of an open one and `x` closes it.

The list of notes and the list of quick questions move, click and close like the Closed tabs list. These keys show in help and can be changed in Settings, under Keys, like any other. Four settings are in Settings, under Plugins, and apply straight away: "Keep a record of each session" (on by default; quick questions still get their answer when it's off), "Model that writes the record" (`haiku` or `sonnet`, `haiku` by default), "Program that writes the record" (leave it empty unless you have more than one `claude`) and "Hours before a quick question closes" (1 to 48, 4 by default).
