package setupfile

import (
	"slices"
	"strings"
	"testing"
)

func TestWithoutSecretsTakesOutOnlyTheSecret(t *testing.T) {
	for _, c := range []struct{ name, text, secret, want string }{
		{"an option", "Run it with --access-key hunter22 --port 80", "hunter22", "Run it with --access-key [redacted] --port 80"},
		{"a variable", "PGPASS=hunter22 psql", "hunter22", ""},
		{"a passphrase", "passphrase: correct horse battery", "correct horse battery", "passphrase: [redacted]"},
		{"a sentence", "The password is hunter22.", "hunter22", ""},
		{"an address", "postgres://sam:hunter22@db.example.com/x", "hunter22", ""},
		{"a key by its start", "it is s" + "k-live-abc12345678", "abc12345678", ""},
	} {
		got, lines := WithoutSecrets("First\n" + c.text + "\nLast")
		if strings.Contains(got, c.secret) || !strings.HasPrefix(got, "First\n") || !strings.HasSuffix(got, "\nLast") {
			t.Errorf("%s: got %q", c.name, got)
		}
		if c.want != "" && got != "First\n"+c.want+"\nLast" {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if !slices.Equal(lines, []int{2}) {
			t.Errorf("%s: lines %v, want [2]", c.name, lines)
		}
	}
}

func TestWithoutSecretsLeavesPlainWordsAlone(t *testing.T) {
	for _, text := range []string{
		"", "Nothing here\n\nat all\n",
		"Give it --key <name> and --auth $API_KEY",
		"The env_key=NAME setting is the name of a variable",
		"The token use line, and the keys after the prefix",
		"https://example.com/a?b=c and git@example.com:sam/bike-routes.git",
	} {
		if got, lines := WithoutSecrets(text); got != text || len(lines) != 0 {
			t.Errorf("%q became %q, lines %v", text, got, lines)
		}
	}
}

func TestWithoutSecretsCountsLinesPastAKeyOfSeveralLines(t *testing.T) {
	key := "-----BEGIN PRIVATE" + " KEY-----\nabc\ndef\n-----END PRIVATE" + " KEY-----"
	got, lines := WithoutSecrets("one\n" + key + "\nsix\n--token hunter22\n")
	if strings.Contains(got, "abc") || strings.Contains(got, "hunter22") || !strings.Contains(got, "\nsix\n") {
		t.Errorf("got %q", got)
	}
	if !slices.Equal(lines, []int{2, 7}) {
		t.Errorf("lines %v, want [2 7]", lines)
	}
}
