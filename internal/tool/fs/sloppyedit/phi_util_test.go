package sloppyedit

import "strings"

// normalizeLF is phi's util.NormalizeLF, kept local because the ported parity
// test would otherwise need a dependency on phi's utility package. Only the
// name changed; the body is verbatim.
func normalizeLF(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}
