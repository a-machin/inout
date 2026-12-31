# How much a session decides, and how it tells you when it's stuck

This document outlines a small screen with two sliders, and the row in the Session block that leads to it. It follows on from the card about a stuck session (2026-12-31-stuck-card-design.md).

## Why

How much a session decides by itself is already a setting of the Decisions plugin, changed with `t` on a project's row in a list few people open, with nothing said about what each step means. How it tells the user it's stuck is a setting of InOut's. They're two halves of one question, so they go on one screen, one click from the session.

## What the user sees

One row in the Session block, always there for an agent's session:

    Decides: the easy ones · Tells you: card

A click on it, `d` when the block has the keys, "How much this session decides" in the palette, or the row in the project's settings opens the screen:

    ╭ Just Glaze list ──────────────────────────────────── tab the whole project ╮
    │ › What it decides without you · its own                                    │
    │   ○ ────── ● ──────────── ○ ────────────────────────── ○                   │
    │   Nothing  The easy ones  All but what's hard to undo  Everything it can   │
    │   It settles what's easy to undo, such as a file's name. It asks about     │
    │   what changes the outcome, such as what a page shows.                     │
    │                                                                            │
    │   When it's stuck on you · from Settings                                   │
    │   ○ ─────────── ● ────────────── ○                                         │
    │   Notification  Card that stays  Popup box                                 │
    │   A card stays at the top left until you answer or dismiss it.             │
    │   u use the project's for what it decides                                  │
    ╰────────────────────────────────────────────────────────────────────────────╯

`←` `→` move a slider and change it at once, `↑` `↓` go between them, `tab` goes between this session and its project, `u` puts it back on what it follows, `esc` closes. The mouse picks a stop. The screen keeps its size as a slider moves.

At "Everything it can" the line under it says it still asks before anything leaves the Mac: a push, a pull request, a deploy or a message to somebody.

## Whose values they are

| | Project's | One session's own | Default |
|---|---|---|---|
| What it decides | the Decisions plugin | the Decisions plugin | the plugin's |
| When it's stuck | the project's settings, `whenStuck` | the tab's record | `whenStuck` in Settings |

The plugin is the only writer of the first. InOut asks it for a change (`decides/set`) and shows the new value once the plugin says it (`decides/steps`), so `t` in the plugin's list and the slider always show the same. The shape is in the forum, p213 and p661.

With no plugin, one that's off, or one that never sends `decides/steps`, the first slider says so and the second works.

## The popup box

`box` is a third value of `whenStuck`. It's a box like InOut's own questions, with `g` to go to the session and `x` to leave it for later, which dismisses it as the card's `x` does. It opens once the user has typed nothing for 5 seconds (and see "Our calls" for what else it waits for), and takes no key until they've left the keys alone for a second, as InOut's own questions do (the brief said half a second; these are the waits every box here has). Until it's up, the card shows in its place.

## What an agent can do

Nothing without a yes. With the settings call an agent can ask to change `whenStuck` or `decides`, for a project, and the user gets InOut's question box, which says what the new stop means. The plugin's own ask, in the decisions pane, stays.

Moving, starting or reopening a session never raises what it may decide. A shell an agent opened counts as the agent's, also for what the user types there, and one it typed a line in counts as its own until the user types one, so going through one changes nothing. A Claude it types there is a session it started. So is one in a float's own shell, where what it asks a plugin goes by the step of the session that started the shell. A dev server is whoever's doing starting it was. So does an agent InOut has had no word from, by its process, and a project's main agent that an agent starts. A yes from the user to a call doesn't make it theirs. A Claude that has ended still counts for what it left running, until the user types a line in that shell. So does a caller InOut can't look at any more: when it can't tell who called, it's an agent. A line sent with any control key but tab counts as one sent, as a shell runs it on more keys than enter.

When a step goes up, whoever raised it, every open window says so in its bottom bar and it goes in the notifications: "Login page now decides everything it can (it was: the easy ones)". That's also so when the user moves a session to a project on a higher step.

These steps guard against mistakes and overreach, not against a program that sets out to deceive InOut. One that cuts itself off from its tab and connects as the user's own window is taken for the user, as everywhere else in InOut. A step it raised would still be said, also after a restart, as InOut keeps the last ones it knew. Four more gaps are left. A dev server the user started runs its folder's code, which an agent can have edited, and counts as its own tab. A command an agent typed into the user's own shell and left running in the background counts as the user's once they've typed there themselves. A session a plugin opens while it answers an agent's call says nothing of that agent, though no plugin does that yet. And a weekly run an agent asks for starts on its project's step, with a prompt InOut writes. InOut puts `placed` and `reopened` on the tab record it gives plugins, and the plugin works out the step.

`placed` says who put the tab there, the user too. A way of opening or moving a tab that doesn't say is `unknown` in the record and has no `placed` for a plugin, which then keeps a session that was opened to the easy ones or lower, and one that was moved or reopened to no more than the step it had. So a way InOut has missed leaves a session asking too much, not deciding too much, and the slider says why. Tabs from before this are marked once, as InOut first reads them, by what their record says of who opened them, with an `at` of 1 so that nothing already settled changes.

Two cases come out lower than they need to. A session the user starts with `inout tab new` in a shell a plugin opened counts as nobody's, though one they start by typing `claude` there is theirs. And a main agent that had a new one put above it before this counts as started by the new one, if the plugin hadn't seen it yet.

The plugin's half goes in first or with InOut's, never after. An older plugin takes a tab with no `placed` for the user's, so a move InOut can't put a name to would raise a session. Going back to an older plugin does the same to the sessions held because nobody is known to have opened them: they go to their project's step.

## Our calls

- A change applies at once, with no save key, as the rest of Settings does.
- The row is one row, cut from the right in a narrow column, and goes before the notes do when there's no room. What a session asks still comes first.
- The harness and main agents have the row too. A shell and an agent with no hooks don't.
- The box waits while anything `esc` closes is open (the sliders, a tour, Catch me up, Settings, the notes, a plugin's tab), as that `esc` would dismiss it. It also waits while the user is on another stuck session, as it would take the answer they went there to type. It's a card meanwhile.
- Focus mode, a dismissed card and the five minutes after the user's own prompt work the same for the box.

## Token use

None. The plugin tells a running session of a changed step in its next prompt, which is on its own list.
