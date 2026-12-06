package input

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestPlanCommandForwardsItsArguments(t *testing.T) {
	var got string
	c := NewSlashCommandController(SlashCommandEnv{PlanCommand: func(args string) (string, tea.Cmd) {
		got = args
		return "Plan mode on.", nil
	}})
	notice, _, err := c.handlePlanCommand(context.Background(), "  add plan mode  ")
	if err != nil {
		t.Fatalf("handlePlanCommand err = %v", err)
	}
	if got != "  add plan mode  " {
		t.Errorf("args = %q, want the raw argument text", got)
	}
	if notice != "Plan mode on." {
		t.Errorf("notice = %q, want the app's reply", notice)
	}
}

func TestPlanCommandWithoutTheApp(t *testing.T) {
	c := NewSlashCommandController(SlashCommandEnv{})
	if notice, _, err := c.handlePlanCommand(context.Background(), ""); err != nil || notice == "" {
		t.Fatalf("notice = %q err = %v, want a graceful message", notice, err)
	}
}
