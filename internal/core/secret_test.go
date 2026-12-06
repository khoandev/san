package core

import "testing"

func TestRedactSecrets(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"aws key", "key AKIAIOSFODNN7EXAMPLE here", "key " + RedactedSecret + " here"},
		{"github token", "ghp_abcdefghijklmnopqrstuvwxyz0123456789", RedactedSecret},
		{"npm token", "npm_abcdefghijklmnopqrstuvwxyz0123456789", RedactedSecret},
		{"bearer token", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz", "Authorization: " + RedactedSecret},
		{"assigned secret", "API_KEY=abc123def456ghi789", "API_KEY=" + RedactedSecret},
		{"quoted password", `password: "correct horse battery staple"`, "password: " + RedactedSecret},
		{"short token is prose", "token: expired", "token: expired"},
		{"word prefix is prose", "authentication configuration", "authentication configuration"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RedactSecrets(tc.in); got != tc.want {
				t.Fatalf("RedactSecrets(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRedactSecretsIsIdempotent(t *testing.T) {
	in := "token=abc123def456ghi789"
	once := RedactSecrets(in)
	if twice := RedactSecrets(once); twice != once {
		t.Fatalf("second pass changed %q to %q", once, twice)
	}
}
