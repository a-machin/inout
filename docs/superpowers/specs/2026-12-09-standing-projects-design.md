# Standing projects

Some things in InOut should always be there: the harness tab, an InOut project with a main agent, and a General project for tabs that don't belong to any piece of work. Each launch, InOut checks for them and makes whatever is missing.

## Why

A wants to open InOut and find these ready, rather than recreating them by hand after a reset or a fresh install. Today the InOut project exists but has no main agent, and nothing can give an existing project one.

## What's decided

- **The list is a setting, not hard-coded** (from the brief). Other users get no standing projects unless they add some. A's config lists InOut and General.
- **Role** (d81): both main agents start in a new built-in role, `standing`. The setting can name a different role for an entry.
- **Archive and close** (d82):
  - If A closes a standing project's main agent tab, a fresh one opens on the next launch.
  - If A archives a standing project, it stays archived and nothing is recreated. To get it back, or to stop it for good, A edits the setting.
- **The harness tab** already works this way (`ensureHarness`, `internal/server/harness.go`). It runs every launch, opens the harness if it's missing and never opens a second. No change, beyond a test that keeps it checked alongside the rest.

## The setting

In `settings.json` (`~/.config/inout/settings.json`):

```json
"standingProjects": [
  {"name": "InOut", "cwd": "~/inout",
   "prompt": "This is the InOut project, for anything about InOut itself (the app in ~/inout). Read notes.md in this folder if it's there, then wait for A."},
  {"name": "General",
   "prompt": "This is General, for things that don't belong to any piece of work. Read notes.md in this folder if it's there, then wait for A."}
]
```

| Field | Meaning |
|---|---|
| `name` | The project's name. Required. |
| `role` | The main agent's role. Optional, `standing` if left out. |
| `cwd` | Where the main agent works. Optional, `~` is expanded, and it's the project's own folder if left out. |
| `prompt` | The main agent's first prompt. Optional. |

The default is an empty list. It goes in the README's settings table.

The InOut entry's prompt says "the app in ~/inout" while its `cwd` is `~/inout`. Where the main agent works and its first prompt are separate fields, so each user's config says both.

## What happens at launch

Straight after the harness check in `run` (`internal/server/server.go`), for each entry in order:

1. Find the project whose name matches, ignoring case. If several match, use the oldest one that isn't archived; an archived one counts only when it's the only match (or every match is archived).
2. If the one found is archived, skip it.
3. If there's none, create it (`work.Create`) and open its main agent.
4. If there is one but no tab in it has key `main`, open a main agent. Tabs still being restored, or held aside, count as being there, the same way `harnessID` counts them for the harness, so a restore that hasn't finished doesn't lead to a duplicate.

Opening a main agent is a new internal step, `ensureMain(project, entry)`:

- It opens the session with `Key: "main"`, `Root: true`, `Unowned: true` and the entry's role, cwd and prompt, then runs `work.SetMain`.
- It runs under `s.mainMu`, so two callers can't both open one.
- It's internal only. There's no new tool, because nothing else needs it yet.
- No forum tab is opened. That matches a one-session project, whose forum only shows once something posts.

An entry that can't be used is logged and skipped, and launch carries on. That covers an empty name, an unknown role, a role that can't be started (such as `harness`), and a `cwd` that isn't a folder.

The check only runs at launch, not when settings change. There's a test switch beside `harnessAtStart`, so other tests don't get standing projects they didn't ask for.

The General project the harness is making by hand is found by name in step 1. It's reused, and only gets a main agent if it hasn't one.

## The `standing` role

`internal/roles/builtin/standing.md`, installed like the others and never overwritten. In short:

- You're the main agent of a project that's always there, with key `main`.
- A brings you unrelated things over time.
- Do small ones yourself.
- For anything bigger, start a session under you with `start_session` (builder, writer or scout) so it lands in this project.
- If one piece of work grows to need a plan, tell A it should be its own project.
- Sessions in this project may post to `main` in the forum when a request outgrows their brief. Read those posts and decide with A how to set the work up: carry on, a new session under you, or a new project through the harness. This follows A's idea in the d113 discussion, where sessions hand growing work up rather than reorganising it themselves. It's my call to put it in now, and the Repos in InOut planner may reshape it.
- Keep `notes.md` in the project folder (`project_path`) with what's in flight, so a fresh main agent can pick up.
- Call the user A. Plain UK English.

## Approaches considered

- **Chosen: a launch check driven by a setting**, beside the harness check. It reuses `work.Create` and `openSession`, and the only new pieces are `ensureMain` and the role.
- **Hard-coding InOut and General.** Set aside: the brief asks for a setting, and other users don't want A's projects.
- **The harness creating them on start from its memory.md.** Set aside: it depends on a Claude session remembering. It also can't count tabs that are still being restored, so it could make duplicates.

## Not in scope

- An unarchive command.
- Running the check when settings change.
- A settings page entry.
- Moving loose tabs into General. The harness is doing that by hand.

## Done

- Tests in `internal/server` and `internal/settings` cover each step above:
  - creates a missing project
  - gives an existing project a main agent
  - reuses a General found by name, in any case
  - leaves an archived one alone
  - a closed main comes back after a restart
  - no duplicate while restoring
  - a bad entry is skipped
  - an empty list does nothing
- `make test` and `make lint` pass.
- A real launch of an isolated InOut (its own config and state folders, a fake claude) shows both projects with main agents. A second launch makes no duplicates.
- A reviews the change.
- A's own `settings.json` gets the two entries, once A says yes. It's A's live config, and the running InOut doesn't reread this setting until it restarts.
