// The optional token-savings segment of the status line. Values come from the
// session counters; enabled switches come from live settings so the segment
// tracks /settings changes without a restart.
package tui

import (
	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/optimization"
)

func (m *model) optimizationStatus() chat.OptimizationStatus {
	if !m.env.ShowOptimizationBar {
		return chat.OptimizationStatus{}
	}
	var status chat.OptimizationStatus
	if settings := m.features.Setting; settings != nil {
		status.ShowRTK = settings.RTK()
		status.ShowMacro = settings.MacroCommands()
		status.ShowContext = settings.ContextPruning()
	}
	if !status.ShowRTK && !status.ShowMacro && !status.ShowContext {
		return chat.OptimizationStatus{}
	}
	stats := optimization.Snapshot()
	status.RTKTokensSaved = stats.RTKTokensSaved
	status.MacroCommands = stats.MacroCommands
	status.ContextTokensSaved = stats.ContextTokensSaved
	return status
}
