# Reuse or archive old projects

This change stops the same piece of work showing up as two projects in InOut's project switcher. A's words: "projects seem to get duplicated which is confusing - it should auto archive the old ones or reuse it".

The example that prompted it: "InOut redesign: what's going on at a glance" (a designer drew the redesign) and "InOut redesign implementation" (a planner building it) sat side by side. The harness only had `project_create`, which always makes a new project, so follow-on work got a new one. Moving the designer into the implementation project by hand failed too: `move_tab` refuses a main agent into a project that has one.

## What changes

Three parts.

**1. Carrying on in a project that exists.** `project_create` takes an optional `project` (an existing project's id). With it, no project is made: the new main agent starts in that project, with its folder and forum.
- If the project is archived, it is restored first.
- If it has a main agent open, the new one goes above it, the same as `project_grow` does today: the old main agent gives up key `main` (it becomes `0`) and sits under the new one as an ordinary session, opened by it (d282). The project's name and ticket stay as they are.
- A planned project's forum tab opens, as for a new one.

`project_create` without `project` checks for the same work first (d280). It refuses, naming the match, when a project that isn't archived, or was archived in the last 30 days, has the same ticket, or the same first two words of its name (lower case, ignoring punctuation; one word if the name has one). The refusal says to pass `project` to carry on in it or `new: true` to make a separate project. The shipped `harness.md` gets a "check projects_list first" step in "Starting work". A's own `harness.md` in `~/.config/inout/roles` is never overwritten by InOut, so the tool's check is what reaches A; the role text is for new installs.

**2. Moving a main agent into a project that has one** (d284). `move_tab` no longer refuses: the moving main agent drops key `main` and its parent becomes the target's main agent. Its own sessions come with it, still under it. A project left with no tabs by a move is archived straight away (its work moved elsewhere).

**3. Auto-archive.** The server checks every minute. A project archives itself when all of these hold (d286):
- it isn't a standing project;
- every Claude session in it is `done` (or it has no tabs), so none is working, needing A, flagged or in an unknown state;
- none of its tabs is on screen in a window;
- it has been quiet for 24 hours (d279).

Quiet means no activity since then. Activity is: a session in it changing state, a tab opening, closing or moving in or out, a forum post, a plain shell tab printing output, or the project being made or restored. The server keeps the last activity time on the project (`Active`, saved in work.json, so the clock survives a restart).

Auto-archiving never closes tabs. Done sessions stay alive, hidden with the project as every view already hides an archived project's tabs. Archiving by hand from Home still closes them, as today.

**Coming back.** An archived project is restored (Archived cleared, `Active` set to now) when:
- a session in it starts working or needs A (a forum post or answer woke it);
- a tab is opened or moved into it, or a closed tab from it is reopened (today a reopened tab from an archived project goes to the top level; it now brings its project back);
- the harness carries on in it with `project_create` `project`;
- the harness calls the new `project_restore` tool, or a window sends `TypeRestoreProject` (d287).

`TypeRestoreProject` and `work.Store.Restore` are the exact shape the redesign's column 1 agreed for its "u restore" key (redesign forum p23, p25), so the redesign uses this instead of building its own.

## Not changing

- No `internal/app` change. Every view (switcher, tab bar, Home, numbering) already hides archived projects, so flipping `Archived` on the server is enough. The redesign is rewriting those views now; Home's "Enter on an archived project does nothing" stays until the redesign's column 1 replaces it.
- Manual archive's behaviour.
- `project_grow`.

## Approaches

- **Server-side archive flag (chosen).** Auto-archive sets the existing `Archived` flag, so every view handles it with no UI change, and restore is one flag flip. Cost: an archived project's live sessions are hidden until it comes back.
- **UI-side filter.** The switcher hides idle projects without archiving them. Every view would need the same rule (switcher, tab bar, Home, numbering, and the redesign's column 1), and the harness's `projects_list` would disagree with the screen. Set aside.
- **Archive only empty projects.** Simpler and nothing hidden is alive, but A's example has a done designer tab still open, so it wouldn't fix it. Set aside.

For reuse: a new parameter on `project_create` rather than a new tool, so the harness has one way to start a main agent and the duplicate check sits on the path it already uses.

## Calls made here (Claude's)

- Name match is the first two words, because "InOut redesign: …" and "InOut redesign implementation" share them and unrelated projects rarely do; the cost of a wrong match is one retry with `new: true`.
- `Active` is a new optional field on `work.Project`; old work.json files load with it empty and fall back to `Created`.
- `project_restore` and the duplicate check are harness only, like the other project tools.

## Overlap with the redesign

`internal/work`, `internal/server`, `internal/mcp` and `protocol.go` belong to the redesign's server workstream (0B) on its branches. This lands on main first; the shared lines are `Store.Restore`, `TypeRestoreProject` and one new `Project` field. Its forum gets a note so 0B doesn't build restore twice.

## Added 15 Dec: closing a project

A asked that projects can be closed. A new `project_close` tool archives a project and closes its forum tab and every session, the main agent's own tab last. The harness can close any project; a main agent only its own. It refuses while a session in it is working or waiting on A, naming them (d: closing refuses on needs-you too). This is the by-hand close; auto-archive still never closes tabs.

## Added 22 Dec: merged with the redesign

The redesign (branch rd-final) had grown its own restore and archive rules. Where the two met:

- **Moving a tab into an archived project is refused**, as the redesign has it, in place of "moved into it" under "Coming back" above. Restore the project first.
- **One way to restore.** `u` in Archived, `project_restore`, carrying on with `project_create`, a reopened tab and a waking session all go through the server's `restoreWith`. Asking for a project back is refused while another live project has its name, as the redesign has it. A session waking can't be refused, or it would wait on the user unseen, so its project comes back as "Name (2)".
- **A restart leaves the tabs of a project that archived itself.** The redesign closes an archived project's tabs as a restart brings them back. That now applies only to one archived by hand, told apart by `tabsKept` in work.json.
- **Tabs still coming back after a restart** count: archiving and closing close them, and a project whose only tab is one of them isn't empty.
- **A float counts as part of its tab's project**, so a Claude working in one keeps the project from archiving itself. So does a window that is in the project with nothing open.
- **The project's own float shells** close with it, and a Claude working in one holds up `project_close`.
- **Projects from before this change** start their 24 hours at the first start of the new build, not when they were made. Otherwise every finished project would archive itself a minute after the upgrade, even one used that day. This replaces "fall back to `Created`" for them.

Added after the review of the whole branch:

- **A Claude with no state is idle.** After the Mac restarts, a resumed Claude has no state until it's prompted. Counting that as "unknown" would have kept most projects from ever archiving or closing.
- **A session blocked on a decision is waiting on the user**, though its own state is done. It keeps its project from archiving itself and holds up `project_close`. A flag on its own still doesn't hold up closing.
- **Standing is saved on the project** (`standing` in work.json) at each start, so a settings file that can't be read doesn't let one archive itself.
- **A project that archived itself also comes back** when a window goes to one of its tabs, another project posts to its forum, or a session in it woke just as the last server stopped. One archived by hand doesn't.

Added when the repo main agent, repo board, tab recovery and harness memory were merged in:

- **A repo's home never archives itself**, as a standing project never does, nor when its last session is moved out. The harness, its main agent or the user can still close it by hand.
- **Tab history says why.** A tab closed by `project_close` says "its project was finished, so it was closed", the main agent's included. One closed by archiving from the window says "its project was archived".
- **A home that comes back** after its repo got another home comes back as an ordinary project, whichever way it's restored.
- **A project emptied by a move stays while its forum, board or notes are on screen**, so notes don't close as the user types in them. It archives itself after its quiet day like any other.
