# Last project key: design

A wants to flick between two projects: press a key and you're in the project you were last in, press it again and you're back, like `cd -`.

## What it does

- The prefix then `shift+tab` ("Last project" in the palette and help, action `last-project`) switches the window to the project it was in before this one, landing on the session last open there (what `SelectProject` already does).
- Pressed again, it goes back. Each press is a visit, so two presses always return to the start.
- A visit is any change of the window's project, however it happened: column 1, the picker, J/K, a toast, a tab moving the window. Moving between sessions in one project isn't one. Everything is a view, not a project, so picking it isn't one either. Nor is what search shows as you type, unless you go there, or a project the window only passes through on its way to another.
- Going to the repo's main agent from a project isn't one: the agent is the home's tab, but column 2 stays on the project, so the user is still in it. From the agent the key goes to the project before that one. Picking the home itself is a visit.
- The top level counts as a project, and going back to it opens the main harness if that was what was open there.
- A remembered project that has since been archived, by hand or by itself for being quiet, or deleted is skipped: the key goes to the most recent one still there.
- With nowhere to go, the bottom bar says "No other project to go back to" and nothing moves.
- No direct key by default (A's pane answer d355 took a prefix key only). It was prefix `tab`, which has since become the previous session. Settings can add one: `"keys": {"last-project": "ctrl+o"}`.

## Approaches

1. **Keep a most-recent-first list of projects in the window's shell state, updated at the end of every update** (chosen, `noteProject`, beside the previous session's `noteVisit`). Whatever moved the window, it has settled by then, so one place sees every move. A list (not one "previous" slot) is what lets a deleted project be skipped and still go somewhere sensible.
2. One `previous` field. Smaller, but a deleted previous project leaves nowhere to go.
3. Keep it on the server, like `LastTab`. Survives a restart, but needs a protocol change and a window's history is the window's own business. Not worth it for a toggle.

## Details

- The first selection after start-up isn't a visit from the top level: the window's starting project is recorded as where it is, not as a move.
- After a reconnect the server starts the window at the top level until the window tells it where it was. That isn't a visit: the move is counted from the project before the reconnect.
- The prefix menu shares the `o` line, `o ⇧tab  switch, last`, as `J K step projects` does. A line of its own made the Global and Project column one line too tall at 80x24 and pushed the View group out of the menu.
- The history is in memory only; a restart starts it fresh.
- Known gap: the window only learns its new project when the server answers, so a second press sent before that answer goes to the same place again rather than back. With a two-key chord on a local server this is unlikely.
- Tests (internal/app): visit A, B, toggle lands on A on its last tab, toggle lands on B; a deleted or archived project is skipped; nothing to go back to gives the message and stays; Everything isn't a visit; going to the repo's main agent isn't a visit; the prefix `shift+tab` key and the keymap/README/help rows.

## Out of scope

Last tab across projects (A said projects), a longer history list or picker ordered by recency.
