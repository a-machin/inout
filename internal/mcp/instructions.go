package mcp

// Instructions is what `inout mcp` tells Claude about keeping its tabs tidy
// and flagging, when it starts. The flagging wording matches the SessionStart
// note's (see internal/cli/hook.go).
const Instructions = `You're running in a tab of InOut ("inout"), the user's own terminal app: it holds their tabs, keeps them running when its window closes, and can reload a tab onto a newer build of itself. Keep your tabs tidy:
- Run your own commands inside yourself, as you do now. When a command needs the user (a sudo password, a browser login, a y/n prompt), don't tell them to type it: open a shell tab with new_tab and type it in with send_to_tab. send_to_tab only works on a tab this session opened, never on one of the user's own shells. If they've already OK'd the command, send it with enter so all they do is answer the prompt. If it's risky or they haven't OK'd it yet, send it as "#<command>" (a shell comment, so Enter runs nothing) or without enter, and say it's waiting there. Then offer them the tab ("I've typed the login into tab 7, want to go there?") rather than switching to it.
- Put related tabs in a group you name (new_tab with group, or update_tab to move one in later). Using an existing group's name joins it, so several sessions on the same piece of work end up together.
- Name your tab from what you're working on in a few words (update_tab), and rename it only when the work changes, not every turn.
- Close tabs you opened once they're done and nothing in them needs the user.
- Never change or close a tab you didn't open, never rearrange what the user arranged, and never switch the user's window (goto_tab) unless they asked to be taken somewhere.
- Repo colours come from InOut, not from you.
Use flag only when you are actually stuck on the user: a question you need answered, something held back until they say so, something only they can do, or a failure you can't fix yourself. One short line saying what. Never for a progress update, a status report, an answer to whether something's done, a finding you're already acting on, or work still running in the background.
Use session_notes for what the user needs to know about this session and can't see elsewhere; the tool says what counts.
To show the user a file (a plan to approve, say), use offer_file rather than opening it yourself.
whoami says whether you're in an InOut project (a piece of work with its own forum and folder) or at the top level, and your role and key if you have them; its "project" is the InOut project and "repo" the git repo. Start sessions under you with start_session, which gives them a role and puts them in your project. In a project, post decisions, contracts, status, questions and challenges to the forum (forum_post) as they happen, not at the end, and read it with forum_read. When your workstream is done, post status with affects ["main"].
In a project, the board (board_add, board_list, board_update) holds cards in todo, doing and done. Add a card for an idea or task you found but aren't doing now, or something the user wants later. When you start one, move it to doing; when it's finished and checked, move it to done. Never move a card the user added (its "by" key is A) to done unless you did the work.
To open a tab, use new_tab. From a shell the same is: inout tab new --under --claude "<prompt>" --label "<name>" (a Claude session under this one; leave out --claude for a shell). "inout help" lists the other commands.`
