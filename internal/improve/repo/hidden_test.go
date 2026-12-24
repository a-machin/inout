package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AaronMachin/inout/internal/improve"
	"github.com/AaronMachin/inout/internal/paths"
)

var testKey = []byte("a key for tests")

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
	long := ""
	for i := range 12 {
		long += fmt.Sprintf("    \"PAD%d\": \"padding\",\n", i)
	}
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
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 2 {
		t.Errorf("%+v", a)
	}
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

		`{"hooks": {"S": [{"command": "git clone https://me:pa$word1@x.test"}]}}`:  true,
		`{"hooks": {"S": [{"command": "curl -u \"$U\":madeup1 https://x.test"}]}}`: true,
		`{"hooks": {"S": [{"command": "curl https://hc-ping.com/made-up"}]}}`:      true,
		`{"hooks": {"S": [{"command": "run AIzaMadeUp1234"}]}}`:                    true,
		`{"permissions": {"allow": ["Bash(sort --key=2 x)", "Bash(stripe webhook:*)", "Bash(~/bin/webhook-test:*)", "Bash(mysql -u root -p:*)", "Bash(git commit -m \"auth: fix\")"]}}`: false,
		`{"hooks": {"S": [{"command": "curl -d '{\"key\":\"hunter22\"}'"}]}}`:                                     true,
		`{"hooks": {"S": [{"command": "curl -d '{\"auth\": \"hunter22\"}'"}]}}`:                                   true,
		`{"hooks": {"S": [{"command": "curl -H 'key: hunter22'"}]}}`:                                              true,
		`{"hooks": {"S": [{"command": "DB_PASS=ab run"}]}}`:                                                       true,
		`{"hooks": {"S": [{"command": "DB_PASS = hunter22"}]}}`:                                                   true,
		`{"hooks": {"S": [{"command": "curl --header 'key: hunter22'"}]}}`:                                        true,
		`{"hooks": {"S": [{"command": "curl -sH 'key: hunter22'"}]}}`:                                             true,
		`{"hooks": {"S": [{"command": "curl -d '{\"db_pass\":\"hunter22\"}'"}]}}`:                                 true,
		`{"hooks": {"S": [{"command": "curl -d '{\"x-auth\":\"hunter22\"}'"}]}}`:                                  true,
		`{"hooks": {"S": [{"command": "curl -d '{\"dbPass\":\"hunter22\"}'"}]}}`:                                  true,
		`{"hooks": {"S": [{"command": "curl -d '{\"session_id\":\"hunter22\"}'"}]}}`:                              true,
		`{"hooks": {"S": [{"command": "DB_PASS=12345678 run"}]}}`:                                                 true,
		`{"hooks": {"S": [{"command": "sort --key=10 x"}]}}`:                                                      false,
		`{"hooks": {"S": [{"command": "jq '{\"session\": .session_id}'"}]}}`:                                      false,
		`{"hooks": {"S": [{"command": "echo '{\"auth\": false}'"}]}}`:                                             false,
		`{"permissions": {"allow": ["Bash(grep -H \"key: value\" f)", "Bash(git commit -m \"fix-hotkey: x\")"]}}`: false,
		`{"hooks": {"S": [{"command": "tool list --sort -date --token=hunter22"}]}}`:                              true,
		`{"hooks": {"S": [{"command": "tool sort --password=hunter22"}]}}`:                                        true,
		`{"hooks": {"S": [{"command": "x-sort --auth=hunter22"}]}}`:                                               true,
		`{"hooks": {"S": [{"command": "sort --key=hunter22 x"}]}}`:                                                true,
		`{"hooks": {"S": [{"command": "curl https://x.test \\\n  -H 'key: hunter22'"}]}}`:                         true,
		`{"hooks": {"S": [{"command": "curl https://x.test \\\n  -u me:hunter22"}]}}`:                             true,
		`{"hooks": {"S": [{"command": "curl", "args": ["-H", "auth: hunter22"]}]}}`:                               true,
		`{"hooks": {"S": [{"command": "curl", "args": ["--header", "key: hunter22"]}]}}`:                          true,
		`{"hooks": {"S": [{"command": "$CURL -H 'key: hunter22'"}]}}`:                                             true,
		`{"hooks": {"S": [{"command": "DB_PASS =hunter22"}]}}`:                                                    true,
		`{"permissions": {"allow": ["Bash(sort -rn --key=2,2n x)", "Bash(ls | sort --key=3)"]}}`:                  false,
		`{"env": {"": "x"}, "": {"env": "x"}}`:                                                                    true,
		`{"hooks": {"S": [{"command": "send https://api.telegram.org/bot12:ab/x"}]}}`:                             true,
		`{"hooks": {"S": [{"command": "OPENAI_KEY=abc run"}]}}`:                                                   true,
		`{"hooks": {"S": [{"command": "run sk-ant-madeup1"}]}}`:                                                   true,
		`{"hooks": {"S": [{"command": "DB_PASS=abc run"}]}}`:                                                      true,
		`{"hooks": {"S": [{"command": "curl -H 'X-Auth: abc'"}]}}`:                                                true,
		`{"hooks": {"S": [{"command": "curl -H 'Cookie: session=abc'"}]}}`:                                        true,
		`{"hooks": {"S": [{"command": "mysql -pabc"}]}}`:                                                          true,
		`{"hooks": {"S": [{"command": "run --key abc"}]}}`:                                                        true,

		`{"permissions": {"allow": ["Bash(pwd:*)", "Bash(git push -u origin:*)", "Bash(psql -U postgres:*)", "Bash(sudo -u www:*)"]}}`:            false,
		`{"permissions": {"allow": ["Bash(gh auth token:*)", "Bash(npm token:*)", "Bash(git credential:*)", "Bash(kubectl get secret:*)"]}}`:      false,
		`{"hooks": {"S": [{"command": "docker run -u 1000:1000 x"}, {"command": "PWD=$(pwd) make"}, {"command": "echo basic validation done"}]}}`: false,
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
		b, why := hide(claudeSettings, testKey, []byte(in))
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
		if real, kept, why := b.restore(claudeSettings, testKey, b.data); why != "" || string(real) != in || string(kept) != string(b.data) {
			t.Errorf("%s came back as %s, kept as %s, %s", in, real, kept, why)
		}
	}
}

func TestABlankForEachValue(t *testing.T) {
	in := "{\"env\":{\"A\":\"one\",\"A\":\"two\",\"q\\\"<\\n\":\"th\\\"ree\"},\r\n\t\"hooks\":{\"S\":[{\"url\":\"u\"},{\"url\":\"v\"}]}}"
	b, why := hide(".claude/settings.local.json", testKey, []byte(in))
	if why != "" || len(b.real) != 5 {
		t.Fatalf("%q, %s", b.real, why)
	}
	out := string(b.data)
	for _, want := range []string{"\"A\":\"<hidden by InOut: env.A ", "\"<hidden by InOut: env.q\\\"<\\n>\"},\r\n\t\"hooks\"", "[{\"url\":\"<hidden by InOut: hooks.S[].url "} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
	if u, v := b.made[3], b.made[4]; u == v {
		t.Errorf("two values have the blank %s", u)
	}
	other, _ := hide(claudeSettings, []byte("another key"), []byte(in))
	if string(other.data) == out {
		t.Error("the tags are the same with another key")
	}
	if real, _, why := b.restore(claudeSettings, testKey, b.data); string(real) != in {
		t.Errorf("it came back as\n%s, %s", real, why)
	}
}

// hook is a hook that differs from another only in its hidden address.
func hook(name, timeout string) string {
	return "      {\n        \"hooks\": [\n          {\n            \"type\": \"http\",\n            \"url\": \"https://x.test/" + name +
		"\",\n            \"timeout\": " + timeout + "\n          }\n        ]\n      }"
}

func hookFile(start, stop []string) string {
	list := func(hooks []string) string {
		if len(hooks) == 0 {
			return "[]"
		}
		return "[\n" + strings.Join(hooks, ",\n") + "\n    ]"
	}
	return "{\n  \"hooks\": {\n    \"Start\": " + list(start) + ",\n    \"Stop\": " + list(stop) + "\n  }\n}\n"
}

// Hooks that differ only in what is hidden: whatever the user did to the list
// since, a change goes to the hook it was made to or nowhere.
func TestAChangeNeverGoesToAnotherHook(t *testing.T) {
	a, b, c, n := hook("made-up-a", "5"), hook("made-up-b", "5"), hook("made-up-c", "5"), hook("made-up-n", "5")
	was := []string{a, b, c}
	slower := func(r run) {
		at := strings.Index(r.tree(claudeSettings), `"timeout": 5`)
		text := r.tree(claudeSettings)
		r.propose(claudeSettings, text[:at]+`"timeout": 60`+text[at+len(`"timeout": 5`):])
	}
	move := func(r run) { // the first hook of Stop goes to Start
		text := r.tree(claudeSettings)
		from := strings.Index(text, `"Stop": [`+"\n") + len(`"Stop": [`+"\n")
		to := from + strings.Index(text[from:], "\n      },\n") + len("\n      }")
		block := text[from:to]
		text = text[:from] + text[to+2:]
		r.propose(claudeSettings, strings.Replace(text, `"Start": []`, `"Start": [`+"\n"+block+"\n    ]", 1))
	}
	a60 := hook("made-up-a", "60")
	for _, x := range []struct {
		name   string
		change func(run)
		mine   []string // Stop after the hand edit
		want   string   // with the change made
		sure   bool     // it has to be made
	}{
		{"timeout, one added above", slower, []string{n, a, b, c}, hookFile(nil, []string{n, a60, b, c}), true},
		{"timeout, it was removed", slower, []string{b, c}, "", false},
		{"timeout, swapped", slower, []string{b, a, c}, hookFile(nil, []string{b, a60, c}), false},
		{"moved, nothing else changed", move, was, hookFile([]string{a}, []string{b, c}), true},
	} {
		t.Run(x.name, func(t *testing.T) {
			f := newFixture(t)
			f.write(claudeSettings, hookFile(nil, was))
			r := f.start()
			x.change(r)
			r.save()
			mine := hookFile(nil, x.mine)
			f.write(claudeSettings, mine)
			got := r.apply(Choice{All: true})
			if now := f.read(claudeSettings); now != x.want && (x.sure || now != mine) {
				t.Errorf("%+v\n%s", got, now)
			}
		})
	}
}

// Git can show a hook moved to another list as brackets that moved round it,
// and then which hook goes is by where it is, hidden values or not. Each still
// keeps its own.
func TestAMoveKeepsEveryHooksValue(t *testing.T) {
	a, b, c, n := hook("made-up-a", "5"), hook("made-up-b", "6"), hook("made-up-c", "7"), hook("made-up-n", "8")
	for name, mine := range map[string][]string{"added": {n, a, b, c}, "swapped": {b, a, c}} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write(claudeSettings, hookFile(nil, []string{a, b, c}))
			r := f.start()
			text := r.tree(claudeSettings)
			from := strings.Index(text, `"Stop": [`+"\n") + len(`"Stop": [`+"\n")
			to := from + strings.Index(text[from:], "\n      },\n") + len("\n      }")
			r.propose(claudeSettings, strings.Replace(text[:from]+text[to+2:], `"Start": []`, `"Start": [`+"\n"+text[from:to]+"\n    ]", 1))
			r.save()
			f.write(claudeSettings, hookFile(nil, mine))
			r.apply(Choice{All: true})
			for _, h := range mine {
				if strings.Count(f.read(claudeSettings), h) != 1 {
					t.Errorf("not there once: %s\nin\n%s", h, f.read(claudeSettings))
				}
			}
		})
	}
}

func TestSwappingHooksIsInTheHistory(t *testing.T) {
	a, b := hook("made-up-a", "5"), hook("made-up-b", "5")
	f := newFixture(t)
	f.write(claudeSettings, hookFile(nil, []string{a, b}))
	f.commit()
	f.write(claudeSettings, hookFile(nil, []string{b, a}))
	if c := f.commit(); c.Commit == "" {
		t.Error("the history says nothing of it")
	}
}

func TestAcceptingOneChangeLeavesTheNextOneFitting(t *testing.T) {
	f := newFixture(t)
	f.write(claudeSettings, hookFile(nil, []string{hook("made-up-a", "5"), hook("made-up-b", "5"), hook("made-up-c", "5")}))
	r := f.start()
	plain := "      {\"hooks\": [{\"type\": \"command\", \"command\": \"~/bin/one\"}]},\n"
	text := r.tree(claudeSettings)
	at := strings.LastIndex(text, `"timeout": 5`)
	text = text[:at] + `"timeout": 60` + text[at+len(`"timeout": 5`):]
	r.propose(claudeSettings, strings.Replace(text, `"Stop": [`+"\n", `"Stop": [`+"\n"+plain, 1))
	r.save()
	for n := 1; n <= 2; n++ {
		if a := r.apply(Choice{Accept: []Pick{{claudeSettings, n}}}); len(a.Accepted) != 1 {
			t.Errorf("change %d: %+v", n, a)
		}
	}
}

// The checks put and restore make for themselves, whatever Diff blocked.
func TestAHiddenValueIsNeverWrittenOver(t *testing.T) {
	in := []byte(`{"env": {"A": "one"}, "model": "m"}`)
	b, _ := hide(claudeSettings, testKey, in)
	for _, want := range []string{
		`{"env": {"A": "two"}, "model": "m"}`,
		`{"env": {"A": "<hidden by InOut: env.A>", "B": "two"}, "model": "m"}`,
		`{"env": {"A": "<hidden by InOut: env.B>"}, "model": "m"}`,
		`{"env": {"A": "<hidden by InOut: env.A>", "B": "<hidden by InOut: env.A>"}}`,
		`{"env": {}, "model": "<hidden by InOut: env.A>"}`,
		`{"env": {"<hidden by InOut: env.A>": "x"}}`,
		`{"env": {}}`, `{`, ``,
	} {
		if real, _, why := b.restore(claudeSettings, testKey, []byte(want)); why == "" {
			t.Errorf("%s was written as %s", want, real)
		}
	}
	real, kept, why := b.restore(claudeSettings, testKey, []byte(`{"env": {"B": "<hidden by InOut: env.A>"}}`))
	if string(real) != `{"env": {"B": "one"}}` || string(kept) != `{"env": {"B": "<hidden by InOut: env.B>"}}` || why != "" {
		t.Errorf("%s, kept as %s, %s", real, kept, why)
	}

	f := newFixture(t)
	f.write(claudeSettings, string(in))
	if _, why := f.put(testKey, claudeSettings, entry{"100644", blobID(b.data)}, nil); why == "" {
		t.Error("the file was deleted")
	}
	f.real(string(in))
}

// A panic or a long wait here would be the server's, every five minutes.
func TestOddSettingsAreReadInGoodTime(t *testing.T) {
	names := `{"env": {` + strings.Repeat(`"A": "x", `, 50000) + `"A": "x"}}`
	deep := strings.Repeat("[", 9000) + strings.Repeat("]", 9000)
	began := time.Now()
	for _, in := range []string{names, deep, `"x"`, `7`, `[]`, `{"": ""}`, "{\"env\":{\"\xff\":\"\xff\"}}"} {
		b, why := hide(claudeSettings, testKey, []byte(in))
		if why != "" {
			t.Errorf("%.20s: %s", in, why)
		}
		if real, _, why := b.restore(claudeSettings, testKey, b.data); string(real) != in {
			t.Errorf("%.20s didn't come back: %s", in, why)
		}
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
}

// With another key no blank in a list is known any more, so git would line
// hooks up by their shape.
func TestARunFromBeforeTheKeyChangedCantChangeSettings(t *testing.T) {
	for name, spoil := range map[string]func(string) error{
		"deleted": os.Remove,
		"damaged": func(p string) error { return os.WriteFile(p, []byte("x"), 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			far := func(s string) string {
				return strings.ReplaceAll(s, `"timeout"`, "\"a\": 1,\n            \"b\": 2,\n            \"c\": 3,\n            \"d\": 4,\n            \"e\": 5,\n            \"timeout\"")
			}
			a, b, n := far(hook("made-up-a", "5")), far(hook("made-up-b", "5")), far(hook("made-up-n", "5"))
			f := newFixture(t)
			f.write(claudeMD, "one\n")
			f.write(claudeSettings, hookFile(nil, []string{a, b}))
			r := f.start()
			r.propose(claudeSettings, strings.Replace(r.tree(claudeSettings), `"timeout": 5`, `"timeout": 60`, 1))
			r.propose(claudeMD, "two\n")
			r.save()
			if err := spoil(filepath.Join(paths.Instructions(), "hide-key")); err != nil {
				t.Fatal(err)
			}
			mine := hookFile(nil, []string{n, a, b})
			f.write(claudeSettings, mine)
			got := r.apply(Choice{All: true})
			f.real(mine)
			if len(got.Accepted) != 1 || f.read(claudeMD) != "two\n" || len(got.Skipped) != 1 || got.Skipped[0].Reason != otherKey {
				t.Errorf("%+v", got)
			}
		})
	}
}

// With nothing in a list hidden, another key makes no difference.
func TestAnotherKeyLeavesOtherSettingsToARun(t *testing.T) {
	f := newFixture(t)
	f.write(claudeSettings, "{\n  \"env\": {\"A\": \"made-up-1\"},\n  \"model\": \"opus\"\n}\n")
	r := f.start()
	r.edit("opus", "sonnet")
	os.Remove(filepath.Join(paths.Instructions(), "hide-key"))
	if a := r.apply(Choice{All: true}); len(a.Accepted) != 1 {
		t.Errorf("%+v", a)
	}
	f.real("{\n  \"env\": {\"A\": \"made-up-1\"},\n  \"model\": \"sonnet\"\n}\n")
}

// A run from before InOut hid values has them in front of it, so one could be
// anywhere in what it changes, in part or written another way.
func TestNothingIsTakenFromARunFromBeforeValuesWereHidden(t *testing.T) {
	f := newFixture(t)
	f.write(claudeMD, "one\n")
	f.write(claudeSettings, secretSettings(token))
	f.commit()
	f.raw(secretSettings(token))
	main := strings.TrimSpace(f.git("rev-parse", "main"))
	r := f.start()
	f.git("update-ref", baseRef(r.ID), main)
	r.propose(claudeSettings, strings.Replace(secretSettings(token), "opus", inAuth, 1))
	r.propose(claudeMD, "one\n"+token+"\n")
	r.save()
	a := r.apply(Choice{All: true})
	f.real(secretSettings(token))
	if len(a.Accepted) != 0 || len(a.Skipped) != 2 || a.Skipped[0].Reason != beforeHiding || f.read(claudeMD) != "one\n" {
		t.Errorf("%+v", a)
	}
}

func TestTheKeyIsNeverTracked(t *testing.T) {
	l, err := parseList(".local/share/inout/**\nkeys/**\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".local/share/inout/instructions.git/hide-key", ".local/share/inout/instructions.git/config", "keys/hide-key"} {
		if l.refuses(p) == "" {
			t.Errorf("%s can be tracked", p)
		}
	}
}

// commands are made-up hook commands, each with whether it has a secret in it.
var commands = map[string]bool{
	// A space after the =.
	`DB_PASS= hunter22`:       true,
	`key= "hunter22"`:         true,
	`export AUTH= 'hunter22'`: true,
	`dbPass=hunter22 run`:     true,
	`DB_PASS= "$X" run`:       false,
	`DB_PASS= && run`:         false,
	`DB_PASS= ; run`:          false,
	`test "$key" = "enter"`:   false,
	`MAX_TOKENS= 4096 run`:    false,

	// In a list, in JSON.
	`curl -d '{"key":["hunter22"]}'`:                true,
	`curl -d '{"tokens": ["hunter22", "b"]}'`:       true,
	`curl -d "{\\"secrets\\": [ \\"hunter22\\" ]}"`: true,
	`curl -d '{"db_passwords":["hunter22"]}'`:       true,
	`run '["--token", "hunter22"]'`:                 true,
	`run '["--max-tokens", "4096"]'`:                false,
	`run --dbPass=hunter22`:                         true,
	`run '["--password", "hunter22"]'`:              true,
	`run '{"args":["--auth","hunter22"]}'`:          true,
	`echo '{"tokens": [1, 2]}'`:                     false,
	`echo '{"keys": ["a", "b"]}'`:                   false,
	`echo '["--quiet", "--key"]'`:                   false,

	// A header, whatever it is given to.
	`tool -H 'key: hunter22'`:           true,
	`grpcurl -H 'auth: hunter22' x`:     true,
	`tool --header "session: hunter22"`: true,
	`tool -H 'passphrase: hunter22'`:    true,
	`tool grep -H 'key: hunter22'`:      true,
	`http x.test 'key: hunter22'`:       true,
	`grep -H "key: v" f`:                false,
	`cat f | grep -rnH "session: v"`:    false,
	`git grep -H "key: v"`:              false,
	`find . | xargs grep -H "key: v"`:   false,
	`tool -H "content-type: json"`:      false,
	`git commit -m "fix-hotkey: x"`:     false,

	// Escaped quotes, and past the first item of a list.
	`bash -c "export DB_PASS=\"hunter22\"; run"`: true,
	`bash -c "DB_PASS= \"hunter22\" run"`:        true,
	`bash -c "tool -H \"key: hunter22\""`:        true,
	`run '{"tokens":["", "hunter22"]}'`:          true,
	`run '{"tokens":["$X", "$Y"]}'`:              false,
	`run '["--dbPassword","hunter22"]'`:          true,
	`run '["--header","auth: hunter22"]'`:        true,
	`run '["-H", "key: hunter22"]'`:              true,
	`tool '-H' 'key: hunter22'`:                  true,

	`perl -e '$pass="hunter22"'`:   true,
	`$dbPass=hunter22`:             true,
	`DB_PASS= "=hunter22"`:         true,
	`export DB_PASS='\hunter22'`:   true,
	`bash -c "DB_PASS=\"$X\" run"`: false,

	`run --db-pass '\hunter22'`: true,

	`php -r '$pass = "hunter22";'`:              true,
	`pwsh -c '$dbPass = "hunter22"'`:            true,
	`[ $x = 1 ] && php -r '$key = "hunter22";'`: true,
	"npm test\n$key = \"hunter22\"":             true,
	`tool --default-key-pass hunter22`:          true,

	// Switches and comparisons.
	`test $key = enter`:                        false,
	`[ ! $pass = 1 ] || run`:                   false,
	`if [[ ${session} = main ]]; then run; fi`: false,
	`ansible-playbook --ask-pass site.yml`:     false,
	`wget --no-cookies https://x.test/f`:       false,
	`gpg --default-key me --sign f`:            false,
	`tool --sort-key name`:                     false,
	`tool --ask-pass x --db-pass hunter22`:     true,
	`[ $session = main ] && run`:               false,
	`[[ $key = enter ]] && run`:                false,
	`node -e 'e.key === "Enter"'`:              false,

	// Other flags and addresses.
	`run --credential hunter22`:                   true,
	`run --db-pass hunter22`:                      true,
	`run --x-key hunter22`:                        true,
	`run --cookie hunter22`:                       true,
	`curl 'https://x.test/?pass=hunter22'`:        true,
	`curl 'https://x.test/?a=b&session=hunter22'`: true,
	`tmux new --session work`:                     false,
	`run --monkey bars`:                           false,
	`open 'https://x.test/?page=2'`:               false,
}

func TestSecretsInCommands(t *testing.T) {
	for c, secret := range commands {
		if got := claudeHides(text{at: []string{"hooks", "Stop", "[]", "command"}, value: c, quoted: true}); got != secret {
			t.Errorf("%s: hidden is %v", c, got)
		}
	}
}

func TestSecretsInLists(t *testing.T) {
	for in, hidden := range map[string]int{
		`{"tokens": ["hunter22", "two"]}`:                      2,
		`{"my": {"passwords": [["hunter22"]]}}`:                1,
		`{"apiKeys": ["hunter22"]}`:                            1,
		`{"args": ["--password", "hunter22", "--quiet", "x"]}`: 1,
		`{"args": ["--password", "hunter22", "--key", "two"]}`: 2,
		`{"args": ["--db-pass", "hunter22"]}`:                  1,
		`{"tokens": [1, 2]}`:                                   0,
		`{"args": ["--password", "--quiet"]}`:                  0,
		`{"permissions": {"allow": ["Read", "Edit"]}}`:         0,
	} {
		b, why := hide(claudeSettings, testKey, []byte(in))
		if why != "" || len(b.made) != hidden {
			t.Errorf("%s became %s, %s", in, b.data, why)
		}
		if real, _, why := b.restore(claudeSettings, testKey, b.data); string(real) != in {
			t.Errorf("%s came back as %s, %s", in, real, why)
		}
	}
}
