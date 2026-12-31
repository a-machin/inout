# Focus mode

The user's words: "call thsi focus mode! Focus on this project as a command pallet action".

Status: built, and tried by hand. Three readers other than its author have been through it. Stacked on go-to-just-started, which changes the same bottom bar.

## What the user sees

- **"Focus on this project"** in the palette, for the project they're in. The other projects' rows and counts, their purple, toasts, notifications and desktop notifications all go. This project's sessions show and ask as they do now.
- **The bottom bar** says "Focus mode: Recipe app · leave from the palette" while it's on.
- **"Leave focus mode"** in the palette, or a click on that line, turns it off. A list then says which sessions elsewhere asked for the user: those still waiting, with for how long and what they asked, then those that asked and no longer wait. Enter goes to one.

Nothing is stopped, answered or lost. Other projects' sessions carry on.

## From InOut's main agent (forum p143)

- **An agent can turn it on or off with `run_action`, when the user asks.** `focus-project <project>` and `leave-focus` are among the actions that are only for when the user asked. Like those, they wait while the user is typing or in the middle of something. The answer says how to undo it, and a line in the window says which session did it.
- **While they're scrolled back** the bar's own text has the count too.
- **The line always counts who needs them elsewhere**: "Focus mode: Recipe app · 2 need you elsewhere". The session they're on isn't counted. It isn't purple and makes no toast or sound. In a narrow bar the words go first and the count stays, down to "+2". A click on it leaves focus mode and lists them, and so does "Leave focus mode · 2 need you elsewhere" in the palette.

## Our picks

- **No end time.** It lasts until they leave it.
- **No `esc esc`.** The idea's text had it as a way out, but Claude Code uses `esc esc` itself, so InOut would be taking it from the session.
- **It's on for every window**, as the server holds it: that's also why it survives a window reloading. A server restart turns it off.
- **What they open on purpose still has every project:** the palette, Find, Overview, Catch me up. Hiding them there would leave no way to go anywhere else.
- **Going to another project doesn't leave it.** That project's row shows while they're in it.
- **A new window opens in the focused project** (30 December, after a try by hand found one opening on a flagged session elsewhere, which put its flag out): on that project's session that has waited longest, else the one they were last on there, else its first, else with nothing open. The main harness doesn't open over it, as it's elsewhere too.
- **Closing a tab never moves them onto a session elsewhere that's waiting.** In a project they went to themselves, the window goes to the next tab there that isn't waiting. With none, it goes to the focused project, and with nothing there it has nothing open. It stays that way when focus mode goes off, until they go somewhere or that project gets a session. A pane they put beside it in a split still takes the keys, as it's already on screen, and that puts its flag out.
- **Focus mode turned on from another window or by an agent takes down a toast about a session elsewhere,** as the key for what needs them goes to whatever a toast is about.
- **The top level and the main harness are other projects**, so their rows and news go too.
- **A session stopped by an error elsewhere is held back**, and is on the leaving list.
- **A failed sign-in, a usage limit, or InOut asking them something still show**, as they're about every session.
- **Going from one project's focus to another's** keeps the time it began, so leaving lists what asked during both.
- **The All projects list in column 2** has only this project's sessions too, as its counts do.
- **If it goes off without them leaving it** (another window did, the project was archived, the server restarted), a line says so and points at Notifications, unless the bar already has a message, such as one about something a restart lost. No list opens, as they may be typing.
- **The list doesn't say how long a settled question waited**, as InOut doesn't keep when it was settled. It says when it was asked. A session that has closed since is only in Notifications.

## Not covered

- A plugin's own badge in the bottom bar still shows, and may count every project's sessions. Only the decisions count is narrowed.
- The count is off the bar in copy mode, while renaming, in a pop-up that has the bar for its own keys, and while a long message shows. It's back as soon as that's gone.
- Scrolled back in a window of about 80 columns, the count can cut the end off "any other key goes back down".
- An agent turning it on replaces whatever message the bar had.
- While the window is reconnecting it can't be turned on or off, and says so.

## Shape

- `focus-mode` from a window: `project`, or "" for off.
- `focusMode: {project, since}` on each tab list, left out when it's off.
- Two actions, `focus-project` and `leave-focus`, with no keys, which agents have too. No setting, MCP tool or state file.

## Token use

Token use: none, on low or high. It only changes what windows show and which desktop notifications are sent.

## Tests

```sh
go vet ./internal/app ./internal/server ./internal/keys ./internal/acts
scripts/test ./internal/app -run '^TestFocusModeHidesTheOtherProjects$' -update
scripts/test ./internal/app -run '(?i)(focus|opened|toast|palette|strip|bar|hint|waiting|everything|col1|note|help)'
scripts/test ./internal/server -run '(?i)(focusmode|notif|news)'
scripts/test ./internal/keys ./internal/acts
```

Then by hand, in a throwaway InOut with two made-up projects.
