# Any session can do what main agents do, once you say yes

The harness and main agents can make and archive projects and move, rename and close any tab. Every other session was refused, so asking the session in front of you to "archive the kitchen timer project" ended with it telling you to go elsewhere. Now it asks InOut, InOut asks you in its window, and your yes makes the call go through.

## What it covers

| Asked for | The question says |
| --- | --- |
| Make a project, or start a main agent in one | Its name, what it's about, the role and folder. What its session is first told shows at `v` |
| Archive a project | Which sessions and shells close, and anything half typed in them |
| Restore a project | Its name |
| Set a project's repo | The repo it has and the one it would have |
| Give a repo a main agent | The repo and the project it goes in |
| Add a role | Its name and description. The whole file shows at `v` |
| Move, rename, close or flag a tab the session didn't open | The tab, its number and project, and what changes. For closing, that what runs in it ends, and any question or half-typed text in it |
| Change a setting of a project the session isn't in, or undo a change to one | The value now and the new one |
| Go to a main agent that isn't running | That it starts |

Any session can now list roles and read another project's settings, with no question.

## Rules

- The harness and main agents carry on as before, with no question. Going to a main agent that isn't running is the exception: they were refused before, and are asked about too.
- The call is made first as it always was. You're only asked when who's asking is all that stops it, so a wrong name or an archived project is refused without a question.
- With no InOut window open it's refused at once. With no answer in 10 minutes, or a no, nothing changes.
- A yes is for what the question said. If that has changed by the time you answer, such as another session opening in the project or tab 4 now being a different tab, nothing is done and the session is told to try again.
- A yes is used once, by that call from that session. The session's other calls of this sort wait while it's used.
- You're only asked for a program running in the tab the call says it's from.
- A project with a session working in it still can't be archived, whoever asks.

## Always asked, whoever wants it

Five more actions agents can run (`run_action`, `inout act`), which ask you even when the harness or a main agent makes them, as each reaches into work that's going on:

| Action | The question says |
| --- | --- |
| `reload-tab` | The tab, and whether it keeps running or has to restart its program, which cuts off what it's doing |
| `reload-all-tabs` | The same for all of them, how many there are and how many have to restart |
| `carry-on` | That "carry on" is typed into every session stopped by a failed sign-in, or by a usage limit that has lifted, with the names of those stopped now |
| `finish-up` | How many sessions are working and which, what being told costs, and any that can't be asked |
| `finish-up-undo` | How many would start, who was asked, and which projects have their budget lifted |

They do just what your own keys do. A session that stops while the "carry on" question is up is carried on too: the names are how things stand when you're asked, and your yes is to all that are stopped.

## Not covered

- Typing into a tab the session didn't open, and reading tabs it can't read now. A yes there would be to words that InOut can't judge.
- The harness's earlier conversations, and growing a one-session project, which stay as they are.
- An agent with a shell runs as you, so this guards against mistakes and not against one set on getting round it.
