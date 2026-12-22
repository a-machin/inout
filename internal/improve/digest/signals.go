package digest

import (
	"path"
	"regexp"
	"strings"
)

// Text a user record holds that Ash didn't type.
var (
	reminders = regexp.MustCompile(`(?s)<system-reminder>.*?(</system-reminder>|$)`)
	bashInput = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
	// A message that starts with a tag is Claude Code's, and the rest are
	// typed by InOut: a session's first prompt under its key, and the prompt
	// that wakes a session for a forum post.
	notTyped = regexp.MustCompile("^(<[a-z][a-z-]*[\\s>]|\\[Request interrupted by user|Caveat: |You are `[^`\n]+`|New forum post for you from |This session is being continued from a previous conversation)")
)

const interruptedText = "[Request interrupted by user"

// Ash's push back on what Claude just did.
var (
	notPushback = regexp.MustCompile(`\b(no (problem|problems|worries|need|rush|thanks|thank you|idea|preference)|don'?t (worry|mind|bother)|not sure|why not)\b`)
	pushback    = regexp.MustCompile(strings.Join([]string{
		`^(no|nope|nah|wrong|stop|ugh|wtf|huh|undo|revert)\b`,
		`^(wait|hang on)[, ]+(no|why|what|that|you)\b`,
		`\b(that'?s|that is|this is|this isn'?t|that isn'?t|it'?s|you'?re|which is) (still |just |completely |totally )?(not right|right\?|wrong|not what|not how|what i|incorrect|not true|true|rubbish|nonsense|annoying)`,
		`\bwhy (did|are|would|have|is|do) (you|it|this|that|there)\b`,
		`\bi (already |just |literally )?(said|told you|asked (you|for))\b`,
		`\bi (didn'?t|did not|never) (ask|say|tell|want|mean)\b`,
		`(^|[.!?,;] *)(please )?(don'?t|do not|never|stop) `,
		`\b(doesn'?t|does not|don'?t) sound like\b|\bsounds? (like ai|robotic)\b`,
		`\bstill (broken|not|doesn'?t|isn'?t|fails|failing|wrong|the same)\b`,
		`\b(doesn'?t|didn'?t|does not|did not|isn'?t|not) work(ing)?\b`,
		`\bnot what i\b|\bmakes? no sense\b|\b(doesn'?t|don'?t) make (any )?sense\b`,
		`\b(don'?t|do not) understand\b|\bwhat do you mean\b`,
		`\byou (forgot|missed|ignored|didn'?t|haven'?t|were supposed|should have|shouldn'?t|keep)\b`,
		`\b(too|so) (long|wordy|much|verbose|complicated|many)\b`,
		`\b(reword|rephrase)\b`,
	}, "|"))
)

// maxCorrection is the longest a message can be and still be push back
// rather than a new brief, in bytes.
const maxCorrection = 600

// topics are what a correction can be about, the first that matches.
var topics = []struct {
	name string
	re   *regexp.Regexp
}{
	{"wording", regexp.MustCompile(`sounds? like|robotic|\b(re)?word(ed|ing|s)?\b|\bre?phras|\bphrase|\btone\b|jargon|em.?dash|spelling|grammar|reads? like`)},
	{"too long", regexp.MustCompile(`\b(too|so) (long|wordy|verbose)|too (much|many) (text|words|detail)|shorter|concise|verbose|waffle`)},
	{"acted without asking", regexp.MustCompile(`without asking|\bi (didn'?t|did not|never) (ask|say|tell)|who (said|told|asked)|why did you (just )?(push|delete|commit|merge|send|post|remove|change|close|start)`)},
	{"ignored an instruction", regexp.MustCompile(`\bi (already |just |literally )?(said|told|asked you)|\bagain\b|\byou (forgot|ignored|keep)|supposed to|claude\.md|\brules?\b|instructions?`)},
	{"unclear", regexp.MustCompile(`understand|what do you mean|sense|confus|unclear`)},
	{"not what was asked", regexp.MustCompile(`not what i|asked for|\bi (want|wanted|meant|mean)\b|\binstead\b|out of scope|too (much|complicated)|not how`)},
	{"doesn't work", regexp.MustCompile(`\bwork(s|ing)?\b|broken|\bfail|crash|\berrors?\b|\bbugs?\b|the same`)},
	{"wrong facts", regexp.MustCompile(`wrong|incorrect|not (true|right)|made.?up|invent|hallucinat|where did you get|isn'?t true`)},
}

// correctionTopic is what a message Ash typed after a reply pushes back on,
// or "" when it doesn't.
func correctionTopic(text string) string {
	if len(text) > maxCorrection {
		return ""
	}
	low := strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(text), " ")), "’", "'")
	low = strings.TrimSpace(notPushback.ReplaceAllString(low, ""))
	if !pushback.MatchString(low) {
		return ""
	}
	for _, t := range topics {
		if t.re.MatchString(low) {
			return t.name
		}
	}
	return "other"
}

// toolErrors are the fixed labels a failed call can get, by what its result
// says: the text itself is never kept. An empty label isn't counted: the
// call was dropped because of something else.
var toolErrors = []struct {
	label string
	re    *regexp.Regexp
}{
	{"", regexp.MustCompile(`cancelled: parallel tool call|sibling tool call errored|the turn (was )?ended to deliver`)},
	{"stopped by a hook", regexp.MustCompile(`^(pretooluse|posttooluse)\S* |hook (blocking )?error|blocked by hook`)},
	{"refused by the permission rules", regexp.MustCompile(`^permission (for|to) .*(has been|was) denied|requires approval|denied by your permission settings`)},
	{"file not read first", regexp.MustCompile(`has not been read yet`)},
	{"file changed since it was read", regexp.MustCompile(`modified since read`)},
	{"text to replace not found", regexp.MustCompile(`string to replace not found`)},
	{"text to replace not unique", regexp.MustCompile(`matches of the string to replace`)},
	{"bad input", regexp.MustCompile(`inputvalidationerror|invalid (input|arguments|parameters)`)},
	{"too large", regexp.MustCompile(`exceeds maximum|too large`)},
	{"command not found", regexp.MustCompile(`^exit code 127\b`)},
	{"command failed", regexp.MustCompile(`^exit code \d+`)},
	{"no such file", regexp.MustCompile(`does not exist|no such file|enoent`)},
	{"timed out", regexp.MustCompile(`timed out|timeout`)},
}

// maxErrorRead is how much of an error is looked at: what kind it is comes
// first, and what follows is a program's output.
const maxErrorRead = 400

// toolErrorLabel is what kind of error a failed call's text is. counted is
// false for one that isn't a problem of its own.
func toolErrorLabel(text string) (label string, counted bool) {
	low := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(text), "<tool_use_error>"))
	low = low[:min(len(low), maxErrorRead)]
	for _, e := range toolErrors {
		if e.re.MatchString(low) {
			return e.label, e.label != ""
		}
	}
	return "other error", true
}

// isRejection is whether a tool result says Ash turned the call down before
// it ran.
func isRejection(text string) bool {
	text = strings.TrimSpace(text)
	return (strings.HasPrefix(text, "The user doesn't want to proceed with this tool use") ||
		strings.HasPrefix(text, "The user doesn't want to take this action right now")) &&
		!strings.Contains(text, "stopped while running")
}

// hookEvents are the events Claude Code runs hooks for.
var hookEvents = wordSet(`PreToolUse PostToolUse PostToolUseFailure PermissionRequest Notification UserPromptSubmit Stop StopFailure SubagentStart SubagentStop
	PreCompact PostCompact SessionStart SessionEnd Setup TeammateIdle TaskCreated TaskCompleted ConfigChange WorktreeCreate WorktreeRemove InstructionsLoaded`)

var scriptEndings = wordSet(`.sh .py .js .ts .mjs .rb .lua`)

// hookLabel names a hook that blocked or failed, with its script's file name
// when that is made of ordinary words.
func hookLabel(name, did, command string) string {
	event, tool, forTool := strings.Cut(name, ":")
	label := event
	if !hookEvents[event] {
		label = "a hook"
	} else if forTool {
		label += ":" + toolName(tool)
	}
	label += " " + did
	for _, w := range strings.Fields(command) {
		base := path.Base(strings.Trim(w, `"'`))
		ext := path.Ext(base)
		if scriptEndings[ext] {
			// The first is the script: any after it are what it was given.
			if isScriptName(strings.TrimSuffix(base, ext)) && !strings.Contains(w, "://") {
				label += " (" + base + ")"
			}
			break
		}
	}
	return label
}

// toolName is a tool's name when it is one: a name has no spaces, so
// anything else a transcript holds there isn't shown.
func toolName(name string) string {
	if strings.Contains(name, " ") {
		return "[tool]"
	}
	return safeName(name, "[tool]")
}
