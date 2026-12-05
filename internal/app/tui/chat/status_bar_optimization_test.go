package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/setting"
)

func TestOptimizationStatusText(t *testing.T) {
	all := OptimizationStatus{
		ShowRTK: true, RTKTokensSaved: 1234,
		ShowMacro: true, MacroCommands: 4,
		ShowContext: true, ContextTokensSaved: 800,
	}
	got := all.Text()
	for _, want := range []string{"⚡ 1.2k", "⧉ 4", "✂ 800"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Text() = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "\n") || strings.Contains(got, "·") {
		t.Fatalf("Text() must stay one compact segment: %q", got)
	}

	rtkOnly := OptimizationStatus{ShowRTK: true, RTKTokensSaved: 99}
	if got := rtkOnly.Text(); got != "⚡ 99" {
		t.Fatalf("Text() = %q, want only the RTK value", got)
	}
	if got := (OptimizationStatus{}).Text(); got != "" {
		t.Fatalf("no enabled optimization = %q, want empty", got)
	}
}

func TestOptimizationSitsBeforeTheMode(t *testing.T) {
	got := RenderModeStatus(OperationModeParams{
		Mode: setting.ModeBypassPermissions, ModelName: "Opus",
		ContextTokens: 1000, ContextWindow: 200000, Width: 120,
		Optimization: OptimizationStatus{ShowRTK: true, RTKTokensSaved: 1234},
	})
	if strings.Contains(got, "\n") {
		t.Fatalf("status line wrapped: %q", got)
	}
	plain := ansi.Strip(got)
	savings := strings.Index(plain, "⚡ 1.2k")
	mode := strings.Index(plain, "YOLO")
	if savings < 0 || mode < 0 || savings > mode {
		t.Fatalf("optimization must precede the mode indicator: %q", plain)
	}
	if !strings.Contains(plain, "Opus") {
		t.Fatalf("model segment disappeared: %q", plain)
	}
}
