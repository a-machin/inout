# What a project is about, and one count of the sessions at work

The user, 23 December, on the top of column 2: "the project summary here isn't really "What is this project about" it's more "What's going on" - not the same thing". And on the top bar: "the amount of projects working reports 10 at the top bar, but that doesn't make snese?"

## What a project is about

Column 2 had no text of the project's own. It showed its main agent's session summary, which that agent rewrites as it goes.

    InOut split panes
    See two or more sessions side by side
    in one window.
    Now: prefix s being fixed after review

- **Where it's kept.** `about` in the project's own `settings.json`, with its colour, agent and model. That file, its tool (`settings`) and telling the windows belong to the project settings work. Its page will be where the user edits it.
- **Under it, dimmed,** the main agent's now line: `Now: ...`, or `At 14:02: ...` when the user has typed something since it was written. With no now line it's `Main agent: ` and its summary or its state. The summary is no longer shown where the now line is, as that is what was read as the project's purpose.
- **With none** it says "No description yet. Ask its main agent for one." It never falls back to a status.
- **Today's projects.** The next prompt a main agent gets carries one short request to write it. That's about 90 tokens and one tool call per project, once, on a turn it was taking anyway. Nobody is woken for it. `work.json` remembers it was asked (`aboutAsked`), so one that doesn't answer isn't asked again. It's told to use `ifEmpty`, which only fills an empty one: if you've written one by then, even an empty one, yours stays and it's told there's one already. That's checked as it's written, with the project's settings locked. When you ask an agent for one yourself it leaves `ifEmpty` out, and yours is replaced. A main agent that an older InOut started is skipped until it's started again, because it hasn't got the tool, and reloading its tab leaves the same Claude running. So is one whose project's `settings.json` has a mistake in it.
- **Elsewhere.** The project picker, the palette's line for a project, the main agent's card in the Overview, `projects_list` and `project_status`. A session is told as it starts, before anything else about its work.
- **Sessions.** A session's summary had the same mix-up: InOut's own summary prompt asked for "what this session is about and where it is". It now asks only for what the session is for. The decisions plugin's tool says "what has been done and what is happening now"; that is in its own repo, and its main agent has been asked to change it.

## Counting the sessions at work

The top bar counted the Overview's cards, which left out every main agent, and left out a session at work if anything of its was also waiting. All projects counted every session.

- One count, `sessionsWorking`: every session at work, main agents and the main harness included. The top bar, All projects, the counts over Everything's lists, the Overview's Working filter and Catch me up all use it.
- The top bar says `22 sessions working` while there's room, else `22 working`. A click shows that many cards, so main agents have cards now.
- A session that works and waits is under both Working and Waiting in the Overview, so each filter's number is how many are so, and they can add up to more than All. Done works the same way.
- Everything's lists and Catch me up have each session once, under waiting first. Catch me up says how many of those at work are above: `IN PROGRESS · 22, 5 of them above`.
- Waiting in the Overview is the bottom bar's list, so it has the floats' shells that wait as well. They're under no other filter, as no count of the sessions at work has them.
- A session blocked on a decision was in All projects' ✦ but not in its own project's. It's in both now.
- The count is one pass over the tabs with nothing copied, in place of working out every project's rows at each drawing.
