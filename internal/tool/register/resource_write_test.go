package register_test

import (
	"context"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/resource"
	_ "github.com/genai-io/san/internal/resource/memory"
	_ "github.com/genai-io/san/internal/tool/register"
)

// TestOnlyFilesAndPlansAreWritable proves the capability check the router
// applies to every registered scheme, not just a stub.
func TestOnlyFilesAndPlansAreWritable(t *testing.T) {
	for _, target := range []string{
		"artifact://call-1",
		"http://example.com/page",
		"https://example.com/page",
		"skill://demo",
		"memory://note.md",
		"agent://reviewer",
	} {
		_, err := resource.Default().Write(context.Background(), target, "x")
		if err == nil || !strings.Contains(err.Error(), "not writable") {
			t.Errorf("Write(%s) error = %v, want not writable", target, err)
		}
	}
}
