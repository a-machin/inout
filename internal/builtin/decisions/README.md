# Decisions

The plugin built into InOut that gives Claude a decisions pane: questions, decisions and review findings go there instead of into chat, and you answer them there. It's on from the start. `inout plugin off decisions` turns it off and `inout plugin on decisions` turns it on again, with the decisions kept.

Decisions are kept in `~/.claude/decisions`, a folder for each repository, and what the plugin itself needs in `plugin-data/decisions` under InOut's own data folder.

## The Decisions tab

`D` after the prefix opens it in the global float from any session (`ctrl+shift+d` too, while the lists have the keys). With a session open, `ctrl+shift+d` opens that session's strip and steps in; `D` there opens the float, and esc comes back. It's one program that keeps running, with three views:

| View | What it shows |
| --- | --- |
| Waiting | What waits for an answer in every session, the session you came from first, then Claude's own calls since you last looked |
| Big picture | The same decisions kept together by project, with how many each project has beside them (`tab` counts them by kind) |
| Dashboard | Every decision on record, by piece of work, with what waits for you first |

It opens on the Dashboard, on the first decision waiting in the piece of work the tab you came from last asked about (or the newest in that tab's repo when it has asked nothing). When nothing waits there it opens on the first work that has something, and when nothing waits anywhere, on the work you came from. Coming to see one decision opens it in Waiting. `g` goes to the next view and `G` to the previous. The two lists are as you left them, or start on the session's first decision when you come from another one. A half-typed answer is kept either way and its row says "draft". It's saved as you type, in the strip as well, to `<id>.draft.json` beside the decision, with any images you paste, so it's still there after a restart.

A row beneath the session is always there. With something waiting it has the first decision's title and how many more there are, and with nothing it says "None pending". Click it or press the key it names (`ctrl+shift+d`, or whatever you've set for `decisions.session`) to answer the first one, or to see this session's list when nothing waits. A shell has the row only once you press the key there. Use `h` and `l` to change decisions, `j` and `k` to explore options, a number to pick one, `m` for details and `t` to ask Claude. The details sit beside the question from 160 columns, and above it on a narrower screen when that leaves six rows of chat. Press `esc` to leave a text box, then `esc` to return to chat. `ctrl+shift+k` always goes back to chat.

Under a project's main agent it has every decision waiting in the project: its own first, then its sessions', each with who asked ("from Colour dials"), and one that blocks before any that doesn't. Your answer, and `t`, go to the session that asked. Under any other session it has that session's own. With none of its own but some in the project it says "None here · 2 waiting in this project", and the same key opens those. "None pending" is for a project with nothing waiting. Only sessions with a tab open count here; what a closed one asked is in the float.

The strip shows every option open, with what happens, its pros and cons, and why it was or wasn't Claude's pick. When it needs more rows than InOut gives it, it scrolls with the option you're on. Each decision opens with its sections in full, and `tab` shows less. `h` and `l` move between the decisions waiting for you. `C` shows Claude's calls and `S` everything this session has asked, in place of the decision: `b`, esc or the same key goes back to it, and `D` opens every session's. All three can be clicked at the end of the row. Enter on one of Claude's calls opens it like a decision: pick another option and press Enter to overrule it, `a` agrees and `b` goes back to the list.

In the strip, Enter sends the answer after five seconds and goes to the next decision waiting. Each answer has its own five seconds. Its tab stays in the row, dim, counting down (`↺ d451 4s`), until it's sent. Go back to that tab to read the answer, and press `u` there to take it back. It waits for you again, counted like any other, with your pick and what you typed still there, and its tab says "draft". On another tab `u` takes back the newest one. With InOut's motion off, the bars that run down elsewhere are seconds too. If the plugin restarts in the middle of the five seconds, the answer waits for you again in the same way. An answer that was saved but not sent keeps its tab: Enter sends it, and `s` sends them all.

If the decision you're on goes and you didn't answer it (the session took it as its own call, say, or withdrew it), another takes its place. Keys and clicks do nothing there until you've paused for a second, so an Enter meant for the first can't answer one you haven't read. A line says why the first one went. It's the same in the float. Esc still works, and so does `u` unless you were typing in a box.

Two kinds of decision are answered by changing what Claude wrote rather than picking an option:

- An edit has text Claude drafted, such as a commit message or a reply. `e`, enter or a click puts the cursor in it, and enter sends your text. `a` sends it as written. Claude gets the whole text back, and lists say "edited, 3 lines changed" or "as written".
- An order has two to nine things in the order Claude suggests. `j` and `k` pick one, `J` and `K` (or shift and the arrows) move it, and enter sends your order. Dragging a row or clicking its ▲ ▼ moves it too. In the Decisions tab on a small screen the project and the details are a line each, so the list has the room, and `tab` shows them. `a` sends Claude's order. Claude gets the list back numbered, with what moved.

InOut's bottom bar shows the keys that work at the time. The main ones:

| Key | What it does |
| --- | --- |
| `g`, `G` | Next and previous view, unless a decision is open. A click on a view's name goes to it |
| `enter` | Opens a decision, or sends the answer |
| `1` to `9` | Picks an option, or an item in an order |
| `c`, `a` | Adds a condition to the option picked (or your own answer), asks Claude about it. A condition left with `esc` shows under its option and goes with it |
| `e` | Edits the text in an edit |
| `J` and `K` | Move the item you're on in an order |
| `a` | On an edit or an order, sends what Claude gave |
| `s` | Sends a session's answers |
| `u` | Takes back what was just sent, for a few seconds |
| `v` | Has a model check a decision that none did, as InOut's token use was low, in the float or the strip |
| `x` | Marks a decision or a task not needed, in the float or the strip. It asks why first; enter skips that |
| `b` | Back to the list |
| `o` | Open the selected decision under its session |
| `h` and `l` | Previous and next decision in the session |
| `j` and `k` | Move between options |
| `t` | Ask Claude about the decision |
| `tab` | Shows more of a decision, or less. In the pane, once there's no more to show, it moves to the box for asking Claude and back |
| `p` | Opens the decisions pane, on the open decision or on every session |
| `esc` | In a text box, stops typing and keeps the text. On a decision, returns to the list or its card. On the list, closes the float |

A decision stops counting as waiting on you once its session has had no tab open for a day, or has none open and its InOut project is archived. Waiting and the big picture keep those in a grey folded group at the bottom: enter opens it, and `x` there marks one not needed straight away. Unarchive the project or reopen the session and they count again.

On the Dashboard, work with something waiting is first in its repo, and its repo is first. Its row says "◆ 2 · 7" for two waiting out of seven. A piece of work shows what waits for you first, then your answers and Claude's calls, then "▸ 2 withdrawn or replaced", which enter or a click unfolds.

Enter or a click on a decision opens it as Waiting does, and `esc` or `b` goes back to its card, scrolled as you left it. After an answer the next decision waiting in that piece of work opens, or the cards come back when none is left. `u` takes the answer back from there too. A settled decision is there to read and to ask Claude about, with what came of it underneath. One of Claude's calls can still be agreed with (`a`) or overruled, and an answer that hasn't gone to Claude yet can be changed.

| Key | What it does |
| --- | --- |
| `tab`, `→` or `l` | Moves the keys from the work on the left to its decisions on the right. `tab`, `←` or `h` moves them back. The side with the keys has its heading in colour and its row highlighted, and the other side's row is dimmed |
| `j` and `k`, `↓` and `↑` | Moves within that side |
| `pgdn` and `pgup` | Scrolls a page, for a decision taller than the screen |
| `enter` | Opens a week, the withdrawn and replaced decisions, or a decision |
| `a`, `c`, `s` | Shows or hides your answers, Claude's calls and superseded decisions |

The letters `h`, `j`, `k` and `l` follow InOut's vim setting.

Everything works by mouse too. Clicks open rows and pick options, and the wheel scrolls what it's over. A key named in the bottom bar or on an open decision can be clicked.

## How much Claude decides

Each InOut project has a step, and a session can have one of its own over it. Without one it follows its project, which starts on step 2.

| Step | What it means |
| --- | --- |
| 1 Nothing | Claude takes none of its own calls |
| 2 The easy ones | Claude takes its own calls on what's easy to undo |
| 3 All but what's hard to undo | Claude takes its own calls on anything else |
| 4 Everything it can | Claude takes its own calls on everything that stays on this Mac |

On every step, 4 too, a session is told to ask you before a push, a pull request, a deploy or a message to someone. Questions, and things only you can do, always wait for you.

There are three ways to change it:

- Under a session in a project, the strip's bottom border always has the project's slider, and so does the big view's for the session you're looking at there. For one in no project it's the session's own. Click a stop, or press InOut's prefix then `U` for the sliders themselves.
- In InOut, the sliders set the project's step and the session's own.
- In the pane's list of every session, `t` moves the project of the session you're on to its next step, and says what that means. For a session in no project it moves the session's own.

A session's own step stays with its tab through `/clear`, a resume, and closing the tab and reopening it.

An agent can't raise a step by where it puts a session:

| What happens | The session's step |
| --- | --- |
| An agent moves it to a project on a higher step, or something running in a shell does | It keeps the step it was on |
| An agent starts it in a project with a step set | The project's, or the starting session's own step if it has one and that's lower |
| An agent starts it in a project with none set | Step 2, or the step of the session that started it if that's lower |
| An agent starts it and the plugin doesn't know which one | No higher than step 2, until it does |
| It's started from a shell that has never had Claude in it | No higher than step 2, or that shell's own step if it's lower. Once the shell has Claude in it, it goes by the rows above |
| An agent reopens a closed session | The step it had, or no higher than the project's if it closed while the plugin was off |
| An agent opens a second one from the same tab, or one whose tab is still open | No higher than that tab's step or the project's |
| You open it | The project's |
| You move it | The project's, unless you've set the session its own |
| A plugin opens it, or InOut can't say who did | No higher than step 2, or the step it had if it's a closed session brought back |
| Claude is started in a tab that's already open, and InOut can't say who by | No higher than step 2, or the step the tab was on if that's lower. If it's a closed session brought back, it keeps that when another tab starts Claude in it later |
| It's moved and InOut can't say who did | It keeps the step it was on if that's lower than the project's |

A move the plugin didn't see (it was off, or several came at once) counts as an agent's when it can't tell, so a session can be on a lower step than it should be, which the slider puts right. It can still miss a few, as InOut only says where a session was last: an agent moving one three times or more unseen, through a project on a lower step in the middle, a session whose starter moved unseen, and one closed and reopened twice unseen, which loses the step you set for it. It keeps the last 500 closed tabs, so once a closed shell on step 1 is older than those, what it started can go up to step 2. And a session InOut couldn't say who moved or reopened, but that was right to stay on step 4, leaves its tab on 4 for the next Claude started there by nobody known.

When its step changes, a running session is told in one line with your next prompt.

A session can ask for a higher step, as a decision (`askStep`). The plugin words its two options itself, such as "Yes, put this session on step 4, Everything it can", so you see what a yes does. Only your yes in the pane gives it one, once the session has been handed it: an answer it records for you doesn't, and neither does a yes with a condition.

serve keeps the steps in `session-steps.json` in the plugin's data folder and is the only one that writes it. It takes a change only from InOut or from a pane InOut opened as the plugin's own (not one a session opened in a tab), and an edit to the file while it runs is ignored and written over. Everything here runs as you, so this stops a session changing its own step in passing, not a program set on doing it: an edit made while the plugin is stopped would count, and so would a yes from a pane in a second InOut that a session ran. The steps from before (`steps.json`, by repository) are moved to each repository's projects the first time the plugin runs, the lowest for a project in several. A project first seen after that only gets an old step that asks more than step 2.

## The hook

`inout builtin decisions hook` is the plugin's own Claude Code hook, run by `inout plugin-hook` as a short-lived process (not inside serve). It reads the store itself and prints nothing on any error. It handles three events:

| Event | What it does |
| --- | --- |
| PreToolUse on `AskUserQuestion` | Turns the dialog down and sends Claude to `decisions_add`, so a question can't skip its checks. Stores nothing |
| Stop | When the last message asks questions in chat, sends Claude back with a reminder to use the pane, once per message (kept in `nudged.json` in the plugin's data folder). On low nothing is sent back: InOut flags the question, after asking serve whether it's about a decision in the pane (`claude/question`) |
| SessionStart | Adds the session's decisions_list text |

A Claude outside InOut's tabs has none of this. The older decisions add-on for Claude Code does its own work there. In an InOut tab that add-on does nothing when it finds the folder `plugins/decisions` in InOut's data folder, so InOut keeps one there while this is on, and takes it away once it's off.

## Testing

`scripts/test ./internal/builtin/decisions/...` from InOut's folder. The tests named `Live` ask a real Claude, and only run when their own variable says so.
