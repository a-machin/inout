package repos

import "testing"

func TestLabel(t *testing.T) {
	others := []string{"/src/work/app", "/src/play/app", "/old/play/app", "/src/inout", ""}
	for repo, want := range map[string]string{
		"/src/inout": "inout", "/src/work/app": "work/app", "/src/play/app": "src/play/app", "/app": "app",
	} {
		if got := Label(repo, others); got != want {
			t.Errorf("%s is called %q, want %q", repo, got, want)
		}
	}
}
