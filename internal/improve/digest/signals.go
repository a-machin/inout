package digest

import (
	"path"
	"regexp"
	"strings"
)

// Text a user record holds that Ash didn't type.
var (
	reminders = regexp.MustCompile(`(?s)<system-reminder>.*?(</system-reminder>|$)|<ide_[a-z_]+>.*?</ide_[a-z_]+>`)
	bashInput = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
	// A message that starts with a tag is Claude Code's (an <ide_ one is only
	// left when it was never closed), and the rest are typed by InOut: a
	// session's first prompt under its key, the harness's, the prompt that wakes
	// a session for a forum post, and a board card sent to a session.
	notTyped = regexp.MustCompile("^(<[a-z][a-z-]*[\\s>]|<ide_|\\[Request interrupted by user|Caveat: |You are `[^`\n]+`|New forum post for you from |The user sent you card |Read memory\\.md in this folder, then wait|This session is being continued from a previous conversation)")
)

// pastedTag starts a block Ash pasted. A message that is only one is still
// theirs to count, and is never quoted.
const pastedTag = "<pasted"

const interruptedText = "[Request interrupted by user"

// Ash's push back on what Claude just did.
var (
	notPushback = regexp.MustCompile(`\b(no (problem|problems|worries|need|rush|thanks|thank you|idea|preference)|(don'?t|do not) (worry|mind|bother|forget)|(don'?t|do not) [a-z' ]{1,40}\byet|never mind|stop (here|there) for|not sure|why not)\b`)
	pushback    = regexp.MustCompile(strings.Join([]string{
		`^(hmm+|ok|okay|yeah|but|oh|sorry|ah|er|um)?[,. ]*(no|nope|nah|wrong|stop|ugh|wtf|huh|undo|revert|not quite|i meant)\b`,
		`^(wait|hang on)[, ]+(no|why|what|that|you)\b`,
		`\b(that'?s|that is|this is|it'?s|it is|you'?re|which is|still) (still |just |completely |totally |all )?(not (right|it|true|correct|how|what|quite)|wrong|broken|incorrect|rubbish|nonsense|annoying|confusing|unclear|made.?up)\b`,
		`\b(that|this|it|which) (isn'?t|is not|wasn'?t) (right|correct|true|it|what|how|quite)\b`,
		`\bwhy (did|are|would|have|do) you\b|\bwhy did (it|this|that)\b`,
		`\bi (already |just |literally )?(said|told you|asked (you|for))\b`,
		`\bi (didn'?t|did not|never) (ask|say|tell|want|mean)\b`,
		`\bwho (said|told|asked)\b|\bwhere did you get\b|\bwithout asking\b`,
		`(^|[.!?,;] *)(please )?(don'?t|do not|never|stop) `,
		`\b(doesn'?t|does not|don'?t) (sound|read) like\b|\b(sounds?|reads?) (like ai|robotic)\b`,
		`\bstill (not|doesn'?t|isn'?t|fails|failing|the same)\b`,
		`\b(doesn'?t|didn'?t|does not|did not|isn'?t|not) work(ing)?\b`,
		`\bnot what i\b|\bmakes? no sense\b|\b(doesn'?t|don'?t) make (any )?sense\b`,
		`\b(don'?t|do not) understand\b|\bwhat do you mean\b`,
		`\byou (forgot|missed|ignored|didn'?t|haven'?t|were supposed|should have|shouldn'?t|keep)\b`,
		`\byou'?(ve| have) (missed|forgotten|ignored|broken|made (that|this|it) up|changed)\b`,
		`\btoo (long|wordy|much|verbose|complicated|many)\b|\bso (long|wordy|verbose|complicated)\b`,
		`\b(reword|rephrase)\b|\bmake (it|this|that) (shorter|simpler|plainer|less)\b`,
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
	{"too long", regexp.MustCompile(`\b(too|so) (long|wordy|verbose)\b|too (much|many) (text|words|detail)|shorter|concise|verbose|waffle`)},
	{"acted without asking", regexp.MustCompile(`without asking|\bi (didn'?t|did not|never) (ask|say|tell)|who (said|told|asked)|why did you (just )?(push|delete|commit|merge|send|post|remove|change|close|start)`)},
	{"ignored an instruction", regexp.MustCompile(`\bi (already |just |literally )?(said|told|asked you)|\bagain\b|\byou (forgot|ignored|keep)|supposed to|claude\.md|\brules?\b|instructions?`)},
	{"unclear", regexp.MustCompile(`understand|what do you mean|sense|confus|unclear`)},
	{"not what was asked", regexp.MustCompile(`not what i|asked for|\bi (want|wanted|meant|mean)\b|\binstead\b|out of scope|too (much|complicated)|not how`)},
	{"doesn't work", regexp.MustCompile(`\bwork(s|ing)?\b|broken|\bfail|crash|\berrors?\b|\bbugs?\b|the same`)},
	{"wrong facts", regexp.MustCompile(`wrong|incorrect|not (true|right|correct)|isn'?t (right|correct)|made (that |this |it )?up|invent|hallucinat|where did you get|isn'?t true`)},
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
	{"stopped by a hook", regexp.MustCompile(`^(pretooluse|posttooluse)\S* `)},
	{"refused by the permission rules", regexp.MustCompile(`^permission (for|to) .*(has been|was) denied|requires approval|denied by your permission settings`)},
	// Before the rest: what follows an exit code is the command's own output.
	{"command not found", regexp.MustCompile(`^exit code 127\b`)},
	{"timed out", regexp.MustCompile(`^(exit code \d+\s+)?command timed out`)},
	{"command failed", regexp.MustCompile(`^exit code \d+`)},
	{"file not read first", regexp.MustCompile(`has not been read yet`)},
	{"file changed since it was read", regexp.MustCompile(`modified since read`)},
	{"text to replace not found", regexp.MustCompile(`string to replace not found`)},
	{"text to replace not unique", regexp.MustCompile(`matches of the string to replace`)},
	{"bad input", regexp.MustCompile(`inputvalidationerror|invalid (input|arguments|parameters)`)},
	{"too large", regexp.MustCompile(`exceeds maximum|too large`)},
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
