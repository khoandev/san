package chat

import (
	"strings"

	"github.com/genai-io/san/internal/app/tui/widgets"
)

func shortAgentDisplayID(id string) string {
	if len(id) > 12 {
		return id[:4] + "…" + id[len(id)-4:]
	}
	return id
}

func agentIdentityColor(identity AgentDisplay, configured map[string]string) widgets.AdaptiveColor {
	if color := configured[strings.ToLower(identity.Name)]; color != "" {
		return agentColor(color)
	}
	return identityPalette[max(0, identity.ColorKey)%len(identityPalette)]
}

func renderAgentMessageLine(icon, dir, id, subject string, width int, identities map[string]AgentDisplay, configured map[string]string, notes ...string) string {
	if identity, ok := identities[id]; ok {
		return renderIdentityMessageLine(icon, dir, AgentDisplayName(identity, identities), subject, width, agentIdentityColor(identity, configured), notes...)
	}
	name := shortAgentDisplayID(id)
	if id == "main" {
		name = "the main conversation"
	}
	return renderIdentityMessageLine(icon, dir, name, subject, width, hashedIdentityColor(id), notes...)
}
