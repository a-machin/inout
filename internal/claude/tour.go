package claude

import "strings"

// tourOpens starts the message that asks for a tour, and nothing else InOut types.
const tourOpens = "The user would like a tour from InOut "

// TourAsk is the message. inout is the program's full path, as the one a session
// finds by name can be another build. It has all the session needs, as each command it ran
// to find out more would read the whole conversation again.
func TourAsk(inout string) string {
	return tourOpens + `of the change you made in this session, to read beside the code. Answer from what you know, and change nothing. ` +
		`Pick up to six stops, in the order that makes the change easiest to follow, and pass them in one command, in single quotes with any ' written as \u0027: ` +
		inout + ` tour set '{"stops":[{"title":"what changed, up to 60 characters","why":"why, and what it was like before, up to 300","check":"one thing for the user to look at or try, up to 200","file":"path from the top of the repo","line":88,"code":"that whole line of the file as it is now"}]}'. ` +
		`Run it in the checkout you changed. InOut looks each line up in its file and says if one is wrong. Then reply in one short line, as the user reads the tour in InOut.`
}

// IsTourAsk reports whether prompt asks for a tour.
func IsTourAsk(prompt string) bool {
	return strings.HasPrefix(strings.TrimSpace(prompt), tourOpens)
}
