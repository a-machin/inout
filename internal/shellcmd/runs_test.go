package shellcmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestRuns(t *testing.T) {
	t.Setenv("HOME", "/home/sam")
	for command, want := range map[string][]string{
		"npm run dev": {"/r: npm run dev"},
		"PORT=3001 nohup npm run dev > log 2>&1 &":    {"/r: PORT=3001 | npm run dev"},
		"cd site && npm run dev":                      {"/r/site: npm run dev"},
		"cd site; cd ../api; ./serve":                 {"/r/api: ./serve"},
		"(cd site && npm i); npm run dev":             {"/r/site: npm i", "/r: npm run dev"},
		"(cd site; npm i) && (cd api; ./serve)":       {"/r/site: npm i", "/r/api: ./serve"},
		"cd ~/recipe && npm run dev":                  {"/home/sam/recipe: npm run dev"},
		"cd /srv/x/ && npm run dev":                   {"/srv/x: npm run dev"},
		`cd "$DIR" && npm run dev`:                    {"?: npm run dev"},
		"cd $(git rev-parse --show-toplevel) && make": {"?: make"},
		"cd - && make":                                {"?: make"},
		"cd $X; cd site; make":                        {"?: make"},
		"cd $X; cd /srv; make":                        {"/srv: make"},
		"popd; make":                                  {"?: make"},
		"export APP=shop; npm run dev":                {"/r: APP=shop | npm run dev"},
		"bash -c 'cd site && npm run dev'":            {"/r: bash -c cd site && npm run dev", "/r/site: npm run dev"},
		`eval "npm run dev"`:                          {"/r: eval npm run dev", "/r: npm run dev"},
		`git commit -m "npm run dev"`:                 {"/r: git commit -m npm run dev"},
		"cat <<EOF\nnpm run dev\nEOF":                 {"/r: cat"},
		"APP=shop; export APP; make":                  {"/r: APP=shop | make"},
		"N=1; make":                                   {"/r: make"},
		"source .env.staging && make":                 {"/r: ? | make"},
		"set -a; . ./.env; make":                      {"/r: ? ? | make"},
		". ~/.nvm/nvm.sh && make":                     {"/r: make"},
		". venv/bin/activate; make":                   {"/r: make"},
		"unset KEY; make":                             {"/r: ? | make"},
		"set -e; make":                                {"/r: make"},
		"env -C ../x make":                            {"?: make"},
		"env --chdir=../x make":                       {"?: make"},
		"env -iC../x make":                            {"?: ? | make"},
		"caffeinate -i sudo -u sam make":              {"/r: make"},
		"/usr/bin/watch make":                         {"/r: watch make"},
		"export $(cat .env | xargs) && make":          {"/r: ? | make"},
		"export APP; APP=shop; make":                  {"/r: ? | make"},
		"eval \"$(cat .env)\"; make":                  {"/r: eval $()", "/r: $()", "/r: ? | make"},
		"env -u KEY make":                             {"/r: ? | make"},
		"watch -n 5 make build":                       {"/r: watch -n 5 make build"},
		"OWN=1 cd site && make":                       {"/r/site: OWN=1 | make"},
		"dev() { make; }":                             nil,
		"function dev { make; }":                      nil,
		"# npm run dev":                               nil,
		"":                                            nil,
	} {
		var got []string
		for _, r := range Runs(command, "/r") {
			dir, set := r.Dir, ""
			if dir == "" {
				dir = "?"
			}
			if len(r.Set) > 0 {
				set = strings.Join(r.Set, " ") + " | "
			}
			got = append(got, fmt.Sprintf("%s: %s%s", dir, set, strings.Join(r.Words, " ")))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q runs %q, want %q", command, got, want)
		}
	}
	if got := RunsWords([]string{"sh", "-c", "cd site && npm run dev"}, "/r"); len(got) != 2 || got[1].Dir != "/r/site" {
		t.Errorf("a shell started by its words runs %+v", got)
	}
}
