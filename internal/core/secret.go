package core

import (
	"regexp"
	"strings"
)

// RedactedSecret replaces credential-shaped text before it is persisted or
// sent to a side model. Keep the marker stable: tests and notices rely on it.
const RedactedSecret = "[REDACTED]"

// fixedSecretPatterns catch provider tokens with a recognizable prefix. Each
// is anchored on a literal so the scan cannot backtrack over arbitrary prose.
var fixedSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?:AKIA|ASIA)[A-Z0-9]{16}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`npm_[A-Za-z0-9]{30,}`),
	regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`AIza[A-Za-z0-9_-]{30,}`),
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{16,}`),
}

// secretAssignment matches KEY=value and KEY: value forms. The value is
// inspected separately: only a credential-looking value is removed, so
// `token: expired` or `key: name` survives.
var secretAssignment = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?key|secret|password|passwd|token)\b\s*[:=]\s*("[^"]*"|'[^']*'|[^\s"']+)`)

// RedactSecrets replaces credential-shaped tokens with RedactedSecret. It is a
// coarse guard, not a secret scanner: memory and skills are replayed into later
// prompts, so an accidentally captured credential must not be stored.
func RedactSecrets(text string) string {
	if text == "" {
		return text
	}
	out := text
	for _, pattern := range fixedSecretPatterns {
		out = pattern.ReplaceAllString(out, RedactedSecret)
	}
	return redactAssignments(out)
}

func redactAssignments(text string) string {
	matches := secretAssignment.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		value := text[match[4]:match[5]]
		if !looksLikeSecret(value) {
			continue
		}
		out.WriteString(text[last:match[4]])
		out.WriteString(RedactedSecret)
		last = match[5]
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// looksLikeSecret accepts values that mix letters and digits, or long values
// with no obvious structure. Short words and placeholders stay readable.
func looksLikeSecret(value string) bool {
	value = strings.Trim(value, `"'`)
	if len(value) < 12 {
		return false
	}
	var letter, digit bool
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letter = true
		}
	}
	return digit && letter || len(value) >= 24
}
