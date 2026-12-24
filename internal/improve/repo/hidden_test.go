package repo

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AaronMachin/inout/internal/improve"
)

const (
	token  = "made-up-token-1111"
	token2 = "made-up-token-2222"
	inAuth = "made-up-header-3333"
)

// secretSettings is Claude's settings with a hidden value in the middle of
// env and one in a hook.
func secretSettings(tok string) string {
	return `{
  "model": "opus",
  "env": {
    "FIRST": "first-hidden-value",
    "API_TOKEN": "` + tok + `",
    "LAST": 12345678
  },
  "permissions": {
    "allow": ["Bash(ls:*)"]
  },
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "~/bin/one"}]},
      {"hooks": [{"type": "http", "url": "https://x.test/made-up-path", "headers": {"Authorization": "Bearer ` + inAuth + `"}}]}
    ]
  },
  "cleanupPeriodDays": 30
}
`
}

// tree is the run's copy of a file.
func (r run) tree(rel string) string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Tree, filepath.FromSlash(rel)))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// edit changes the run's copy of the settings and commits it.
func (r run) edit(oldNew ...string) {
	r.t.Helper()
	was := r.tree(claudeSettings)
	now := strings.NewReplacer(oldNew...).Replace(was)
	if was == now {
		r.t.Fatalf("nothing to change in\n%s", was)
	}
	r.propose(claudeSettings, now)
	r.save()
}

// blankLine is the line of the run's settings with name in it.
func (r run) blankLine(name string) string {
	r.t.Helper()
	for _, l := range strings.SplitAfter(r.tree(claudeSettings), "\n") {
		if strings.Contains(l, `"`+name+`":`) {
			return l
		}
	}
	r.t.Fatalf("no %s in the run's settings", name)
	return ""
}

// hides fails when any of values is anywhere in the repo or the runs.
func (f fixture) hides(values ...string) {
	f.t.Helper()
	all := map[string]string{"the repo": f.git("cat-file", "--batch-all-objects", "--batch")}
	filepath.WalkDir(os.Getenv("INOUT_STATE_DIR"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			data, _ := os.ReadFile(p)
			all[p] = string(data)
		}
		return nil
	})
	for _, v := range values {
		for where, text := range all {
			if strings.Contains(text, v) {
				f.t.Errorf("%s is in %s", v, where)
			}
		}
	}
}

func (r run) patch() string {
	r.t.Helper()
	out, err := r.Patch(context.Background(), r.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	j, err := json.Marshal(r.diff())
	if err != nil {
		r.t.Fatal(err)
	}
	return string(out) + string(j)
}

func secretRun(t *testing.T) run {
	t.Helper()
	f := newFixture(t)
	f.write(claudeSettings, secretSettings(token))
	return f.start()
}

// real fails unless the user's settings are exactly want.
func (f fixture) real(want string) {
	f.t.Helper()
	if got := f.read(claudeSettings); got != want {
		f.t.Errorf("the real settings are\n%s\nnot\n%s", got, want)
	}
}

func TestHiddenValuesStayOutOfTheHistoryTheRunAndTheDiff(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`)
	r.hides(token, inAuth, "first-hidden-value", "12345678", "made-up-path")
	for _, v := range []string{token, inAuth, "first-hidden-value"} {
		if strings.Contains(r.patch(), v) {
			t.Errorf("the diff shows %s", v)
		}
	}
	for _, kept := range []string{`"model": "opus"`, `"API_TOKEN"`, "Bash(ls:*)", "~/bin/one", `"cleanupPeriodDays": 30`} {
		if got := r.git("show", "main:"+claudeSettings); !strings.Contains(got, kept) {
			t.Errorf("the history lost %s:\n%s", kept, got)
		}
	}
	r.real(secretSettings(token))
	// A new token is hidden too, and is nothing to commit.
	r.write(claudeSettings, secretSettings(token2))
	if c := r.commit(); c.Commit != "" {
		t.Errorf("%+v", c)
	}
	r.hides(token2)
}

func TestSettingsThatDontParseAreLeftOut(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(claudeSettings, `{"env": {"API_TOKEN": "`+token+`",}`)
	c := f.commit()
	if !slices.Equal(skippedPaths(c.Skipped), []string{claudeSettings}) || !slices.Equal(f.tracked(), []string{claudeMD}) {
		t.Fatalf("%+v, tracked %q", c, f.tracked())
	}
	if strings.Contains(c.Skipped[0].Reason, token) {
		t.Error("the reason quotes the file")
	}
	f.write(claudeSettings, secretSettings(token))
	f.commit()
	was := f.git("show", "main:"+claudeSettings)
	// Broken later on: what was last committed stands.
	f.write(claudeSettings, secretSettings(token2)+"}")
	if c := f.commit(); c.Commit != "" || !slices.Equal(skippedPaths(c.Skipped), []string{claudeSettings}) {
		t.Errorf("%+v", c)
	}
	if got := f.git("show", "main:"+claudeSettings); got != was {
		t.Errorf("the history has\n%s", got)
	}
	f.hides(token, token2)
}

func TestAcceptingAChangeBesideAHiddenValueKeepsIt(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`)
	if a := r.apply(Choice{Accept: []Pick{{claudeSettings, 1}}}); len(a.Accepted) != 1 {
		t.Fatalf("%+v", a)
	}
	r.real(strings.Replace(secretSettings(token), "opus", "sonnet", 1))
	r.hides(token, inAuth)
	if c := r.commit(); c.Commit != "" {
		t.Errorf("a commit of nothing new: %+v", c)
	}
}

func TestAcceptingAChangeToTheHiddenLineItself(t *testing.T) {
	blank := func(r run) string { return r.blankLine("API_TOKEN") }
	for name, c := range map[string]struct {
		change func(run) []string
		want   func(string) string // nil when it can't be accepted
	}{
		"renamed": {
			func(r run) []string {
				return []string{blank(r), strings.Replace(blank(r), `"API_TOKEN":`, `"NEW_NAME":`, 1)}
			},
			func(s string) string { return strings.Replace(s, `"API_TOKEN":`, `"NEW_NAME":`, 1) },
		},
		"moved": {
			func(r run) []string {
				first := r.blankLine("FIRST")
				return []string{first + blank(r), blank(r) + first}
			},
			func(s string) string {
				l := strings.SplitAfter(s, "\n")
				l[3], l[4] = l[4], l[3]
				return strings.Join(l, "")
			},
		},
		"removed": {func(r run) []string { return []string{blank(r), ""} }, nil},
		"given a value": {func(r run) []string {
			return []string{blank(r), `    "API_TOKEN": "something",` + "\n"}
		}, nil},
		"emptied": {func(r run) []string { return []string{blank(r), `    "API_TOKEN": "",` + "\n"} }, nil},
		"copied": {func(r run) []string {
			return []string{blank(r), blank(r) + strings.Replace(blank(r), `"API_TOKEN":`, `"COPY":`, 1)}
		}, nil},
		"moved to where it shows": {func(r run) []string {
			_, value, _ := strings.Cut(blank(r), ": ")
			return []string{blank(r), "", `"model": "opus",` + "\n", `"model": ` + value}
		}, nil},
		"copied into text that shows": {func(r run) []string {
			return []string{`"model": "opus"`, `"model": "x <hidden by InOut: env.API_TOKEN>"`}
		}, nil},
		"put inside other text": {func(r run) []string {
			return []string{`"<hidden by InOut: env.API_TOKEN>"`, `"x <hidden by InOut: env.API_TOKEN>"`}
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := secretRun(t)
			r.edit(c.change(r)...)
			a := r.apply(Choice{All: true})
			if c.want != nil {
				r.real(c.want(secretSettings(token)))
				if len(a.Skipped) != 0 {
					t.Errorf("%+v", a)
				}
			} else {
				r.real(secretSettings(token))
				if len(a.Accepted) != 0 || a.Commit != "" {
					t.Errorf("%+v", a)
				}
				if name == "moved to where it shows" {
					return // only told once it's accepted
				}
				if refused, err := r.Refused(context.Background(), r.ID); err != nil || !slices.Equal(skippedPaths(refused), []string{claudeSettings}) {
					t.Errorf("ready refuses %+v, %v", refused, err)
				}
			}
			r.hides(token, inAuth)
		})
	}
}

// Half of a move would leave the value nowhere, or in two places.
func TestAcceptingHalfAMoveOfAHiddenValueWritesNothing(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("    \"PAD\": \"padding\",\n", 12)
	f.write(claudeSettings, "{\n  \"env\": {\n    \"MOVES\": \""+token+"\",\n"+long+"    \"END\": \"end-hidden\"\n  }\n}\n")
	was := f.read(claudeSettings)
	r := f.start()
	line, end := r.blankLine("MOVES"), r.blankLine("END")
	r.edit(line, "", end, line+end)
	if n := len(r.diff().Files[0].Hunks); n != 2 {
		t.Fatalf("%d changes, not 2", n)
	}
	for n := 1; n <= 2; n++ {
		if a := r.apply(Choice{Accept: []Pick{{claudeSettings, n}}}); len(a.Accepted) != 0 || len(a.Skipped) != 1 {
			t.Errorf("change %d: %+v", n, a)
		}
		r.real(was)
	}
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 2 {
		t.Errorf("%+v", a)
	}
	moved := "    \"MOVES\": \"" + token + "\",\n"
	r.real(strings.Replace(strings.Replace(was, moved, "", 1), "    \"END\"", moved+"    \"END\"", 1))
}

func TestAcceptingAWholeSettingsFile(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`, `"cleanupPeriodDays": 30`, `"cleanupPeriodDays": 60`)
	if a := r.apply(Choice{Files: []string{claudeSettings}}); len(a.Accepted) != 2 || a.State != improve.Applied {
		t.Errorf("%+v", a)
	}
	r.real(strings.NewReplacer("opus", "sonnet", "30", "60").Replace(secretSettings(token)))
}

func TestAcceptingAfterTheRealSecretChanged(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`)
	r.write(claudeSettings, secretSettings(token2))
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 1 {
		t.Errorf("%+v", a)
	}
	r.real(strings.Replace(secretSettings(token2), "opus", "sonnet", 1))
	r.hides(token, token2)
}

// A hook added by hand moves the others down, so the place a blank names is
// another hook's now. The values have to stay with their hooks.
func TestAcceptingAfterAHiddenValueWasAddedAboveAnother(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`, `"cleanupPeriodDays": 30`, `"cleanupPeriodDays": 60`)
	added := strings.Replace(secretSettings(token), `    "Stop": [`+"\n",
		`    "Stop": [`+"\n"+`      {"hooks": [{"type": "http", "headers": {"Authorization": "Bearer another-made-up"}}]},`+"\n", 1)
	r.write(claudeSettings, added)
	r.apply(Choice{All: true})
	got := r.read(claudeSettings)
	if undone := strings.NewReplacer("sonnet", "opus", "60", "30").Replace(got); undone != added {
		t.Errorf("the real settings are\n%s", got)
	}
	r.hides("another-made-up")
}

func TestARunWithABlankInAFileTheUserNeverChanged(t *testing.T) {
	r := secretRun(t)
	r.propose(claudeMD, "a rule\n")
	r.save()
	if n := len(r.diff().Files); n != 1 {
		t.Errorf("%d files changed, not 1", n)
	}
	r.apply(Choice{All: true})
	r.real(secretSettings(token))
	if r.read(claudeMD) != "a rule\n" {
		t.Error("the change wasn't made")
	}
}

func TestARunCantDeleteSettingsWithHiddenValues(t *testing.T) {
	r := secretRun(t)
	os.Remove(filepath.Join(r.Tree, claudeSettings))
	r.save()
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 0 || len(a.Skipped) != 1 {
		t.Errorf("%+v", a)
	}
	r.real(secretSettings(token))
}

// Accepting one of two changes can leave a comma out.
func TestAcceptingNeverBreaksSettings(t *testing.T) {
	r := secretRun(t)
	r.edit(`"cleanupPeriodDays": 30`, `"cleanupPeriodDays": 30,`)
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 0 || len(a.Skipped) != 1 {
		t.Errorf("%+v", a)
	}
	r.real(secretSettings(token))
}

func TestSettingsBrokenSinceTheRunStartedAreLeftAlone(t *testing.T) {
	r := secretRun(t)
	r.edit(`"model": "opus"`, `"model": "sonnet"`)
	broken := secretSettings(token2) + "}"
	r.write(claudeSettings, broken)
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 0 || len(a.Skipped) != 1 {
		t.Errorf("%+v", a)
	}
	r.real(broken)
	r.hides(token2)
}

func TestReadyIsToldOfAHiddenValueARunSet(t *testing.T) {
	r := secretRun(t)
	r.edit(`"FIRST":`, `"ADDED": "made-up-by-the-run", "FIRST":`)
	refused, err := r.Refused(context.Background(), r.ID)
	if err != nil || !slices.Equal(skippedPaths(refused), []string{claudeSettings}) {
		t.Errorf("refused %+v, %v", refused, err)
	}
	if strings.Contains(r.patch(), "made-up-by-the-run") {
		t.Error("the diff shows a value set in env")
	}
	// Put right in a later commit, it's still in the first.
	r.edit(`"ADDED": "made-up-by-the-run", `, "")
	if refused, _ = r.Refused(context.Background(), r.ID); len(refused) != 1 {
		t.Errorf("refused %+v", refused)
	}
}

// The user copied an old version out of the history over their settings.
func TestABlankInTheRealFileIsSaid(t *testing.T) {
	f := newFixture(t)
	f.write(claudeSettings, secretSettings(token))
	f.commit()
	f.write(claudeSettings, f.git("show", "main:"+claudeSettings))
	c := f.commit()
	if c.Commit != "" || !slices.Equal(skippedPaths(c.Skipped), []string{claudeSettings}) {
		t.Errorf("%+v", c)
	}
}

// raw puts settings in the history as they are, as InOut did before it hid
// values.
func (f fixture) raw(text string) {
	f.t.Helper()
	parent, err := f.tip(context.Background(), mainRef)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.commitFiles(context.Background(), parent, map[string]*file{claudeSettings: {"100644", []byte(text)}}, "Hand edit"); err != nil {
		f.t.Fatal(err)
	}
}

func TestOldHistoryIsntShownToARun(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.commit()
	f.raw(secretSettings(token))
	f.write(claudeSettings, secretSettings(token)+"}") // left out, so the old one stands
	r := f.start()
	if strings.Contains(r.tree(claudeSettings), token) {
		t.Error("the run's copy has the token")
	}
	if log := r.git("log", "-p", "run/"+r.ID); strings.Contains(log, token) || !strings.Contains(log, claudeMD) {
		t.Errorf("the run's log is\n%s", log)
	}
	if got := r.git("show", "main:"+claudeSettings); !strings.Contains(got, token) {
		t.Error("the old history was changed")
	}
}

func TestAnOldRunsDiffShowsNoHiddenValue(t *testing.T) {
	f := newFixture(t)
	f.write(claudeSettings, secretSettings(token))
	f.commit()
	f.raw(secretSettings(token))
	main := strings.TrimSpace(f.git("rev-parse", "main"))
	r := f.start()
	// As a run from before was: its branch has the values.
	f.git("update-ref", baseRef(r.ID), main)
	f.raw(strings.Replace(secretSettings(token), "opus", "sonnet", 1))
	f.git("update-ref", runRef(r.ID), "main")
	if p := r.patch(); strings.Contains(p, token) || strings.Contains(p, inAuth) || !strings.Contains(p, "sonnet") {
		t.Errorf("the diff is\n%s", p)
	}
	r.apply(Choice{All: true})
	if got := r.read(claudeSettings); !strings.Contains(got, token) || strings.Contains(got, "hidden by InOut") {
		t.Errorf("the real settings are\n%s", got)
	}
}

func TestWhatIsHiddenInClaudesSettings(t *testing.T) {
	for in, hidden := range map[string]bool{
		`{"env": {"A": "x"}}`:                                              true,
		`{"env": {"A": 7}}`:                                                true,
		`{"env": {"A": true}}`:                                             true,
		`{"env": {"A": {"B": ["x"]}}}`:                                     true,
		`{"env": "x"}`:                                                     true,
		`{"apiKeyHelper": "echo x"}`:                                       true,
		`{"awsAuthRefresh": "x"}`:                                          true,
		`{"awsCredentialExport": "x"}`:                                     true,
		`{"gcpAuthRefresh": "x"}`:                                          true,
		`{"otelHeadersHelper": "x"}`:                                       true,
		`{"proxyAuthHelper": "x"}`:                                         true,
		`{"pluginConfigs": {"p": {"options": {"o": "x"}}}}`:                true,
		`{"mcpServers": {"m": {"url": "https://x.test/abc"}}}`:             true,
		`{"mcpServers": {"m": {"headers": {"X": "x"}}}}`:                   true,
		`{"mcpServers": {"m": {"headersHelper": "x"}}}`:                    true,
		`{"mcpServers": {"m": {"args": ["--api-key", "x"]}}}`:              true,
		`{"hooks": {"Stop": [{"hooks": [{"type": "http", "url": "x"}]}]}}`: true,
		`{"hooks": {"Stop": [{"hooks": [{"type": "mcp_tool", "input": {"a": "x"}}]}]}}`:              true,
		`{"hooks": {"Stop": [{"hooks": [{"command": "curl -H 'Authorization: Basic abc'"}]}]}}`:      true,
		`{"hooks": {"Stop": [{"hooks": [{"command": "curl -u me:pw https://x.test"}]}]}}`:            true,
		`{"hooks": {"Stop": [{"hooks": [{"command": "curl https://hooks.slack.com/services/a"}]}]}}`: true,
		`{"statusLine": {"command": "API_TOKEN=abc bar"}}`:                                           true,
		`{"permissions": {"allow": ["Bash(curl -H \"X-Api-Key: abc\":*)"]}}`:                         true,
		`{"extraKnownMarketplaces": {"m": {"source": {"url": "https://me:pw@x.test/a.git"}}}}`:       true,
		`{"extraKnownMarketplaces": {"m": {"source": {"url": "https://tok@x.test/a.git"}}}}`:         true,
		`{"someToken": "x"}`: true,

		`{"env": {"A": null}}`: false,
		`{"env": {}}`:          false,
		`{"extraKnownMarketplaces": {"m": {"source": {"url": "https://x.test/a.git"}}}}`:                                      false,
		`{"extraKnownMarketplaces": {"m": {"source": {"url": "ssh://git@x.test/a.git"}}}}`:                                    false,
		`{"hooks": {"PreToolUse": [{"matcher": "Bash|Edit", "hooks": [{"command": "~/.claude/hooks/look.sh --quiet -u"}]}]}}`: false,
		`{"hooks": {"Stop": [{"hooks": [{"command": "inout hook stop", "timeout": 5}]}]}}`:                                    false,
		`{"statusLine": {"type": "command", "command": "node ~/.claude/status.js"}}`:                                          false,
		`{"permissions": {"allow": ["Bash(git push:*)", "Read(~/.claude/*.env)", "mcp__x__get"]}}`:                            false,
		`{"model": "opus", "enabledPlugins": {"a@b": true}, "cleanupPeriodDays": 30}`:                                         false,
	} {
		b, why := hide(claudeSettings, []byte(in))
		if why != "" || (len(b.real) > 0) != hidden {
			t.Errorf("%s: hid %q, %s", in, b.real, why)
			continue
		}
		if !hidden && string(b.data) != in {
			t.Errorf("%s became %s", in, b.data)
		}
		if !json.Valid(b.data) {
			t.Errorf("%s became %s", in, b.data)
		}
		if real, kept, why := b.restore(claudeSettings, b.data); why != "" || string(real) != in || string(kept) != string(b.data) {
			t.Errorf("%s came back as %s, kept as %s, %s", in, real, kept, why)
		}
	}
}

func TestABlankForEachValue(t *testing.T) {
	in := "{\"env\":{\"A\":\"one\",\"A\":\"two\",\"q\\\"<\\n\":\"th\\\"ree\"},\r\n\t\"hooks\":{\"S\":[{\"url\":\"u\"},{\"url\":\"v\"}]}}"
	b, why := hide(".claude/settings.local.json", []byte(in))
	if why != "" || len(b.real) != 5 {
		t.Fatalf("%q, %s", b.real, why)
	}
	want := "{\"env\":{\"A\":\"<hidden by InOut: env.A>\",\"A\":\"<hidden by InOut: env.A (2)>\",\"q\\\"<\\n\":\"<hidden by InOut: env.q\\\"<\\n>\"},\r\n\t\"hooks\":{\"S\":[" +
		"{\"url\":\"<hidden by InOut: hooks.S[0].url>\"},{\"url\":\"<hidden by InOut: hooks.S[1].url>\"}]}}"
	if string(b.data) != want {
		t.Errorf("it is\n%s\nnot\n%s", b.data, want)
	}
	if real, _, why := b.restore(claudeSettings, b.data); string(real) != in {
		t.Errorf("it came back as\n%s, %s", real, why)
	}
}
