# Go to what was just started

The user asks an agent for a prototype, it says "I've started a session", and their next message is "take me there". InOut knows which tab that is, so a key can do it. The user said yes to this if it solves the case where an agent starts six sessions at once.

Status: built, tested and tried by hand.

## What the user sees

- **One opened:** the bottom bar says "just opened Photo prototype ^⇧g go there". `^b g` is the same key.
- **Several opened:** "just opened 6 sessions in Recipe app ^⇧g pick one". The key lists them, newest first, with each one's name and project. It never jumps to the last of six.
- **The palette** has "Just opened: ..." as its first row.
- The window never moves unless they ask.

## Our calls

- **A question wins the key.** `^b g` goes to the toast's session, then to what needs the user, as it does today. It goes to what was just opened only when it would otherwise have done nothing. While something waits, the session they're on included, the line shows without a key, and a click or the palette goes there.
- **How long:** a minute from the last one opened, or until they've been there. Going to one of six leaves the other five.
- **Grouping:** everything agents have opened since the line came up is one line, whichever agent it was. Two agents at once would otherwise need two lines. The project is named only when they're all in it.
- **The list keeps its rows** while it's up: another session opening doesn't move the row they're about to pick, and the minute running out doesn't close it.
- **The palette's highlight doesn't start on the new row.** The palette then enter goes back to the last session today, and that shouldn't change for a minute because an agent opened something. It's one press up.
- **A project goes by its own name**, not "Project harness", which is what its session is called elsewhere.
- **The line takes room from the hints.** In a bar of about 90 columns most of the hints and the plugins' badges go for that minute. What's waiting keeps its place.
- **Never purple.** The line is muted, with the name in the ordinary text colour.
- **Shells count.** An agent opens one for the user to type a password in. With a shell among them the line says "tabs", not "sessions".

## How it knows

The server marks a tab as an agent's when the tab that opened it is a Claude's, has a Claude running in it, or runs another agent (`byAgent` on the tab's record and in the list windows get). `openedBy` can't say it: it's left empty for a main agent put above another, and set for a tab opened from the user's own shell. A closed tab doesn't keep the mark, as it's the user who reopens one.

The window compares each tab list with the one before. The first list a window has is no news.

## Token use

Token use: none, ever. It's worked out from the tab list InOut already has. No model is called, nothing is typed into a session and no hook gains any text, so the low setting has nothing to turn off.

## Cost

One timer for each time something is opened, none otherwise. No file or git reads.

## Not covered

- Another agent (Codex, say) run by hand in a shell InOut didn't start it in: InOut doesn't know that shell has an agent, so what it opens has no line.
- A Claude typed into a plain shell without InOut's hooks set up, for the same reason.
- With two windows open each has its own line, and going there in one leaves the other's.
- Tabs a plugin opens.
- A new main agent put into a project that was already there shows as that project having just been opened.
- Two agents opening tabs in the same second can have them listed the wrong way round, as InOut keeps the time in whole seconds.
- No history of what was opened before.

## When my turn comes

Once each, in this order. About 5 minutes, most of it the first compile.

```sh
go vet ./internal/app ./internal/server
scripts/test ./internal/app -run '^(TestSixOpenedByAnAgentAreAListNotAJump)$' -update
scripts/test ./internal/app -run '(?i)(opened|toast|gotoneedsyou|palette|strip|bar|hint|hover|tabhistory|waiting|amongthem|decisionjump)'
scripts/test ./internal/server -run '^(TestTheWindowIsToldWhatAnAgentOpened|TestAProjectAnAgentStartsIsSaidToBe|TestNewTabKeepsFocusAndSaysWhoOpenedIt|TestReopen.*)$'
```

The second writes two new golden screens, `just-opened-six` (the bar) and `just-opened-120x30` (the list), which I read before going on.

Then by hand, in a throwaway InOut with a made-up Recipe app: a stand-in main agent opens one session, then six; the key, the list, a click, and the line with a question waiting.
