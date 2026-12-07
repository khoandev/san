package setting

import (
	"slices"
	"testing"
)

func TestCompoundStatementRedirects(t *testing.T) {
	for _, command := range []string{
		"{ cat example.go; } > review-copy.go",
		"{ cat example.go; } >> review-copy.go",
		"(cat example.go) > review-copy.go",
		"(cat example.go) >> review-copy.go",
		"{ (cat example.go); } > review-copy.go",
		"({ cat example.go; } >> review-copy.go)",
		"{ { cat example.go; } > /dev/null; } > review-copy.go",
		"{ cat example.go; } &> review-copy.go",
		"(cat example.go) &>> review-copy.go",
		"{ cat example.go; } >| review-copy.go",
		"{ cat example.go; } >& review-copy.go",
		"cat example.go >| review-copy.go",
		"cat example.go >& review-copy.go",
		"cat example.go; > review-copy.go",
	} {
		t.Run(command, func(t *testing.T) {
			file := parseBashAST(command)
			if file == nil {
				t.Fatal("parse failed")
			}
			found := false
			for _, cmd := range extractCommandsAST(file) {
				found = found || slices.Contains(cmd.RedirPaths, "review-copy.go")
			}
			if !found {
				t.Fatal("output redirect lost during extraction")
			}
			if IsReadOnlyBashCommand(command) {
				t.Fatal("file output classified as read-only")
			}
		})
	}

	// "<>" is the one output form oh-my-pi's patterns do not name: it is not
	// ">>" and its ">" follows "<", so the classifier calls it a read.
	for _, command := range []string{
		"(cat example.go) <> review-copy.go",
		"cat example.go <> review-copy.go",
	} {
		if !IsReadOnlyBashCommand(command) {
			t.Errorf("oh-my-pi admits %q; classifier rejected it", command)
		}
	}
}

// A redirect to /dev/null or a file-descriptor duplication writes nothing, so
// it stays a read even under oh-my-pi's ">" pattern. A real file target does not.
func TestNullAndDuplicateOutputStreamsAreReadOnly(t *testing.T) {
	for _, command := range []string{
		"{ cat example.go; } > /dev/null",
		"(cat example.go) >> /dev/null",
		"{ (cat example.go); } 2> /dev/null",
		"{ { cat example.go; } >> /dev/null; } > /dev/null",
		"{ cat example.go; } >& /dev/null",
		"{ cat example.go; } 2>&1",
		"(cat example.go) 2>&1-",
		"cat example.go 2>&-",
	} {
		t.Run(command, func(t *testing.T) {
			if !IsReadOnlyBashCommand(command) {
				t.Fatal("harmless output redirect treated as a write")
			}
		})
	}

	// The forced-clobber form is not in the benign set for oh-my-pi's ">" rule;
	// a real file target stays a write.
	for _, command := range []string{
		"{ cat example.go; } >| /dev/null",
		"cat example.go > review-copy.go",
		"cat example.go >> review-copy.go",
	} {
		t.Run(command, func(t *testing.T) {
			if IsReadOnlyBashCommand(command) {
				t.Fatal("output redirect treated as read-only")
			}
		})
	}

	if isDestructiveCommand("cat x > /dev/null") {
		t.Error("redirect to /dev/null counted as destructive")
	}
	if IsReadOnlyBashCommand("echo x > /dev/sda") {
		t.Error("device write classified read-only")
	}

	for _, command := range []string{
		"{ cat example.go; }",
		"(cat example.go)",
		"{ (cat example.go); } < example.go",
	} {
		t.Run(command, func(t *testing.T) {
			if !IsReadOnlyBashCommand(command) {
				t.Fatal("plain read rejected")
			}
		})
	}
}

func TestCompoundStatementSensitiveRedirect(t *testing.T) {
	file := parseBashAST("{ (cat example.go); } > /etc/passwd")
	if file == nil {
		t.Fatal("parse failed")
	}
	if checkASTSecurity(file) == "" {
		t.Fatal("compound redirect to sensitive path escaped security check")
	}
}
