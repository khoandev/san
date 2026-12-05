package sloppyedit

import "unicode/utf8"

// truncateRunes is phi's util.TruncateRunes, kept local so the engine has no
// dependency on phi's utility package.
func truncateRunes(s string, n int, suffix string) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + suffix
}
