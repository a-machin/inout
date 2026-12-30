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
		{Name: "docs", Command: []string{"python3", "-m", "http.server", "8000"}, Port: 8000, Repo: git, Folder: ".", Running: true},
		{Name: "mail", Command: []string{"mailbox"}, Folder: made("mail"), Running: true},
		{Name: "shop", Command: []string{"cargo", "run", "-p", "shop"}, Port: 4100, Repo: git, Folder: ".", Running: true},
		{Name: "mock", Command: []string{"env", "MOCK=1", "yarn", "dev"}, Repo: git, Folder: ".", Running: true},
		{Name: "jobs", Command: []string{"node", "worker.js"}, Port: 4200, Repo: git, Folder: ".", Running: true},
		{Name: "lint", Command: []string{"env", "-C", "../garden", "make", "lint"}, Repo: git, Folder: "site", Running: true},
		{Name: "builds", Command: []string{"watch", "-n", "5", "make", "build"}, Repo: git, Folder: ".", Running: true},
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

		{repo, "cargo run -p shop", "shop"},
		{repo, "MOCK=1 PORT=4001 yarn dev -p 4001", "mock"},
		{repo, "node worker.js --host 127.0.0.1 -b :4300", "jobs"},
		{site, ". ~/.nvm/nvm.sh && npm run dev", "web"},

		{repo, "cargo run -p api", ""},
		{repo, "cargo run", ""},
		{repo, "cargo run -p $CRATE", ""},
		{repo, "yarn dev", ""},
		{repo, "node worker.js 2024", ""},
		{repo, "node worker.js -b main", ""},
		{repo, "node worker.js -b 500", ""},
		{repo, "node worker.js --host staging", ""},
		{site, "export $(cat .env.staging | xargs) && npm run dev", ""},
		{repo, "mailbox", ""},
		{site, "../serve", ""},
		{repo, "make build", ""},
		{site, `eval "export APP=garden"; npm run dev`, ""},
		{site, "make lint", ""},
		{site, "DB_HOST=staging npm run dev", ""},
		{site, "HOST=staging.example npm run dev", ""},
		{site, "HOST=203.0.113.9 npm run dev", ""},
		{site, "HOST=0.0.0.0 npm run dev", "web"},
		{site, ". ./.env.staging && npm run dev", ""},
		{site, "set -a; source .env; set +a; npm run dev", ""},
		{site, "env -C ../admin npm run dev", ""},
		{site, "dev() { npm run dev; }", ""},
		{site, "INOUT_OWN_COPY=1 npm run dev", ""},
		{site, "INOUT_OWN_COPY=1 npm i && npm run dev", ""},
		{tags, "INOUT_OWN_COPY=1 cd site && npm run dev", ""},
		{site, "env INOUT_OWN_COPY=1 PORT=4000 npm run dev &", ""},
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
		if got, _ := Typed(c.command, c.dir, list); got.Name != c.want {
			t.Errorf("%q in %s is %q, want %q", c.command, c.dir, got.Name, c.want)
		}
	}
	if got, _ := TypedWords([]string{"sh", "-c", "npm run dev"}, site, list); got.Name != "web" {
		t.Errorf("a shell started with it is %q", got.Name)
	}
}

// One worktree's server is no reason to stop another's.
func TestTypedForOneWorktree(t *testing.T) {
	base := sameplace.Real(t.TempDir())
	repo, photos := filepath.Join(base, "recipe"), filepath.Join(base, "recipe-photos")
	own := filepath.Join(repo, ".git", "worktrees", "photos")
	for _, dir := range []string{own, photos} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, text := range map[string]string{filepath.Join(photos, ".git"): "gitdir: " + own, filepath.Join(own, "commondir"): "../.."} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	web := Entry{Name: "web", Command: []string{"npm", "run", "dev", "--", "--port", PortMark}, Port: 5173, PerWorktree: true}
	git := filepath.Join(repo, ".git")
	list := []Known{
		{Name: "web", Command: web.ForPort(5174).Command, Repo: git, Folder: ".", Root: photos, Port: 5174, Running: true},
		{Name: "web", Command: web.ForPort(5173).Command, Repo: git, Folder: ".", Port: 5173},
	}
	for _, c := range []struct{ dir, command, want string }{
		{photos, "npm run dev", "web"},
		{photos, "npm run dev -- --port 5174", "web"},
		{photos, "PORT=5190 npm run dev", "web"},
		{repo, "cd ../recipe-photos && npm run dev", "web"},
		{repo, "npm run dev", ""},
		{repo, "npm run dev -- --port 5174", ""},
	} {
		if got, _ := Typed(c.command, c.dir, list); got.Name != c.want || c.want != "" && got.Root != photos {
			t.Errorf("%q in %s is %+v, want %q", c.command, c.dir, got, c.want)
		}
	}
}
