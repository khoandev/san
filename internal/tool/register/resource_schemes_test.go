package register_test

import (
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
	_ "github.com/genai-io/san/internal/resource/memory"
	_ "github.com/genai-io/san/internal/session"
	_ "github.com/genai-io/san/internal/task"
	_ "github.com/genai-io/san/internal/tool/register"
)

// TestEverySchemeRegistered pins the scheme catalogue every host serves.
func TestEverySchemeRegistered(t *testing.T) {
	want := []string{
		"agent", "artifact", "conflict", "file", "help", "history", "http",
		"https", "local", "memory", "plan", "proc", "skill",
	}
	got := resource.Default().Schemes()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Schemes() = %v, want %v", got, want)
	}
}

// TestDescribeStable proves the prompt-prefix catalogue does not drift.
func TestDescribeStable(t *testing.T) {
	first := resource.Default().Describe()
	if second := resource.Default().Describe(); first != second {
		t.Fatalf("Describe() changed between calls:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	for _, scheme := range []string{"local://", "help://", "conflict://"} {
		if !strings.Contains(first, scheme) {
			t.Errorf("Describe() missing %s:\n%s", scheme, first)
		}
	}
}
