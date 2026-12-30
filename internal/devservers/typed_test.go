package devservers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AaronMachin/inout/internal/sameplace"
)

func TestTyped(t *testing.T) {
	base := sameplace.Real(t.TempDir())
	made := func(parts ...string) string {
		dir := filepath.Join(append([]string{base}, parts...)...)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	made("recipe", ".git", "worktrees", "tags")
	repo := filepath.Join(base, "recipe")
	tags := made("recipe-tags")
	for _, dir := range []string{repo, tags} {
		for _, in := range []string{"site", "admin"} {
			if err := os.MkdirAll(filepath.Join(dir, in), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	own := filepath.Join(repo, ".git", "worktrees", "tags")
	write(filepath.Join(tags, ".git"), "gitdir: "+own+"\n")
	write(filepath.Join(own, "commondir"), "../..\n")
	other := made("garden", "site")
	made("garden", ".git")

	git := filepath.Join(repo, ".git")
	web := Known{Name: "web", Command: []string{"npm", "run", "dev"}, Repo: git, Folder: "site", Running: true}
	list := []Known{web,
		{Name: "admin", Command: []string{"npm", "run", "dev"}, Repo: git, Folder: "admin"},
		{Name: "api", Command: []string{"env", "APP=shop", "./serve", "--port", "4000"}, Repo: git, Folder: ".", Running: true},
		{Name: "api-two", Command: []string{"env", "APP=shop", "./serve", "--port", "4001"}, Repo: git, Folder: "."},
		{Name: "docs", Command: []string{"python3", "-m", "http.server", "8000"}, Repo: git, Folder: ".", Running: true},
		{Name: "mail", Command: []string{"mailbox"}, Folder: made("mail"), Running: true},
	}
	site, tagSite := filepath.Join(repo, "site"), filepath.Join(tags, "site")
	for _, c := range []struct{ dir, command, want string }{
		{site, "npm run dev", "web"},
		{tagSite, "npm run dev", "web"},
		{tags, "cd site && npm run dev", "web"},
		{tags, "cd site && npm install && npm run dev", "web"},
		{other, "cd " + tagSite + " && npm run dev", "web"},
		{site, "PORT=3001 npm run dev &", "web"},
		{site, "BROWSER=none nohup npm run dev -- --port 5174 > /tmp/log 2>&1 &", "web"},
		{site, "npm run dev -- --host 0.0.0.0 --port=5174 --strictPort", "web"},
		{site, "npm run dev -- --port $PORT", "web"},
		{site, "timeout 20 npm run dev | head", "web"},
		{site, "bash -lc 'npm run dev'", "web"},
		{site, "/usr/local/bin/npm run dev", "web"},
		{repo, "APP=shop ./serve --port 4000", "api"},
		{repo, "python3 -m http.server 8123", "docs"},
		{filepath.Join(base, "mail"), "mailbox", "mail"},

		{repo, "npm run dev", ""},   // no server runs there
		{other, "npm run dev", ""},  // another repo
		{site, "npm run build", ""}, // another script
		{site, "npm run dev:mock", ""},
		{site, "npm run dev -- --help", ""},
		{site, "npm run", ""},
		{site, "APP=garden npm run dev", ""},
		{site, "export APP=garden && npm run dev", ""},
		{site, `cd "$DIR" && npm run dev`, ""},
		{site, "(cd ../admin && npm run dev)", ""}, // on the list and not running
		{site, `git commit -m "npm run dev"`, ""},
		{site, "grep -rn 'npm run dev' .", ""},
		{site, "ssh box npm run dev", ""},
		{site, "docker exec app npm run dev", ""},
		{site, "cat > notes <<EOF\nnpm run dev\nEOF", ""},
		{repo, "APP=shop ./serve --port 4001", ""}, // the other one's very words
		{repo, "APP=shop ./serve --port 4002", ""}, // either's
		{repo, "APP=garden ./serve --port 4000", ""},
		{repo, "APP=shop ./serve migrate", ""},
		{repo, "APP=shop bin/serve --port 4000", ""},
		{repo, "python3 -m http.server --help", ""},
		{base, "mailbox", ""},
	} {
		if got := Typed(c.command, c.dir, list); got != c.want {
			t.Errorf("%q in %s is %q, want %q", c.command, c.dir, got, c.want)
		}
	}
	if got := TypedWords([]string{"sh", "-c", "npm run dev"}, site, list); got != "web" {
		t.Errorf("a shell started with it is %q", got)
	}
}
