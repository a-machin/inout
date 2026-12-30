# Repo main agent Implementation Plan

> **For agentic workers:** use superpowers:executing-plans, task by task.

**Goal:** a repo's home project has a main agent in the `repo` role, a memory its sessions can read, and sight of the repo's projects.
**Architecture:** new server code in internal/server/repohome.go; small hooks in standing.go, harnesscalls.go and calls.go; two MCP tools.
**Tech Stack:** Go.
**Spec:** docs/superpowers/specs/2026-12-22-repo-main-agent-design.md

## Global Constraints

- No new power to read, type into or close tabs. Keep edits to calls.go small. Leave internal/mcp/instructions.go alone (the user has uncommitted changes to it).
- Tests use temporary HOME, state and config folders.

## Review Focus

- A standing `cwd` in a worktree: the home is the main checkout.
- Two standing entries in one repo: the first is the home, the second still starts, as `standing`.
- An existing memory.md is never written over.
- A home's main agent calling project_set_repo with another repo: it still sees only its own.
- A float over a session calls repo_memory: it counts as that session.

### Task 1: homes at launch, the role and memory.md

Files: internal/roles/builtin/repo.md, builtin_test.go; internal/server/standing.go, repohome.go, repohome_test.go.
Produces: `mainRole(role string, p work.Project) string`; `(s *Server) makeHome(p work.Project, repo string) (work.Project, error)`; `ensureRepoMemory(project string) error`.

- [ ] Tests: standing cwd in a repo subfolder and in a worktree sets Home to the root, role `repo`, memory.md made; a named role is kept; second entry in the repo is `standing`; existing memory.md unchanged; no cwd or no git means no home.
- [ ] Fail, implement, pass, commit.

### Task 2: repo_home_create

Produces: op `repo-home-create`, args `{repo, project, name}`, answer `{repo, project, tab}`; `(s *Server) resolveRepo(repo string) (string, error)` shared with project-set-repo.

- [ ] Tests: makes a home, called twice gives the same one, reopens a closed main; marks an existing project and leaves its main's role; each refusal in the spec; refused for a non-harness caller, with nothing made.
- [ ] Fail, implement, pass, commit.

### Task 3: repo_memory, project_status, whoami, projects_list

Produces: op `repo-memory` (text); `projectStatus.Repo`, `.RepoProjects []projectStatus`; `listedTab.RepoHome *repoHome`; `projectSummary.Home`.

- [ ] Tests: each caller allowed and refused as in the spec, and the Review Focus lines.
- [ ] Fail, implement, pass, commit.

### Task 4: MCP tools and docs

Files: internal/mcp/server.go and tests, internal/plugin/catalogue.go, internal/roles/builtin/harness.md, README.md, internal/app/testdata/help.golden (it shows the README).

- [ ] Tests: tool list, args sent (`repo` made absolute when it has a slash).
- [ ] Fail, implement, pass, commit. Then the full suite, and a fresh review of the diff.

### Task 5: REPO, PROJECT and SESSIONS in column 2 and the project float

Not to be started until main says so (rd-onscreen may be changing the same rows). Merge main first. Rules: the last section of the brief.
Files: a new file in internal/app; a protocol message so the user's window can make a home; docs/design-guidelines.md; README.md.

- [ ] Tests: rows and their order in column 2 and the float; the home project shows its main agent once; the offer row when there's no home; no REPO without a repo; next/previous, numbers, clicks, folding, narrow window.
- [ ] Fail, implement, pass, commit. Three screens as text in the final post.
