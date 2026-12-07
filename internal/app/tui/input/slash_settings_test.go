package input

import (
	"context"
	"testing"
)

// /config was a deprecated alias and is now unknown.
func TestConfigCommandIsGone(t *testing.T) {
	m := New("", 80, nil, SelectorBindings{})
	c := NewSlashCommandController(SlashCommandEnv{Input: &m, Width: 100, Height: 30})

	if _, _, handled := c.executeBuiltinCommand(context.Background(), "config", ""); handled || m.Settings.IsActive() {
		t.Fatal("/config still dispatches")
	}
}
