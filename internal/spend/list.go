package spend

// This file is the list of what spends tokens. Something new goes on it with
// what it is and what it does on low, and calls Start, Asked, Text or MayWake
// before it spends any. source_test.go fails until it does.

// Use is one thing that spends tokens: a model call, a turn started in a
// session, or text added to one.
type Use string

const (
	Records        Use = "records"
	AskCards       Use = "ask-cards"
	ImprovePrompt  Use = "improve-prompt"
	Weekly         Use = "weekly-improvements"
	FirstMessage   Use = "first-message"
	AboutAsk       Use = "about-ask"
	ForumWake      Use = "forum-wake"
	Stopped        Use = "stopped-part-way"
	SamePlace      Use = "same-place"
	PointsNote     Use = "points-note"
	FinishUp       Use = "finish-up"
	CarryOnAt      Use = "carry-on-at"
	Closing        Use = "closing-questions"
	WaitEnded      Use = "wait-ended"
	DevServers     Use = "dev-servers"
	DevServerCopy  Use = "dev-server-copy"
	Goes           Use = "goes"
	WorktreeGone   Use = "worktree-gone"
	ManyPrograms   Use = "too-many-programs"
	StoppedCommand Use = "stopped-command"
	LooseEnds      Use = "loose-ends"
	Tour           Use = "tour"

	FinishLooseEnds Use = "finish-loose-ends"
	Corrected       Use = "corrected"
	TakenOut        Use = "taken-out"
	WhoIsWoken      Use = "who-is-woken"
	DecisionChecks  Use = "decision-checks"
	DecisionsBack   Use = "decisions-back"
	DecisionsStart  Use = "decisions-start"
)

// OnLow is what low does to a Use.
type OnLow string

const (
	Stops   OnLow = "stops"
	Shorter OnLow = "shorter"
	Held    OnLow = "held"
	Kept    OnLow = "kept" // for text and wakes alone: Start and Asked refuse it
)

// Entry is a Use on the list.
type Entry struct {
	Use  Use
	What string // what it is, in plain words
	Low  OnLow
	Why  string // what low does in more words, or why it's kept
}

var list = []Entry{
	{Records, "A small Claude writes what each session is about, after each of its turns", Stops,
		"The last one stays, with when it was written. The user can ask for one."},
	{AskCards, "A small Claude writes up the answer to a quick question, after each of its turns", Stops,
		"The answer is in the question's own tab. The user can ask for a card."},
	{ImprovePrompt, "A Claude rewrites what the user has typed as a clearer request", Stops,
		"It's only ever asked for, so it always goes ahead."},
	{Weekly, "A Claude session looks back at the week and suggests changes to the user's instruction files", Stops,
		"None starts by itself. The user can start one."},
	{FirstMessage, "The first message InOut sends the harness and a standing project's main agent", Stops,
		"The session opens and waits for the user."},
	{AboutAsk, "A main agent is asked once to write what its project is about", Stops,
		"The user can write it in the project's settings."},
	{ForumWake, "A forum post starts a turn in the session it names, and one to all in up to three that wait for it: who wrote the post it answers and, when its author wrote that one, who answered it", Held,
		"A post marked as able to wait comes with the session's next turn, and never wakes it. One to all wakes nobody, and its author is told so. The others still do."},
	{Stopped, "A main agent is told that a session under it stopped part way", Kept,
		"The work would stay stopped, with nobody told."},
	{SamePlace, "A session about to edit what another has changed is told so, in a line of about 50 tokens", Stops,
		"No session is told. The rows are still marked, as that comes from git."},
	{PointsNote, "A session is asked to answer each point of a message that has several, by its number", Stops,
		"The points are still listed, and ticked off when the session happens to answer by number."},
	{FinishUp, "Working sessions are told to finish up and stop, and later to carry on", Kept,
		"Only the user asks for it, and stopping is what saves tokens."},
	{CarryOnAt, "Stopped sessions are started again at a time the user picked", Kept,
		"Only the user can set it, for a time they pick. Each session it starts reads its conversation again."},
	{Closing, "With askClosingQuestions on, which it isn't until the user turns it on, a session that has done real work and gone quiet is asked what it didn't test, what the next one should know and what got in its way", Stops,
		"Nothing is sent. The user can ask a session by hand."},
	{WaitEnded, "A session is told that something it asked InOut to wait for has ended, and each is told as it starts that it can ask", Kept,
		"The session asked for it, and would otherwise use more by looking again and again."},
	{DevServers, "A session starting in a project with dev servers is told their names and how to get the one that's running, in at most 60 tokens", Stops,
		"No session is told. inout dev still answers one that asks, and the servers still show in the sessions list."},
	{DevServerCopy, "A session about to start a second copy of a dev server that's running is told where that one is, in at most 150 tokens", Shorter,
		"It's stopped just the same, and told in at most 50, without the folder it runs from."},
	{Goes, "Two to four sessions are started on one job, each told in about 200 tokens how to go about it and that it's one of several", Kept,
		"Only the user starts them, or says yes to an agent's, and is told each time what they cost."},
	{WorktreeGone, "A session whose worktree has gone is told, as the user opens it in another folder or has the worktree made again, where it is now, in about 80 tokens", Kept,
		"Only the user's answer starts it. Without it the session could edit or commit on the wrong branch."},
	{ManyPrograms, "A main agent is told, once, that a session under it has a command starting programs without end, which starts a turn in it", Stops,
		"No agent is told. The user still gets the red line and the notification, and only they can stop the programs."},
	{StoppedCommand, "A Claude whose command the user stopped, as it was starting programs without end, is told so in about 40 tokens, with the command's own result or whatever it's next sent", Kept,
		"Only the user's yes to stopping it sends this, and it starts no turn. Without it the Claude may run the command again."},
	{LooseEnds, "Each session is told as it starts, in about 45 tokens, to record what it leaves undone in work it finishes, and does so with a tool call", Stops,
		"No session is told. The tool is still there for one that's asked to use it."},
	{Tour, "A session is asked for a tour of the change it made, in one turn", Stops,
		"It's only ever asked for, so it always goes ahead, and the question says what it costs."},
	{FinishLooseEnds, "A session is sent back to finish the loose ends it recorded", Stops,
		"It's only ever asked for, so it always goes ahead."},
	{Corrected, "A session that read a forum post its author has corrected since is told once, with its next prompt or tool call, in at most 150 tokens", Shorter,
		"It's told in at most 60, without the old words. Going on with what was withdrawn would cost more."},
	{TakenOut, "A session given others' words with characters in them that don't show is told how many were taken out, in at most 30 tokens each time", Kept,
		"It's rare, and what's taken out nearly always costs more. Without it the session would take what's left for the whole."},
	{WhoIsWoken, "A session that posts to the forum is told which finished sessions the post wakes and which it doesn't, in at most 400 tokens and mostly under 80", Shorter,
		"It's told only the names, in at most 200. Without them sessions can wait for a post they already have."},
	{DecisionChecks, "A small Claude reads each decision a session puts to the user, for whether it's clear, new and as easy to undo as the session says", Stops,
		"The decision opens marked as not checked, and one the session would have settled itself waits for the user. The user can ask for one to be checked."},
	{DecisionsBack, "A session that asked the user something in chat is sent back once to put it in the decisions pane", Stops,
		"The user is told of the question instead."},
	{DecisionsStart, "A session that has put decisions to the user is given their list as it starts again", Shorter,
		"It's told only how many aren't finished with, and to ask for the list before it adds or acts on one."},
}

// List is everything that spends tokens.
func List() []Entry { return append([]Entry(nil), list...) }

func find(u Use) (Entry, bool) {
	for _, e := range list {
		if e.Use == u {
			return e, true
		}
	}
	return Entry{}, false
}

// Listed is u's entry, one that stops when it isn't on the list.
func Listed(u Use) Entry {
	if e, ok := find(u); ok {
		return e
	}
	return Entry{Use: u, Low: Stops}
}
