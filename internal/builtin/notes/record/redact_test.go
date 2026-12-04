package record

import "testing"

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
