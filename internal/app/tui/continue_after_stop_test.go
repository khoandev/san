package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/core"
)

// F5 is consumed even when there is nothing to resume, so it never leaks a
// function key into the composer.
func TestF5IsConsumedWithoutAFailedTurn(t *testing.T) {
	m := &model{}
	cmd, handled := m.routeKeypress(tea.KeyPressMsg{Code: tea.KeyF5})
	if !handled || cmd != nil {
		t.Fatalf("F5 handled=%v cmd=%v, want consumed with no command", handled, cmd)
	}
}

// A running or queued turn owns the next step; F5 must not add an exchange.
func TestContinueAfterStopWaitsForTheTurnToClear(t *testing.T) {
	m := &model{}
	m.continueReady = true
	m.conv.Stream.Active = true
	if cmd := m.continueAfterStop(); cmd != nil {
		t.Fatal("continue fired while a turn was still active")
	}

	m.conv.Stream.Active = false
	m.pendingMessages.Enqueue(pendingMessage{Message: core.UserMessage("queued", nil), FromUser: true})
	if cmd := m.continueAfterStop(); cmd != nil {
		t.Fatal("continue fired while input was still queued")
	}
}

func TestFooterOffersContinueAfterAFailedTurn(t *testing.T) {
	m := &model{}
	m.continueReady = true
	if got := ansi.Strip(m.renderFooterHint(40, "")); got != "[F5 continue]" {
		t.Fatalf("footer hint = %q, want [F5 continue]", got)
	}

	m.conv.Stream.Active = true
	if got := ansi.Strip(m.renderFooterHint(40, "")); got != "" {
		t.Fatalf("footer offered continue during a turn: %q", got)
	}
}

// Esc is a stop too: the interrupted turn keeps its conversation, so the same
// hint offers to resume it.
func TestCancelledTurnOffersContinue(t *testing.T) {
	m, _ := compactQueueModel(t)
	m.OnTurnEnd(core.Result{StopReason: core.StopCanceled})
	if !m.continueReady {
		t.Fatal("a cancelled turn did not offer continue")
	}
	if got := ansi.Strip(m.renderFooterHint(40, "")); got != "[F5 continue]" {
		t.Fatalf("footer hint = %q, want [F5 continue]", got)
	}
}

// The hint is a click target: a left click on its cells resumes, anything
// else is ignored.
func TestContinueHintIsClickable(t *testing.T) {
	content := "transcript\n\x1b[33m  [F5 continue]\x1b[0m"
	row, start, end, ok := continueHintRect(content)
	if !ok {
		t.Fatal("continue hint not found in the frame")
	}
	if row != 1 || start != 2 || end != 2+len(continueHintLabel) {
		t.Fatalf("hint rect = row %d [%d,%d), want row 1 [2,%d)", row, start, end, 2+len(continueHintLabel))
	}

	m := &model{}
	onMouse := m.continueHintMouse(row, start, end)
	cmd := onMouse(tea.MouseClickMsg(tea.Mouse{X: start, Y: row, Button: tea.MouseLeft}))
	if cmd == nil {
		t.Fatal("click on the hint produced no command")
	}
	if _, ok := cmd().(continueClickedMsg); !ok {
		t.Fatalf("click produced %T, want continueClickedMsg", cmd())
	}

	for _, off := range []tea.MouseMsg{
		tea.MouseClickMsg(tea.Mouse{X: start - 1, Y: row, Button: tea.MouseLeft}),
		tea.MouseClickMsg(tea.Mouse{X: start, Y: row + 1, Button: tea.MouseLeft}),
		tea.MouseClickMsg(tea.Mouse{X: start, Y: row, Button: tea.MouseRight}),
		tea.MouseReleaseMsg(tea.Mouse{X: start, Y: row, Button: tea.MouseLeft}),
	} {
		if got := onMouse(off); got != nil {
			t.Fatalf("off-target %s produced a command", off)
		}
	}
}
