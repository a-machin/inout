package record

import (
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"private key", "Here:\n-----BEGIN RSA PRIVATE KEY-----\nMIIEow\nIBAAK\n-----END RSA PRIVATE KEY-----\nafter", "Here:\n[redacted]\nafter"},
		{"private key cut off", "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq", "[redacted]"},
		{"authorisation header", "Authorization: Bearer abc12345", "Authorization: [redacted]"},
		{"bearer token", "curl -H 'X-Auth: Bearer abc12345'", "curl -H 'X-Auth: Bearer [redacted]'"},
		{"short bearer kept", "the Bearer abc scheme", "the Bearer abc scheme"},
		{"password", "password=hunter2", "password=[redacted]"},
		{"quoted api key", `{"api_key": "abc def"}`, `{"api_key": "[redacted]"}`},
		{"escaped quotes", `{\"client_secret\":\"abc\"}`, `{\"client_secret\":\"[redacted]\"}`},
		{"api key flag", "--api-key xyz", "--api-key [redacted]"},
		{"max tokens kept", "max_tokens: 4096", "max_tokens: 4096"},
		{"aws key id", "key AKIAIOSFODNN7EXAMPLE here", "key [redacted] here"},
		{"aws secret", "secret wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "secret [redacted]"},
		{"github token", "token ghp_abc123DEF456 used", "token [redacted] used"},
		{"slack token", "xoxb-123-abc", "[redacted]"},
		{"aws key ids side by side", "AKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE", "[redacted] [redacted]"},
		{"aws key id in a longer word kept", "xAKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE1", "xAKIAIOSFODNN7EXAMPLE AKIAIOSFODNN7EXAMPLE1"},
		{"github tokens side by side", "ghp_abc1 ghp_abc2,ghp_abc3", "[redacted] [redacted],[redacted]"},
		{"github token after an underscore", "a_ghp_abc1_ghp_abc2", "a_[redacted]_[redacted]"},
		{"github token in a longer word kept", "xghp_abc1", "xghp_abc1"},
		{"github fine-grained token", "\ngithub_pat_11AB_cd", "\n[redacted]"},
		{"slack token in a longer word kept", "xxoxb-123-abc", "xxoxb-123-abc"},
		{"a secret after names that aren't", "key=key=password=hunter2 next", "key=key=password=[redacted] next"},
		{"jwt", "jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl ok", "jwt [redacted] ok"},
		{"long random string", "id q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ end", "id [redacted] end"},
		{"url secret parameter", "see https://x.test/a?token=s3cret&page=2 now", "see https://x.test/a?token=[redacted]&page=2 now"},
		{"url kept whole", "https://docs.test/d/q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ/edit", "https://docs.test/d/q8Zr3TnX1vLp6YwK2mHs9DcF4bGj7NeQ0aRu5WtVyBxZ/edit"},
		{"prose", "We set max_tokens: 4096, pushed a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0 and internal/builtin/notes/record/transcript_test.go.", "We set max_tokens: 4096, pushed a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d0 and internal/builtin/notes/record/transcript_test.go."},
	}
	for _, c := range cases {
		if got := Redact(c.in); got != c.want {
			t.Errorf("%s: Redact(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// A long command takes about as long for its length as a short one. Names,
// fine-grained and Slack tokens and JWTs were slow, as the rest of the text was
// read again at each. The others are here so they don't become slow.
func TestRedactKeepsUpWithALongCommand(t *testing.T) {
	const size = 128 << 10
	for name, piece := range map[string]string{
		"names":              "key=",
		"quoted names":       `key="`,
		"secret names":       "token=",
		"flags":              "--token ",
		"aws key ids":        "xAKIAIOSFODNN7EXAMPLE",
		"github tokens":      "xghp_",
		"fine-grained":       "xgithub_pat_",
		"slack tokens":       "xxoxb-",
		"jwts":               "xeyJ",
		"private key starts": "-----BEGIN PRIVATE KEY-----!",
		"links":              "https://x.test/?key=",
		"one long word":      "a",
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Repeat(piece, size/len(piece)) + ".a.a"
			start := time.Now()
			Redact(text)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("%d KB took %s", len(text)>>10, took.Round(time.Millisecond))
			}
		})
	}
}
