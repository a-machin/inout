package digest

import (
	"slices"
	"testing"
)

func TestCommandLabels(t *testing.T) {
	for script, want := range map[string][]string{
		"make test": {"make test"},
		"cd /a/zebedee && git -C /a/b rebase main": {"git rebase"},
		"TOKEN=abc gh pr view 3":                   {"gh pr view"},
		"ssh box.example.com":                      {"ssh"},
		"docker compose up -d":                     {"docker compose up"},
		"docker compose -f zeb.yml up":             {"docker compose up"},
		"docker exec zebedee-db ls":                {"docker exec"},
		"npm run zebedee":                          {"npm run"},
		"npm run test:unit":                        {"npm run test:unit"},
		"./scripts/zebedee.sh":                     nil,
		"/x/Will-Green.sh":                         nil,
		"/home/will":                               nil,
		"/home/will/":                              nil,
		"/var/home/will":                           nil,
		"/Users/will --x":                          nil,
		"https://zebcorp.example/Green":            nil,
		"https://zebcorp.example/page":             nil,
		"echo $((1<<3)) && make test":              {"make test"},
		"git commit -m \"$(cat <<'EOF'\nsay \"don't\" once\nEOF\n)\" && git push": {"git commit", "git push"},
		"scripts/build": {"build (script)"},
		"cat <<'EOF' > x\ngit push\nEOF\nmake lint":       {"make lint"},
		"cat <<-EOF | make lint\ngit push\n\tEOF\ngo vet": {"make lint", "go vet"},
		`echo "git push && make x"`:                       nil,
		`git commit -m "make test; git push"`:             {"git commit"},
		"ls | grep x":                                     nil,
		"go test ./... 2>&1 | tail -5":                    {"go test"},
		"for f in a b; do go vet $f; done":                {"go vet"},
		"sudo /usr/local/bin/docker ps":                   {"docker ps"},
		"timeout 30 make test":                            {"make test"},
		"make test # git push":                            {"make test"},
		"make test && make test":                          {"make test"},
		"make deploy-zebcorp":                             {"make"},
		"git push \\\n  origin main":                      {"git push"},
		"sail artisan migrate":                            {"sail artisan migrate"},
		"git 'zebedee":                                    {"git"},
		"":                                                nil,
		"php artisan make:migration add_zebedee_to_users": {"php artisan make:migration"},
		"make zero-seven-seven-zero-nine":                 {"make"},
		"docker -H partner ps":                            {"docker ps"},
		"docker --platform partner ps":                    {"docker ps"},
		"docker --host partner ps":                        {"docker ps"},
		"helm --namespace customer list":                  {"helm list"},
		"kubectl --kubeconfig partner get pods":           {"kubectl get"},
		"aws --endpoint-url page s3 ls":                   {"aws s3 ls"},
		"gcloud --project customer auth login":            {"gcloud auth login"},
		"claude --resume will":                            {"claude"},
		"claude -p fix the page":                          {"claude"},
		"claude --model page mcp list":                    {"claude mcp"},
		"claude update":                                   {"claude update"},
		"git --no-pager log":                              {"git log"},
		"../will/":                                        nil,
		"make zero:seven_seven":                           {"make"},
		"./zero-seven-seven.sh":                           nil,
		"make blue-page":                                  {"make"},
		"./scripts/run-tests.sh":                          {"run-tests (script)"},
		"git merge-base main x && git cherry-pick x":      {"git merge-base", "git cherry-pick"},
		"kubectl -n zebcorp get pods":                     {"kubectl get"},
	} {
		if got := commandLabels(script); !slices.Equal(got, want) {
			t.Errorf("%q\n got %q\nwant %q", script, got, want)
		}
	}
}
