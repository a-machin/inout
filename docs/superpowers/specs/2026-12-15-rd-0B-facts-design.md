# 0B Session and project facts: design

This document sets out how the InOut window gets every fact the redesign's columns show about each session and project, and how a throwaway InOut gets filled with the canvas's example so every screen can be checked. Written without A; every choice below is Claude's call, recorded in the decisions pane (group "InOut redesign build") and on the forum.

## Why

The redesign (canvas S01-S05, S11, W1) shows, for every session, its branch, the tool running now and a line from its record, and for every project the repo it belongs under, counts by state, the forum's latest post and how many are new. The window can't draw any of that today because the server doesn't send it. 1C, 1D and 1E draw it; this workstream supplies it, and they build against the shapes in the contract post.

The second half, `scripts/seed-demo`, exists because every later workstream has to prove its screens in a real InOut, and a fresh throwaway has one harness and nothing else.

## Goals

- Every field below arrives in `TabInfo` / `ProjectInfo` in the `tabs` message, tested, and visible in a real run.
- The repo guess follows d214 exactly: stored wins; else the main agent's repo if it's a real git repo; else the commonest git repo among its sessions; else No repo; a `?` when its sessions' git repos disagree and nothing is stored.
- A harness can set a project's repo through an MCP tool.
- `scripts/seed-demo` fills a throwaway with S01's example and can flip a session to needs-you or flagged on demand, without a real Claude and without touching A's InOut or `~/.claude`.

Not goals: drawing anything (0A, 1C-1E), the open-decisions count (1E reads the plugin's `tab.badge`), merging record links with the branch (1E), "since you looked" (the window keeps that, 1D), search (see "Search", below).

Anti-goals: anything that makes A's real InOut slower to draw, or writes to `~/.claude` from a test or the seed script.

## The four points the brief left to me

### 1. Push, not pull

Every fact goes on `TabInfo` / `ProjectInfo` and arrives with every `tabs` message.

- The `tabs` message is already a full snapshot sent on every tab event, and a window that's behind gets the newer one in place of the older (`client.sendReplacing`), so adding fields costs bytes, not round trips.
- The record part is the only sizeable one: a summary and now line (each one line, cut to 200 characters), two counts and a handful of links. For 30 sessions that's roughly 10 KB per snapshot, which is fine over a unix socket.
- Pulling on highlight would mean a request and a reply on every j/k, and a moment where the Session block shows the last session's facts. Column 2 also wants some of it for rows that aren't highlighted (plan progress in S05's rows is a likely next ask), which pulling doesn't serve.
- What isn't pushed: the plan's items themselves (only done/total), forum posts other than the latest, and the record's `title` beyond one line. Those are for the record float (1E reads the file through the notes plugin, as today) and the forum view (which reads the forum itself).

### 2. Re-read off the lock, on the 2-second info tick

`tabsMessage` runs under `tabsMu` on every event, so it must never touch the disk. Branch and record are worked out by a goroutine per tab, the same way `refreshRepo` works out Repo and Colour today (tabs.go:1175): read what's needed under `ts.mu`, release it, do the I/O, take the lock again to store the result, and push `EventChanged` only when something changed.

- **When:** on the existing `infoEvery` tick (2 s, tabs.go:40) and straight after a PostToolUse whose tool is `decisions_session` (so a new record shows within a hook's time, not up to 2 s later).
- **Branch:** read without running git. Find the tab's checkout from its cwd (walk up to the folder with `.git`; a worktree's `.git` is a file naming its git dir), read `HEAD`: `ref: refs/heads/dr-textbox` gives `dr-textbox`; a detached HEAD gives the first 7 characters of the hash. Two small file reads every 2 s per tab. Cached by cwd and HEAD's modification time.
- **Record:** the file is `<decisions dir>/<repo key>/session-<claude session id>.json`. Finding it is a glob over the repo folders, as `sessionNow` does today. Once found, the path is kept and only `stat`ed each tick (re-read when its modification time changes). A session with no record re-globs at most every 10 s, plus straight after its own `decisions_session` call. Working out the repo key the way the plugin does (sha256 of the git common dir) would save the glob but copies a rule that lives in two other places already (the plugin's `store/repokey.go` and its mod's `store.ts`), so it stays a glob.
- **Running tool:** from hooks, no I/O (below).
- **Forum latest and count:** kept in the server's per-project forum cache (`forumFor`, server/forum.go:49), updated when a post goes through the server and checked by modification time on the info tick, so `tabsMessage` reads two cached values.

### 3. Last-opened session: per user, saved with the project

The server records it when a window focuses a session (the `show` message's `Focused`, which already goes through `client.follow`) and saves it in `work.json` on the project. `switchProject` lands on it when it still exists in that project, otherwise on the first in tree order, as today.

- Per user means it survives a restart and a second window sees the same thing, which is what S02's "each project remembers the session you had open" reads as: a property of the project, not of a window.
- Per window would be lost on every restart (windows don't persist anything per project), and A rarely runs two windows at once, so the only case it would serve better is one that doesn't come up.
- The project's harness is never recorded. "Harness" in this document always means a project's main agent (`ProjectInfo.Main`, the tab with key `main`), or the main harness (`roles.Harness`) at the top. Today the project's main tab is an ordinary tab in the bar, but in the redesign every project's harness is a float opened with ctrl+shift+s (decided.md), so landing on it when you switch project would open a float, which j/k never does.
- Top level isn't a `work.Project`, so it isn't remembered: landing on Top level picks its first tab as today. Noted under "Left to the builder" for 1D if it matters.

### 4. seed-demo drives states through the real hook path

A fake `claude` binary is the tab's program and runs `inout hook` itself with the events a real Claude would send. Because it's the tab's own program, the server takes its hooks (the `owner.takes(pid)` check, claude.go:146) and states change exactly as they do for a real Claude. Nothing is added to the server just for seeding.

- Writing state directly (into the tabs store, or through a debug call) was the other option. It would need a server op that exists only for testing, and it skips the code that most needs exercising (hooks to state to toasts to the window).
- The fake must be a real binary named `claude`, not a shell script: `inout hook` checks its parent process's name (`claudeFrom`, cli/hook.go:96), and a script shows up as its interpreter.
- On demand: the fake polls a control file, `$INOUT_STATE_DIR/demo/<tab id>.cmd`, twice a second. `seed-demo state <tab> needs-you|flagged|working|done` writes it; the fake fires the matching hook (Notification, or `inout look`, or UserPromptSubmit plus PreToolUse, or Stop).

## What gets added

### Per session (`protocol.TabInfo`)

| Field | What | Where it comes from |
|---|---|---|
| `Branch` | the checkout's branch, "" outside git | `HEAD` of the tab's checkout, info tick |
| `Tool` | the tool running now ("Edit pane/text.go"), "" between tools | PreToolUse sets it, PostToolUse clears it if it's the same tool, Stop/UserPromptSubmit/SessionEnd clear it. `LastAction` stays as it is |
| `Created` | when the tab was made (unix seconds) | `TabRecord.Created`, already stored. For S11's "in the order they were started" |
| `Record` | `*SessionRecord`, nil when the session has no record | the decisions plugin's record file, info tick |

`SessionRecord`: `Title`, `Summary`, `Now` (each one line, cut to 200 characters; in the file `now` is an object `{text, waitsOn}` and only `text` is kept), `PlanDone`, `PlanTotal` (top-level plan items; done is status `done`), `Links` (`URL`, `Label`, `Kind`, `State`), `UpdatedAt` (unix seconds, parsed from the file's RFC 3339 string; 0 when it doesn't parse).

Finish times need no new field: a session that finished has `State == "done"` and `Since` is when it went done. `Since` is part of the stored Claude session, so it survives a restart. The Everything block's "Harness: idle, last spoke 11:42" is the main harness tab's `State` and `Since` the same way.

### Per project (`protocol.ProjectInfo`)

| Field | What |
|---|---|
| `Repo` | the repo's root folder, stored or guessed; "" is No repo |
| `RepoStored` | true when a harness set it |
| `RepoUnsure` | true when guessed and its sessions' git repos disagree (the `?`) |
| `RepoSeen` | the distinct git repos its sessions are in, when there's more than one (for the bottom bar's "which folders it saw") |
| `Working`, `NeedsYou`, `Done` | counts of its Claude sessions in the bar by `State`; each session counts in at most one, so they add up to at most the session count |
| `Flagged` | how many of those have a Look set (✦). Counted on its own, so a flagged session also counts under its state. `Waiting` stays as it is |
| `ForumLatest` | `*ForumPost`, the latest post, nil when the forum is empty |
| `ForumNew` | posts since this user last opened the project's forum |
| `LastTab` | the session last focused in it, "" when none (or it's gone) |

The harness's now and summary are not copied onto the project: the window reads `Record` on the tab whose ID is `ProjectInfo.Main`, which is already in `Tabs` (harness tabs are included, after the bar's). One source per fact.

"Its sessions" for the guess means the project's tabs in the bar, of any kind (Claude or shell), including the main tab; floats and panels don't count. That is d214's "its tabs". The guess counts only git repos. A session in a folder outside git doesn't make the guess unsure; otherwise every project would show `?` from its harness's own folder (which is under InOut's state, not git). A repo here is the main checkout's root, so a worktree (`inout-rd-facts`) counts as its repo (`inout`), as `repos.Root` already does.

### Stored on `work.Project`

`Repo string`, `ForumSeen int` (how many posts there were when the forum was last opened), `LastTab string`, all `omitempty`. An old `work.json` without them loads as empty values, and a new one read by an old build ignores them (encoding/json drops unknown fields), so no migration step is needed. A test loads a file written in today's shape.

`ForumSeen` is a count rather than a time because posts in the same second as the open would be ambiguous with times, and the forum file is append-only. If the file has fewer posts than `ForumSeen` (someone truncated it), `ForumNew` is 0.

### Window to server

One new message: `forum-seen` with `Project`. 1D sends it when the forum view opens and when a post arrives while it's open. The server also marks the forum seen when it handles today's `forum` message (ctrl+b f), so the existing route keeps working before 1D. Focusing a session needs no new message: the server already hears `show` with `Focused`.

### MCP tool and CLI

`project_set_repo` may be called by a project's main agent (for its own project) or by the main harness (`roles.Harness`, for any project, which it must name); any other tab is refused, since W1 panel 3 says "either harness can move a project". It takes `project` (optional for a main agent, its own project when empty) and `repo`: an absolute folder (its git root is stored; a folder outside git is refused), a repo's name as the window shows it ("control-plane", matched against the repos InOut knows from tabs and repos.json, refused when it matches none or several), or "" to clear back to the guess. Op `project-set-repo`. The answer names the stored root.

No CLI: none of the project tools have one (`project_create`, `project_status`, `project_grow` are MCP only), so the brief's "if the others have it" doesn't apply.

### Environment variable

`INOUT_DECISIONS_DIR` replaces `~/.claude/decisions` for every record the server reads (`sessionNow` and the new reader share one function). The notes plugin's own reader (`internal/builtin/notes/asking.go:254`) isn't mine and isn't changed; it doesn't feed any field here.

### PreToolUse

`PreToolUse` joins `claudewire.HookEvents`, so install writes `inout hook` for it beside the existing `inout plugin-hook`. `make install` doesn't rewrite Claude's hooks, so on its own that would leave A without PreToolUse until A ran install-claude again. So the startup repair (`claudewire.Repair`, run from server/server.go:91 on every server start) is extended: it already adds missing `plugin-hook` events beside an existing `inout hook`, and now adds any missing `inout hook` event the same way, at the same inout.

**A throwaway server never repairs the real settings.** Today every server start runs that repair against `~/.claude/settings.json` unless `CLAUDE_SETTINGS_FILE` is set, and the runner doesn't set it. So a throwaway already can write A's real settings (when it finds a hook path that no longer exists, or plugin-hook missing), and with the change above the first throwaway any workstream started would add PreToolUse there. The server now skips the repair (hooks and MCP) when `INOUT_STATE_DIR` or `INOUT_CONFIG_DIR` is set and `CLAUDE_SETTINGS_FILE` isn't: a server with its own state folder is a throwaway or a test, and it has no business editing the real Claude's settings. seed-demo's start line also sets `CLAUDE_SETTINGS_FILE` to a file in the throwaway's folder. The repair is tested only against temp settings files. If A ever runs their own InOut with `INOUT_STATE_DIR` set, the repair stops for them; nothing in A's setup does that today.

Cost: one more short process per tool call (`inout hook` sends one socket call and exits). The hook writes nothing to stdout, so it can never block a tool.

## seed-demo

`scripts/seed-demo` is a small shell wrapper around a Go program in `scripts/seeddemo/` (built into the throwaway's folder on first use). The same binary is the fake Claude when it's run as `claude`.

```
R=/Users/aaronmachin/.local/share/inout/projects/inout-redesign-implementation/wt-run.sh
T=/private/tmp/inout-redesign/<key>
PATH="$(scripts/seed-demo fakebin "$T")":$PATH INOUT_DECISIONS_DIR=$T/decisions CLAUDE_SETTINGS_FILE=$T/claude-settings.json $R <key> $PWD start 200 50
INOUT_STATE_DIR=$T/state INOUT_CONFIG_DIR=$T/config INOUT_DECISIONS_DIR=$T/decisions scripts/seed-demo
INOUT_STATE_DIR=$T/state INOUT_CONFIG_DIR=$T/config INOUT_DECISIONS_DIR=$T/decisions scripts/seed-demo state 5K1 needs-you
```

The runner puts `$WT/bin` first and the caller's PATH after it, so the fake in `$T/fakebin` is the `claude` the throwaway runs, harness included. No real Claude starts. The runner unsets only `INOUT_SOCKET`, `INOUT_TAB_ID` and `TMUX`, so `INOUT_DECISIONS_DIR` reaches the throwaway's server. The runner wipes `config` and `state` on start but not `$T/decisions`, so seed-demo clears that folder itself before writing records.

It refuses unless `INOUT_STATE_DIR`, `INOUT_CONFIG_DIR` and `INOUT_DECISIONS_DIR` are set and `INOUT_SOCKET` is empty, and also refuses a state dir under `~/.local/share/inout`, a config dir under `~/.config/inout` or a decisions dir under `~/.claude`.

What it makes, from S01:

- Repos under `$T/repos/`: `inout`, `control-plane`, `factory-game-cyberpunk` (git init, one commit), with worktrees for branches (`inout-dr-textbox` on `dr-textbox` and so on), and plain folders outside git (`paas-code-dev`).
- Role files `builder` and `planner` in the throwaway's config (projects need a startable role).
- The fake Claude also answers the other things InOut runs `claude` for: `claude plugin ...` and `claude mcp ...` exit at once (`plugin list --json` prints `[]`), as `testprocs.QuietClaude` does.
- Projects through the same server ops the MCP tools use (`project-create`, `start-session`): under inout "InOut", "Decisions revamp" (several sessions: 5J1 needs you, 5K1 working on Edit, 1A1 working on Bash, a few done), "InOut plugins", "InOut redesign"; under control-plane "SD-616 Session policy", "ADR-117 Platform API", "SD-478 PR 65 review" (one session in `paas-code-dev`'s git repo so it shows `?`), "Dev Env tooling"; "Factory game" under factory-game-cyberpunk; under No repo "General", "paas-code-dev catch-up" (flagged), "SD-430 runbook". Names follow S01.
- A session record per seeded session that has a plan, written under `$INOUT_DECISIONS_DIR` (which must be set, and outside `~/.claude`; the start line above gives the server the same folder).
- Forum posts in Decisions revamp (S04's five).
- A transcript per session with a usage line, so context % shows.
- Notifications follow from the states (needs-you and done toast through the real path), and the history file is already under `INOUT_STATE_DIR` (`paths.Notifications()`).

`seed-demo state <key or tab id> <needs-you|flagged|working|done> [text]` flips one session.

## Search (main's question, p4)

Not built here. Project names, session keys and titles, and each session's record summary and now line arrive in every `tabs` message, so 1H can search those in the window with no server change. What the window doesn't have is every forum post's text and the record's plan items. A `search` call on the server reading the forum cache and the record files is small, and it would live in `internal/server` (mine); I'd rather add it when 1H has settled what it matches and returns than guess the shape now. 1H can post the shape as a `question` to 0B or main.

## Notification kinds (main's question, p5)

- "forum post" and "session started" are cheap: the server sees both (the `forum-post` call, and a Claude tab opening). I'll add kinds `forum` and `started` to the history only, not as toasts, since whether they toast is 1G's call and today every history entry is one that toasted. Text is the post's first line (with who and kind) and the session's name.
- "decision added" isn't cheap: decisions live in the plugin, and InOut never hears of one. The plugin can already add history entries through its toasts (kind `plugin`); 1G can filter those by plugin name, or ask the plugin to send one per decision.

## Left to the builder

- Exact cut lengths and field order inside `SessionRecord`.
- How the fake Claude prints its fake conversation (enough for the captures to look like S05's terminal, nothing more).
- Whether Top level remembers a last tab (not needed by any board).

## Approaches considered

| Point | Picked | Set aside, and why |
|---|---|---|
| Push or pull | push on `tabs` | pull on highlight: a round trip per j/k and a stale moment; column 2 rows want some facts too |
| Branch | read `HEAD` ourselves | `git rev-parse` every 2 s per tab: a process per tab per tick |
| Record lookup | glob, then keep the path | compute the plugin's repo key: copies a rule kept in two other places |
| Last-opened | per user, in work.json | per window: lost on restart, no case where it's better |
| Driving states | fake `claude` binary running real hooks | a debug op to set state: test-only server surface, skips the real path |
| Forum new count | count of posts seen | time last opened: ambiguous in the same second |
