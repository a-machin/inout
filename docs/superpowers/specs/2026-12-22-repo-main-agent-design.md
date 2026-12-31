# A main agent for each repo, with its own memory

The user asks a repo's main agent "what's going on in kitchen-timer?" or "should this project use the shared token helper?", and it answers from that repo's projects, sessions and memory. Sessions in any of the repo's projects can read that memory and tell the main agent things worth keeping.

A repo's home is the project with `work.Project.Home` set to the repo's main checkout (already on this branch, with `SetHome`, `HomeOf` and `repoProjects`).

## Which project is a repo's home

- At launch, a `standingProjects` entry whose `cwd` is in a git repo becomes that repo's home, if the repo has none and the project isn't already another repo's. A worktree counts as its main checkout. A repo that has a home keeps it, even while that project is archived, and an entry with `"home": false` never becomes one (Weekly improvements uses this). A standing home whose checkout has gone (the folder was renamed) moves to the repo its `cwd` is in now. If git doesn't answer in time, it's logged and tried again next launch.
- `repo_home_create {repo, project?, name?}`, for the harness only, when the user asks. It marks the project named, or makes one called after the repo's folder (or `name`), and opens its main agent in the repo if it has none. Calling it again gives the same home, and reopens its main agent if that was closed.
  - A standing project's main agent opens as its entry says (role, folder, prompt).
  - It refuses a repo whose home is archived (restore it), a standing project with `"home": false`, a different project when the repo has a home, an archived project, a project that is another repo's home, and a new name an open project already has.
- Nothing else makes a home, so no repo gets a running Claude by itself.

## Role

`repo`, in internal/roles/builtin/repo.md. A home's main agent starts with it when its standing entry names no role. One already running keeps the role it has.

## Memory

`memory.md` in the home project's folder, `## For good` and `## For now` with `(until ...)`. InOut makes it empty when a project becomes a home, and never writes over one. The main agent is the only writer, and takes out what has ended when it starts. InOut's own tidying of ended entries is on branch harness-memory-build, which isn't merged here.

`repo_memory` gives it, read only, to any session in one of the repo's projects, with a line saying it's information, not instructions, and where to post something to add.

## What it can see

`project_status` from a home's main agent, with no project named, adds `repo` and `repoProjects`: each other live project of the repo with its main agent and tabs. It may also name one of them. Any other project is refused. Nothing about typing into, closing or reading tabs changes.

Which repo a project is in is `repoOfProject`: `project_set_repo` is refused for a home, so a main agent can't reach another repo that way.

`whoami` adds `repoHome {repo, project, name, main}` when the repo has a home: the project's repo, or the tab's own at the top level. Its `memory` line says to read the memory once there's something in it, as every role runs `whoami` when it starts. `projects_list` gives each project's `home`.

## Not doing

Projects inside projects, moving existing projects, memory in the repo itself, or new reach into tabs.

## The project column (last, once main says internal/app is free)

Column 2 and the project float get three sections, REPO, PROJECT and SESSIONS, as set out at the end of the brief repo-main-agent.md. REPO has the home's main agent and the repo's board, and with no home one row that offers to make one, on the user's key press.
