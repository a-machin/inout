# Projects

Projects, their main agents, roles, and the forum.

## Projects

A project is a piece of work you launch ("AB-642", "Dev Env"), holding the Claude sessions and tabs working on it. Outside a project you're at the top level, which holds the harness and loose tabs (a shell to run something in). A project can hold tabs from any repo, and each tab keeps its repo's colour.

The projects list has every project under the repo its sessions are in, with the main harness and the top level first and archived projects folded at the bottom. A project made in a repo keeps it. Otherwise the repo is its main agent's, or failing that the one most of its sessions and shells are in, with a `?` after the project's name when they're spread over several. Going to a project with a `?` names them in the bottom bar, and telling the harness which repo it is settles it. At the right of each project is what its sessions are doing: `◌4 ●1` is four working and one that needs you. A repo's heading is its own project, the one with [the repo's main agent](#a-repos-main-agent), so going to the heading opens that. Click its arrow or press `space` to fold the repo: its marks then add up everything inside, and unfolded they're only its own project's. `■` in place of the arrow means it has no other projects. A repo with no main agent yet offers one on `enter` or a click, and asks first. Moving up and down the projects list switches the whole screen to each project as you go, like tabs, and each project remembers the session you had open in it. With All projects picked, the sessions list has the sessions from every project, under Needs you, Working and Finished since you looked.

In the sessions list the sessions that need you or are working come first, then the finished ones. Within each group they keep the order you've put them in (`J` and `K`, or `ctrl+alt+down` and `ctrl+alt+up`), and a session is indented under the one that started it when it sits right below it. The first nine are numbered, and `list_tabs` and `whoami` give each tab the number the sessions list shows, with its project. Next and previous (`ctrl+shift+n` and `ctrl+shift+p`) go through every row the sessions list shows, top to bottom and round again: the project's harness, notes and forum, the repo's main agent and board, then its sessions. They skip what's folded and never leave the project. With All projects picked they go through its lists, and at the top level through its notes and the loose tabs. `cmd+ctrl+shift+n` and `cmd+ctrl+shift+p` go through the projects list instead. Top level with no loose tabs shows its notes. `ctrl+shift+g` goes to what needs you in any project.

The line above the terminal says where you are (`inout › Decisions revamp › 5K1 Text box`), and adds "keys go to the program" when it has focus and there's room, or what has the keys instead, such as "copy mode".

### The project's summary

The sessions list starts with where the project has got to, so you don't have to open a session to know:

- what it's for, which is its description
- how far it has got: `12 of 22 done, 5 going` counts the project's own cards on the board, once one has been started
- how many decisions wait for you, whichever session asked, with the one that has held a session up longest (`◆ 2 decisions wait. Holding up 1C1`)
  When one session has them all and none holds it up, the count is only on that session's row, as `◆ 3`. The summary has it again while that row is folded away
- the sessions that need you for something else, and what for
- how many sessions are at work and how many have finished
- what finished last, a card moved to done or a `status` post in the forum
- what's next, the first card to do

With one session open, or only the main agent, the project's work is that session's. So how far it has got, what's being done and what's next come from its plan. When a second one starts, the summary goes over to the project's own.

InOut counts all of it, so nothing is asked of a model. With token use on low, what comes from the summary InOut wrote of a session says it's not updated. What isn't known is left out. In a short window what has finished goes first, and the decisions that wait move over the bar.

**Making one:** `n` in the projects list starts a new project. Type its name, and it starts with a main agent in the planner role. A new tab joins the project of the tab it was opened from, whether you or Claude opened it. From a repo's main agent, one you open joins the project the sessions list is on.

**Archiving one:** `a` in the projects list closes its tabs (asking first), keeps its folder and moves it to Archived, where `u` restores it. A project that has been finished and quiet for a while archives itself, and then its tabs stay open, hidden with it (see `archiveAfterHours` in Settings and state).

**Its settings:** `.` opens them (see [A project's own settings](settings.md#a-projects-own-settings)).

**Switching:** the prefix then `o` lists the projects to go to, the top level first. The prefix then `shift+tab` goes back to the project you were in before, as `cd -` does, and again comes back. The top level counts as a project, All projects doesn't, and an archived project is passed over. Going to the repo's main agent doesn't count as leaving the project you went from, as the sessions list stays on it. It comes with no direct key; give it one in Settings, under Keys.

**Moving a session:** `m` on a session in the sessions list, or the prefix then `m` for the open one, lists the projects to move it to, with every tab under it. Dragging its row onto a project does it too: the row under the pointer is lit and the bar says where it would go. A group is only a label on its tabs.

Each project has a folder, `projects/<id>/` in the state folder, with its forum (`forum.jsonl`) and, for a planned project, what its main agent writes: `plan.md`, `common.md`, `decided.md`, `background.md` and a brief per workstream in `briefs/`.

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

### The harness

The harness is the Claude you talk to about any project: what's going on, starting new work, and taking you to the right tab. `ctrl+shift+space` opens it as a float over nearly the whole window from wherever you are, and closes it again. `esc` in it is Claude's.

Each project has a harness of its own, its main agent, and `ctrl+shift+s` goes to that one in the main area, in place of the session. Pressed again it goes back to where you were. If it isn't running, that key, or `enter` or a click on its row, starts it again in the conversation it was in.

The prefix then `space` and the prefix then `S` do the same two things. They also have rows, ✳ Main harness in the projects list and ✳ Project harness in the sessions list, which show them in the main area.

Tell it what you want to work on ("I want to do AB-927") and it sizes the work, makes a project, picks or writes the roles and starts the sessions, then says in a line what it did. Small work gets one session; big work gets a main agent in the planner role, which plans the split with you and starts a session per workstream under itself. Each of those calls is recorded as Claude's call in the Decisions tab. A one-session project that turns out bigger asks you before a planner is put above it.

It works in the `harness/` folder in the state folder. When you open it after it has sat idle for `harness.freshAfterMinutes` (30 by default), or after it was closed, InOut starts a fresh Claude in its tab, which reads `memory.md` there first. It saves only what the next one would need and couldn't find in InOut, and can search its earlier conversations when the memory doesn't have the detail.

`memory.md` is a plain file you can edit. An entry is one line starting with `- `, and any more lines of it are indented. Entries under `## For good` stay until someone removes them. Entries under `## For now` say when they end, as `(until 2026-12-31)` (the last day it's kept) or `(until project some-id is archived)`. Before each fresh Claude, InOut moves the ones that are over to `memory-ended.md` beside it, and gives any with no end two weeks. An entry naming a project that doesn't exist counts as over. The rest of the file is left as it is.

### Standing projects

"Projects that are always there" in Settings (`standingProjects` in `settings.json`) lists projects that should always be there, each with a main agent. Add, change or remove one there; each session InOut starts for them uses some of your plan, even on days you don't open it. Removing one from the list leaves the project and its session as they are. At every launch InOut makes any that are missing: a project with that name if there is none, and a main agent in it if it has none. It only runs at launch, not when settings change. The default is an empty list.

```json
"standingProjects": [
  {"name": "Recipe app", "cwd": "~/code/recipe-app",
   "prompt": "This is the Recipe app project, for anything about the app in ~/code/recipe-app. Read notes.md in this folder if it's there, then wait for me."},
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
 ✳ Project harness
 ✎ Notes
 # Forum

 REPO
 ✳ inout main agent        ◌
 ☐ Board               3 · 1

 SESSIONS 2             +new
 1 1A1 Sending             ◌
 2 zsh
```

`3 · 1` on the Board row is three cards to do and one in progress. `◌` is a session that's working.

Going to it from another project leaves the sessions list on that project, so its sessions, numbers and keys stay the ones you had. In the window the home is called what the repo's folder is, whatever its own name, and it can't be renamed in the projects list. Two repos in folders of the same name show the folder above too (`work/app`). Picking the home itself, on the repo's heading in the projects list, in the project picker or in search, lists the home's own, and so does opening the agent from Everything or the palette. In the home its main agent shows once, under REPO. In a repo with no home the row reads "No main agent · add one": enter or a click makes a project named after the repo, with its main agent, and leaves you where you are. When the main agent has stopped its row says so, and enter or a click starts it. A project in no repo has no REPO, and its board is under its forum.

### Roles

A role is what a session is started as: a Claude Code agent file (Markdown with frontmatter, as in `~/.claude/agents/`) in `~/.config/inout/roles/<name>.md`, with InOut's own fields under `inout:` (`plugins` for the Claude Code plugins left on, `label` for the tab). Every role is a full agent: InOut doesn't take tools away, so a role's prompt says what it must not do. `tools`, `disallowedTools`, `inout.mcp` and `inout.skills` in a role file are ignored. InOut copies the roles it ships into that folder when no file of the same name is there and never overwrites them, so edit or add roles like any file. A change applies to sessions started after it. The harness writes a new role when none fits.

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
