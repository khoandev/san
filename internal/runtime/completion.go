package runtime

import (
	"context"
	"errors"

	"github.com/genai-io/san/internal/hook"
)

// TurnCallbacks bridge normal completion to the host's state and input sources.
// Callbacks run synchronously on the host's event owner.
type TurnCallbacks struct {
	RecordState func() error
	NextInput   func() bool
	// Continue admits the host's own follow-up when no queued input is waiting:
	// a mode that forbids the turn from going idle (plan mode). Optional.
	Continue  func() bool
	AutoPilot func() bool
	Idle      func()
}

// EndTurn records state before admitting a successor. Cancellation and runtime
// failure have separate cleanup paths and must not call EndTurn.
//
// Queued user input outranks the host's own continuation, which outranks the
// copilot: a person who just typed has already chosen the next turn.
func EndTurn(c TurnCallbacks) error {
	if err := c.RecordState(); err != nil {
		return err
	}
	if c.NextInput() || continueTurn(c.Continue) || c.AutoPilot() {
		return nil
	}
	c.Idle()
	return nil
}

func continueTurn(fn func() bool) bool { return fn != nil && fn() }

// StopCheck snapshots the hook input on the event owner before asynchronous work.
type StopCheck struct {
	hooks *hook.Engine
	run   func(context.Context) hook.HookOutcome
}

func NewStopCheck(hooks *hook.Engine, lastAssistant string) StopCheck {
	check := StopCheck{hooks: hooks}
	if hooks != nil && hooks.HasHooks(hook.Stop) {
		check.run = hooks.Prepare(hook.Stop, hook.HookInput{LastAssistantMessage: lastAssistant, StopHookActive: hooks.StopHookActive()})
	}
	return check
}

type StopDecision struct {
	Blocked bool
	Reason  string
	Err     error
}

// Run leaves timeout, fail-open and audit policy with the hook engine.
func (c StopCheck) Run(ctx context.Context) StopDecision {
	if c.hooks == nil {
		return StopDecision{}
	}
	var outcome hook.HookOutcome
	if c.run != nil {
		outcome = c.run(ctx)
	}
	var recording *hook.RecordingError
	if errors.As(outcome.Error, &recording) {
		return StopDecision{Err: outcome.Error}
	}
	c.hooks.ExecuteAsync(hook.Notification, hook.HookInput{
		Message: "Claude is waiting for your input", NotificationType: "idle_prompt",
	})
	return StopDecision{Blocked: outcome.ShouldBlock, Reason: outcome.BlockReason}
}

// Finish records the post-hook state before either reporting completion or
// admitting a hook continuation. The host must reject stale decisions first.
func (d StopDecision) Finish(recordState func() error) (continuation string, err error) {
	if d.Err != nil {
		return "", d.Err
	}
	if err := recordState(); err != nil {
		return "", err
	}
	if d.Blocked {
		return "Stop hook blocked: " + d.Reason, nil
	}
	return "", nil
}
