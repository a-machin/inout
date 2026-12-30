package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/AaronMachin/inout/internal/paths"
	"github.com/AaronMachin/inout/internal/protocol"
	"github.com/AaronMachin/inout/internal/sameplace"
	"github.com/AaronMachin/inout/internal/savedcommands"
)

const publish = "npm run publish -- --episode {number} --at {time}"

// commandsWorld is a server whose shells are zsh with a project, a window on a
// session of it, and what asks the server from that window.
func commandsWorld(t *testing.T) (srv *Server, ts *Tabs, c *testClient, caller, project string, ask func(protocol.Commands) protocol.Commands) {
	t.Helper()
	srv, ts, c, dir, _ := goShell(t, "PROMPT='ready> '\n")
	p, err := srv.work.Create("Podcast site", dir, time.Now())
	must(t, err)
	caller = ts.List()[0].Record.ID
	inProject(ts, caller, p.ID, "builder", "2A1", "Site")
	ask = func(a protocol.Commands) protocol.Commands {
		t.Helper()
		if a.Project == "" {
			a.Project = p.ID
		}
		c.send(protocol.Message{Type: protocol.TypeCommands, ID: "commands-" + a.Do, Commands: &a})
		return *c.next("the answer to "+a.Do, func(m protocol.Message) bool {
			return m.Type == protocol.TypeCommands && m.ID == "commands-"+a.Do
		}).Commands
	}
	return srv, ts, c, caller, p.ID, ask
}

func TestTheUserAndAgentsHaveOneListOfCommands(t *testing.T) {
	srv, _, _, caller, project, ask := commandsWorld(t)
	if said, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "list"}); fail != "" || !strings.Contains(said, "no saved commands") {
		t.Errorf("an empty list gives %q, %q", said, fail)
	}
	if got := ask(protocol.Commands{Do: protocol.CommandsSave, Name: "Release an episode", Text: publish}); got.Why != "" || len(got.List) != 1 || got.List[0].New {
		t.Fatalf("saving gave %+v", got)
	}
	said, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "save", "name": "Check the feed", "text": "make feed"})
	if fail != "" || !strings.Contains(said, "Check the feed") {
		t.Fatalf("an agent's save gave %q, %q", said, fail)
	}
	got := ask(protocol.Commands{Do: protocol.CommandsList})
	if len(got.List) != 2 || !got.List[1].New || got.List[1].By != "2A1 Site" {
		t.Fatalf("the window has %+v", got)
	}
	said, _ = opCall(t, srv, "commands", caller, map[string]any{"do": "list"})
	if !strings.Contains(said, "Release an episode: "+publish) || !strings.Contains(said, "make feed") || !strings.Contains(said, "not used yet") {
		t.Errorf("an agent's list is\n%s", said)
	}
	if !there(filepath.Join(paths.ProjectDir(project), "commands.json")) {
		t.Error("it isn't in the project's folder")
	}
	if _, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "save", "name": "release an episode", "text": "ls"}); !strings.Contains(fail, "--replace") {
		t.Errorf("a name that's taken gives %q", fail)
	}
	if _, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "remove", "name": "Check the feed"}); fail == "" {
		t.Error("an agent removed one")
	}
	opCall(t, srv, "commands", caller, map[string]any{"do": "save", "name": "Release an episode", "text": "ls", "replace": true})
	got = ask(protocol.Commands{Do: protocol.CommandsList})
	if c := got.List[0]; !c.New || c.Was != publish || c.Text != "ls" {
		t.Errorf("an agent's change is %+v", c)
	}
	if got = ask(protocol.Commands{Do: protocol.CommandsPutBack, CommandID: got.List[0].ID, From: "ls"}); got.Why != "" || got.List[0].Text != publish {
		t.Errorf("putting it back gave %+v", got)
	}
	if got = ask(protocol.Commands{Do: protocol.CommandsRemove, CommandID: got.List[0].ID, From: publish}); got.Why != "" || len(got.List) != 1 {
		t.Errorf("removing gave %+v", got)
	}
	if got = ask(protocol.Commands{Do: protocol.CommandsList, Project: "../elsewhere"}); got.Why == "" {
		t.Error("a project that isn't one has a list")
	}
}

func TestACommandWithASecretInItIsntSaved(t *testing.T) {
	for _, text := range []string{
		"curl -H 'Authorization: Bearer abcdef0123456789abcd' https://example.com",
		"deploy --token hunter2hunter2", "PGPASSWORD=hunter2 psql", "curl https://sam:hunter2@example.com",
		"deploy --token=hunter2 --at {time}", "deploy --key sk-ant-api03-a1B2a1B2a1B2a1B2",
		`curl -d '{"password":"hunter2"}' https://example.com/login`, `curl --json '{"user":"{user}","password":"hunter2"}' https://example.com`,
		`PGPASSWORD='$up3rhunter' psql`, `deploy --token '$ecret123' now`, "deploy --token {env}hunter2hunter2", "deploy --token hunter2hunter2 $HOST",
		"git config --global github.token 0123456789abcdef0123456789abcdef01234567", "deploy --key 9f8e7d6c", "deploy --key 48213377",
		"mysqldump -u root -phunter2 {db} > out.sql", "mysql -h {host} -u root -phunter2 {db}", `mysql -u root -phunter2 "$DB"`,
		`curl -H "Authorization: Basic $(echo -n sam:hunter2 | base64)" https://example.com`, "deploy --token $(echo hunter2)",
		"deploy --token $(printf %s hunter2)", "PGPASSWORD=$(echo hunter2) psql", "deploy --token $(cat <<< hunter2)",
		"git clone https://ghp_abcdefghij0123456789abcdefghij012345:{x}@github.com/a.git",
		"curl -u ghp_abcdefghij0123456789abcdefghij012345:$X https://api.example.com", "deploy --token hunter2:{region}", "deploy --token=hunter2:{region}",
		"unlock --key hunter2.prod", "redis-cli -u redis://hunter2@cache", "deploy --token $ENV'hunter2'",
		`curl -H "Authorization: Bearer $(deploy --token hunter2)" https://example.com`,
		"git clone https://0123456789abcdef0123456789abcdef01234567@example.com/site.git",
	} {
		if !hasSecretIn(text) {
			t.Errorf("%q can be saved", text)
		}
	}
	for _, text := range []string{
		publish, "deploy --token {token} --at {time}", "deploy --token={token}", `deploy --token "{token}" now`, "PGPASSWORD={password} psql",
		"deploy --token $TOKEN now", "curl -H 'Authorization: Bearer {token}' https://example.com", "make feed", "kubectl get secret -o yaml",
		"git show 1a569c2f", "ssh sam@example.com uptime", "curl https://{user}:{password}@example.com", "op read op://Site/key",
		`curl -H "X-Api-Key: {key}" https://example.com`, `curl -H "X-Api-Key: $API_KEY" https://example.com`, "curl -u sam:{password} https://example.com",
		"mysql -u root -p{password} site", `curl -d '{"password":"{password}"}' https://example.com`, "git clone ssh://{user}@example.com/site.git",
		"git clone ssh://git@example.com/site.git", "psql postgres://sam@localhost/site", "git show 0123456789abcdef0123456789abcdef01234567",
		"docker pull site@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", "sort --key=2 list.txt",
		"aws s3api get-object --bucket site --key site/index.html out.html", "aws s3api get-object --bucket b --key {folder}/{file} out",
		"aws s3api get-object --bucket b --key site/{file}", "docker login --username {user} --password {password}", "docker login -u {user} -p {password}",
		"deploy --token {token} --secret {secret}", `deploy --token "$TOKEN" --secret "$SECRET"`, "curl -u {user}:{password} https://example.com",
		`curl -u "{user}:{password}" https://example.com`, `curl -d "{\"password\":\"{password}\"}" https://example.com`,
		`curl -d '{"password":"'"$PASSWORD"'"}' https://example.com`, `curl -H "Authorization: ApiKey {key}" https://example.com`,
		`curl -H "Authorization: Bearer $(gcloud auth print-access-token)" https://example.com`, "ssh example.com 'deploy --token $TOKEN'",
		`curl -H "Authorization: Basic $(echo -n {user}:{password} | base64)" https://example.com`, `deploy --token "$(cat ~/token.txt)"`,
		"ssh {host} 'TOKEN=$TOKEN deploy'", "ssh example.com 'deploy --token=$TOKEN'", `ssh example.com 'deploy --token "$TOKEN"'`,
		"git fetch origin 0123456789abcdef0123456789abcdef01234567", "git push origin 0123456789abcdef0123456789abcdef01234567:main",
		"git -C site show 0123456789abcdef0123456789abcdef01234567", "git diff main...0123456789abcdef0123456789abcdef01234567",
		"curl --key /etc/ssl/client.pem https://example.com", "ansible-playbook site.yml --private-key ~/.ssh/deploy",
		"aws s3api get-object --bucket b --key index.html out", `aws s3api get-object --bucket b --key "site/{file}" out`, "aws s3api get-object --bucket b --key site/{name}.tar.gz out",
		"deploy --token {env}-{token}", "openssl rsa --key {key}.pem", "deploy --token ${TOKEN:?}", "redis-cli -u redis://:{password}@cache",
		"git clone https://sam@example.com/site.git", "aws secretsmanager get-secret-value --secret-id site/db",
	} {
		if hasSecretIn(text) {
			t.Errorf("%q can't be saved", text)
		}
	}
	srv, _, _, caller, project, ask := commandsWorld(t)
	if got := ask(protocol.Commands{Do: protocol.CommandsSave, Name: "Deploy", Text: "deploy --token hunter2hunter2"}); !strings.Contains(got.Why, "password or key") {
		t.Errorf("the user's gave %+v", got)
	}
	if _, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "save", "name": "Deploy", "text": "deploy --token hunter2hunter2"}); !strings.Contains(fail, "password or key") || strings.Contains(fail, "hunter2") {
		t.Errorf("an agent's gave %q", fail)
	}
	if there(filepath.Join(paths.ProjectDir(project), "commands.json")) {
		t.Error("something was written")
	}
}

// The whole of what's asked for: a saved command, filled, is at a shell's
// prompt and nothing runs until enter. Then the list says how that went, and
// what was typed in its blanks is kept nowhere.
func TestASavedCommandIsTypedAndNotRun(t *testing.T) {
	srv, ts, c, caller, project, ask := commandsWorld(t)
	_, fail := opCall(t, srv, "commands", caller, map[string]any{"do": "save", "name": "Touch", "text": "touch {file} && test -e {file} && ls {folder}"})
	if fail != "" {
		t.Fatal(fail)
	}
	saved := ask(protocol.Commands{Do: protocol.CommandsList}).List[0]
	dir := filepath.Join(sameplace.Real(os.Getenv("HOME")), "recipes-go-1")
	type_ := func(filled string) string {
		t.Helper()
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-5", Kind: "shell", Cwd: dir, Text: filled,
			Commands: &protocol.Commands{Project: project, CommandID: saved.ID, From: saved.Text}})
		tab := c.next("the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "new-5" }).Tab
		eventually(t, busy, "it to be typed", func() bool { return strings.Contains(lastLines(ts.Get(tab).Term, 24), "ready> "+filled) })
		return tab
	}
	enter := func(tab string) {
		time.Sleep(readWait + 100*time.Millisecond)
		ts.Get(tab).Term.SendKey(uv.Key{Code: uv.KeyEnter})
	}
	tab := type_("touch made && test -e made && ls .")
	time.Sleep(readWait)
	if there(filepath.Join(dir, "made")) {
		t.Fatal("it ran by itself")
	}
	now := func() protocol.SavedCommand { return ask(protocol.Commands{Do: protocol.CommandsList}).List[0] }
	eventually(t, busy, "it to be the user's", func() bool { return !now().New && now().Used != 0 })
	if now().Ran != 0 {
		t.Error("it's said to have run")
	}
	enter(tab)
	eventually(t, busy, "how it went", func() bool { return now().Ran != 0 && !now().Failed })
	if !there(filepath.Join(dir, "made")) {
		t.Error("enter didn't run it")
	}
	enter(type_("touch made && test -e made && ls gone"))
	eventually(t, busy, "that it failed", func() bool { return now().Failed })
	b, err := os.ReadFile(filepath.Join(paths.ProjectDir(project), "commands.json"))
	must(t, err)
	if strings.Contains(string(b), "made") {
		t.Errorf("what was filled in is kept:\n%s", b)
	}
}

// Another command run in that shell first says nothing about the saved one.
func TestAnotherCommandSaysNothingAboutASavedOne(t *testing.T) {
	_, ts, c, _, project, ask := commandsWorld(t)
	saved := ask(protocol.Commands{Do: protocol.CommandsSave, Name: "Fail", Text: "false"}).List[0]
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-6", Kind: "shell", Cwd: os.Getenv("HOME"), Text: "false",
		Commands: &protocol.Commands{Project: project, CommandID: saved.ID, From: saved.Text}})
	tab := c.next("the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "new-6" }).Tab
	eventually(t, busy, "it to be typed", func() bool { return strings.Contains(lastLines(ts.Get(tab).Term, 24), "ready> false") })
	time.Sleep(readWait + 100*time.Millisecond)
	tm := ts.Get(tab).Term
	tm.SendKey(uv.Key{Code: 'u', Mod: uv.ModCtrl})
	for _, line := range []string{"ls", "false"} {
		for _, r := range line {
			tm.SendKey(uv.Key{Code: r, Text: string(r)})
		}
		tm.SendKey(uv.Key{Code: uv.KeyEnter})
		eventually(t, busy, line+" to end", func() bool {
			ran := ts.Get(tab).Record.Ran
			return ran != nil && ran.Ended && ran.Command == line
		})
	}
	time.Sleep(200 * time.Millisecond)
	if got := ask(protocol.Commands{Do: protocol.CommandsList}).List[0]; got.Ran != 0 {
		t.Errorf("it's %+v", got)
	}
}

func TestASavedCommandAShellWouldMisreadIsntTyped(t *testing.T) {
	_, ts, c, _, project, ask := commandsWorld(t)
	saved := ask(protocol.Commands{Do: protocol.CommandsSave, Name: "Say", Text: "echo {what}"}).List[0]
	for _, filled := range []string{"echo hi!", "echo a\rb", "echo " + strings.Repeat("a", savedcommands.MostTyped)} {
		c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-7", Kind: "shell", Cwd: os.Getenv("HOME"), Text: filled,
			Commands: &protocol.Commands{Project: project, CommandID: saved.ID, From: saved.Text}})
		tab := c.next("the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "new-7" }).Tab
		c.next("why not", func(m protocol.Message) bool {
			return m.Type == protocol.TypeInfo && m.ID == "new-7" && strings.Contains(m.Text, "wasn't typed")
		})
		if got := lastLines(ts.Get(tab).Term, 24); strings.Contains(got, "echo") {
			t.Errorf("it was typed:\n%s", got)
		}
	}
	if got := ask(protocol.Commands{Do: protocol.CommandsList}).List[0]; got.Used != 0 {
		t.Error("it counts as used")
	}
}

// The shell gives the first four words of what it ran, past any VAR=value and
// any cd, and none for a name it doesn't know.
func TestWhatRanIsTheCommandThatWasTyped(t *testing.T) {
	for _, x := range []struct {
		typed, ran string
		its        bool
	}{
		{"make feed", "make feed", true},
		{"npm run publish -- --episode 42", "npm run publish --", true},
		{"make feed|tee out.txt", "make feed | tee", true},
		{"cd site && A=1 B='2' make feed", "make feed", true},
		{"cd site; make feed", "make feed", true},
		{"NOTE='two words' make feed", "make feed", true},
		{`A="x y" B=2 make feed`, "make feed", true},
		{"lsof -i :3000", "ls", false},
		{"git stash && git push", "git push", false},
		{"make feed", "make", false},
		{`git commit -m "a b"`, `git commit -m "a?b"`, true},
		{`curl -H "Accept: text/html" https://example.com -o out`, `curl -H "Accept:?text/html" https://example.com`, true},
		{"A=$(date +%s) make feed", "make feed", true},
		{`A=a\ b make feed`, "make feed", true},
		{`cd "a;b" && make feed`, "make feed", true},
		{"cd; make feed", "make feed", true},
		{"cd site", "cd site", true},
		{`grep "a|b" f`, `grep "a|b" f`, true},
		{`grep "a|b" f extra`, `grep "a|b" f`, false},
		{"make feed", "make feed-all", false},
	} {
		if got := isCommand(x.typed, x.ran); got != x.its {
			t.Errorf("typed %q, ran %q: %v", x.typed, x.ran, got)
		}
	}
}

func TestACommandTheShellDoesntKnowFailed(t *testing.T) {
	_, ts, c, _, project, ask := commandsWorld(t)
	saved := ask(protocol.Commands{Do: protocol.CommandsSave, Name: "Gone", Text: "gone-program now"}).List[0]
	c.send(protocol.Message{Type: protocol.TypeNew, ID: "new-7", Kind: "shell", Cwd: os.Getenv("HOME"), Text: "gone-program now",
		Commands: &protocol.Commands{Project: project, CommandID: saved.ID, From: saved.Text}})
	tab := c.next("the shell", func(m protocol.Message) bool { return m.Type == protocol.TypeNew && m.ID == "new-7" }).Tab
	tm := ts.Get(tab).Term
	eventually(t, busy, "it to be typed", func() bool { return strings.Contains(lastLines(tm, 24), "ready> gone-program now") })
	time.Sleep(readWait + 100*time.Millisecond)
	tm.SendKey(uv.Key{Code: uv.KeyEnter})
	eventually(t, busy, "it to be noted", func() bool {
		got := ask(protocol.Commands{Do: protocol.CommandsList}).List[0]
		return got.Ran != 0 && got.Failed
	})
}
