# Any session can post to and read any project's forum

A small change. Today `forum_post` and `forum_read` only ever act on the calling tab's own project (`projectCaller` in `internal/server/calls.go`), and a tab at the top level is refused with "this tab isn't in a project". A builder in the InOut project that finds something the redesign project's screen check needs to know can't tell that project's forum, so the user passes it on by hand.

## What changes

- `forum_post` and `forum_read` take an optional `project`: a project's id, or its name (case ignored). Left out, they act on the caller's own project as before. A tab at the top level may name any project; without one it is told to ("this tab isn't in a project, so name the project with project").
- A name that is no project is refused, so a typo never makes a folder (`../../etc` included). Posting to an archived project is refused; reading one is fine.
- The post stays the real author's: `From` keeps the tab, key and title, and gains `Home`, the author's project name ("no project" for a top-level tab). It is only set when the post is made outside the author's own project, so a post from inside looks as it always did. `From.Name()` adds "(from InOut)", which is what the forum, the hook's delivery and the wake prompt show.
- The answer to a post that names nobody says which project, e.g. "no open session in Redesign is named main, so nobody was woken for it".
- Unchanged: the forum tab only posts in its own project; nothing posts as A (key `A`); the board and notes tabs don't post.
- **Settled by the user (d374):** from outside, a post is for the project's main agent and no one else. `affects` is `main` whether or not it was given; any other name ("1B", "all", a session key) is refused and nothing is posted. The post wakes the main agent under the usual safety rules (idle, not on screen, nothing unsent), and the main agent decides what to do. A reply goes back the same way, with `project` set to the author's project.
- History entries for an outside post start "(from InOut)".
- Tool descriptions in `internal/mcp/server.go` say it. `internal/mcp/instructions.go` and `internal/cli/hook.go` are left alone: the user has uncommitted edits to both on main.

## Approaches

1. An optional `project` argument on both tools (picked: one place, nothing else about how posting works moves).
2. Let every session post to any project by naming it in `affects` ("redesign:main"). Set aside: `affects` is a list of who is woken, and a project in it would make a forum key mean two things.
3. A new tool for outside posts. Set aside: a second tool with the same fields and rules.

## Overlap

- "Harness can reach every session" (tab f1b9047e942eb116): widens `send_to_tab` and `close_tab` (`scope.go`, their handlers and descriptions, `harness.md`). This change touches only the forum handlers, `forumTarget`, and the two forum tool descriptions.
- Redesign implementation (`internal/app`): untouched. The forum view reads `Name()`, so "(from InOut)" appears there with no change.

## Tests

`internal/server/forumany_test.go`: a post by id and by name lands only in the target forum, for main whether or not it said so; anything else in affects is refused; with the author's tab, key, title and `Home`; naming one's own project is ordinary; a top-level tab posts and reads with a project and is told to name one without; unknown and archived projects are refused; the forum tab and key `A` can't use it; the nobody-was-woken answer names the project; the wake prompt names the project. `internal/mcp/forumany_test.go`: the argument is sent when given and left out when not.
