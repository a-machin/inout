package digest

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// programs are the commands worth counting, each with how many words after
// it say what it does: git push, gh pr view. Commands for looking around (ls,
// cat, grep) aren't here, as running them often says nothing.
var programs = map[string]int{
	"git": 1, "go": 1, "gh": 2, "glab": 2, "make": 1, "just": 1, "docker": 1, "docker-compose": 1, "podman": 1,
	"npm": 1, "npx": 1, "pnpm": 1, "yarn": 1, "bun": 1, "node": 0, "deno": 1, "tsc": 0, "eslint": 0, "prettier": 0,
	"python": 0, "python3": 0, "pip": 1, "pip3": 1, "uv": 1, "pytest": 0, "ruff": 1, "mypy": 0,
	"php": 0, "composer": 1, "artisan": 1, "sail": 1, "phpunit": 0, "pest": 0, "phpstan": 0, "pint": 0,
	"cargo": 1, "bundle": 1, "rake": 1, "mvn": 1, "gradle": 1, "swift": 1, "xcodebuild": 0,
	"terraform": 1, "kubectl": 1, "helm": 1, "aws": 2, "gcloud": 2, "az": 2, "brew": 1, "inout": 2, "postman": 2, "claude": 1,
	"curl": 0, "wget": 0, "ssh": 0, "scp": 0, "rsync": 0, "psql": 0, "mysql": 0, "sqlite3": 0, "redis-cli": 0,
	"tmux": 1, "launchctl": 1, "systemctl": 1, "crontab": 0, "golangci-lint": 1, "staticcheck": 0, "vhs": 0, "open": 0,
}

// deeper are the first words that take one more to say what they do.
var deeper = map[string]bool{
	"docker compose": true, "npm run": true, "pnpm run": true, "yarn run": true, "bun run": true, "composer run": true,
	"sail artisan": true, "php artisan": true, "sail npm": true, "sail composer": true, "git worktree": true, "go mod": true, "go tool": true,
}

const dockerFlags = " -H --host -c -f --file -p --project-name --project-directory --context --profile --env-file --platform -l --log-level "

// claudeCommands are claude's own: any other word after it is a prompt.
var claudeCommands = wordSet(`mcp plugin config update doctor install agents`)

// valueFlags are the flags whose value is the next word, by program.
var valueFlags = map[string]string{
	"git": " -C -c --git-dir --work-tree --namespace ", "go": " -C ", "gh": " -R --repo --hostname ", "glab": " -R --repo ", "make": " -C -f -j --directory --file ",
	"docker": dockerFlags, "docker-compose": dockerFlags, "podman": dockerFlags,
	"kubectl": " -n --namespace --context -l --kubeconfig --cluster --user --as --server -s --token ",
	"helm":    " -n --namespace --kube-context --kubeconfig ",
	"npm":     " --prefix -w --workspace ", "pnpm": " -C --dir -F --filter ", "yarn": " --cwd ", "npx": " -p --package ", "composer": " -d --working-dir ",
	"aws": " --profile --region --endpoint-url --output --query ", "gcloud": " --project --account --configuration --region --zone ", "az": " --subscription -g --resource-group ",
	"uv": " --directory --project ", "mvn": " -f -pl -P ", "gradle": " -p -b ", "cargo": " --manifest-path ", "systemctl": " -H --host -M ",
	"claude": " --model --resume -r --agent --permission-mode --settings --mcp-config ", "tmux": " -L -S -f ",
}

// subcommands are ones that aren't ordinary words.
var subcommands = wordSet(`ps rm ls mv cp mod vet fmt init exec pr repo api auth ci env bisect reflog fsck prune
	tinker migrate up down logs get apply destroy whoami sso s3 ec2 iam ecs lambda sts bootout kickstart sync mcp artisan compose worktree
	rev-parse cherry-pick merge-base ls-files ls-remote ls-tree rev-list show-ref update-ref for-each-ref check-ignore diff-tree cat-file
	type-check dry-run`)

// wrappers come before the command that matters.
var wrappers = wordSet(`do then else elif if while until ! { time sudo env nohup exec command caffeinate`)

var (
	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	subcommand = regexp.MustCompile(`^[a-z][a-z0-9:_-]*$`)
	number     = regexp.MustCompile(`^[0-9.]+[smhd]?$`)
)

// commandLabels is what a shell script runs, as labels safe to show: each
// known program with its subcommand, once each. Arguments, hosts, variables
// and text in quotes or heredocs are never in it.
func commandLabels(script string) []string {
	var out []string
	for _, words := range splitCommands(script) {
		if l := commandLabel(words); l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func commandLabel(words []string) string {
	for len(words) > 0 {
		switch {
		case wrappers[words[0]] || assignment.MatchString(words[0]):
			words = words[1:]
			continue
		case words[0] == "timeout":
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || number.MatchString(words[0])) {
				words = words[1:]
			}
			continue
		}
		break
	}
	if len(words) == 0 {
		return ""
	}
	name := path.Base(words[0])
	depth, known := programs[name]
	if !known {
		// A script of Ash's own, run by its path.
		script := strings.TrimSuffix(name, path.Ext(name))
		if at := words[0]; strings.Contains(at, "/") && !strings.HasSuffix(at, "/") && !strings.Contains(at, "://") && !underUsers(at) && isScriptName(script) {
			return script + " (script)"
		}
		return ""
	}
	label := name
	if name == "php" && len(words) > 1 && path.Base(words[1]) == "artisan" {
		label, depth, words = "php artisan", 1, words[1:]
	}
	for i := 1; i < len(words) && depth > 0; i++ {
		w := words[i]
		if strings.HasPrefix(w, "-") {
			if strings.Contains(valueFlags[name], " "+w+" ") {
				i++
			}
			continue
		}
		if !subcommand.MatchString(w) || !subcommands[w] && !isSubcommand(w) || name == "claude" && !claudeCommands[w] {
			break
		}
		label += " " + w
		depth--
		if deeper[label] {
			depth++
		}
	}
	return label
}

// isScriptName is whether a script's name is ordinary words in lower case. A
// capital could make it a person's.
func isScriptName(name string) bool {
	return strings.ToLower(name) == name && isListed(name, "-_") &&
		!spellsNumber(strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' }))
}

// isSubcommand is whether every part of w is an ordinary word or a known
// subcommand, so a make target named after a customer isn't shown. A part
// with a hyphen has to be known whole.
func isSubcommand(w string) bool {
	parts := strings.FieldsFunc(w, func(r rune) bool { return r == ':' || r == '_' })
	for _, p := range parts {
		if !ordinary[p] && !subcommands[p] {
			return false
		}
	}
	return !spellsNumber(parts)
}

var heredoc = regexp.MustCompile(`^<<-?[ \t]*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?`)

// heredocLen is how far the heredoc s starts with goes, up to the end of its
// closing tag, or 0 when it isn't one.
func heredocLen(s string) int {
	m := heredoc.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	at := 0
	for {
		n := strings.IndexByte(s[at:], '\n')
		if n < 0 {
			return 0
		}
		at += n + 1
		line, _, _ := strings.Cut(s[at:], "\n")
		if strings.TrimSpace(line) == m[1] {
			return at + len(line) - 1
		}
	}
}

// splitCommands cuts a script into its commands' words. It knows quotes,
// comments and heredocs well enough not to take what's in them for a
// command; a quoted word is kept as "", as its text is never wanted.
func splitCommands(script string) [][]string {
	var (
		all      [][]string
		words    []string
		word     strings.Builder
		inWord   bool
		quoted   bool
		heredocs []string
	)
	endWord := func() {
		if inWord {
			w := word.String()
			if quoted {
				w = ""
			}
			words = append(words, w)
		}
		word.Reset()
		inWord, quoted = false, false
	}
	endCommand := func() {
		endWord()
		if len(words) > 0 {
			all = append(all, words)
		}
		words = nil
	}
	for i := 0; i < len(script); i++ {
		switch c := script[i]; {
		case c == '\\':
			i++
			if i < len(script) && script[i] != '\n' {
				word.WriteByte(script[i])
				inWord = true
			}
		case c == '\'' || c == '"' || c == '`':
			inWord, quoted = true, true
			for i++; i < len(script) && script[i] != c; i++ {
				if script[i] == '\\' && c != '\'' {
					i++
				} else if c == '"' && strings.HasPrefix(script[i:], "<<") {
					// "$(cat <<'EOF' ...)": the text can hold quotes of its own.
					i += heredocLen(script[i:])
				}
			}
		case strings.HasPrefix(script[i:], "(("):
			// Sums, where << is a shift.
			inWord, quoted = true, true
			if end := strings.Index(script[i:], "))"); end >= 0 {
				i += end + 1
			}
		case c == '#' && !inWord:
			for i+1 < len(script) && script[i+1] != '\n' {
				i++
			}
		case c == '<' && strings.HasPrefix(script[i:], "<<") && !strings.HasPrefix(script[i:], "<<<"):
			endWord()
			i += 2
			for i < len(script) && strings.IndexByte("- \t", script[i]) >= 0 {
				i++
			}
			start := i
			for i < len(script) && strings.IndexByte(" \t\n;|&<>()", script[i]) < 0 {
				i++
			}
			if tag := strings.Trim(script[start:i], `'"\`); tag != "" {
				heredocs = append(heredocs, tag)
			}
			i--
		case c == '\n':
			endCommand()
			for _, tag := range heredocs {
				for i+1 < len(script) {
					line, _, more := strings.Cut(script[i+1:], "\n")
					i += len(line)
					if more {
						i++
					}
					if strings.TrimSpace(line) == tag || !more {
						break
					}
				}
			}
			heredocs = nil
		case c == '&' && (i > 0 && script[i-1] == '>' || i+1 < len(script) && script[i+1] == '>'):
			// Part of a redirection: 2>&1, &>file.
			endWord()
		case strings.IndexByte(";|&()", c) >= 0:
			endCommand()
		case c == '<' || c == '>':
			endWord()
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	endCommand()
	return all
}
