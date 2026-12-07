package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/setting"
)

func newTinyPanel() TinyModelSelector {
	p := NewTinyModelSelector()
	p.SetModelSource(func() []string {
		return []string{"anthropic/claude-haiku-4-5", "openai/gpt-5-mini", "openai/gpt-5-nano"}
	})
	p.SetEffortSource(func(ref string) []string {
		if ref == "openai/gpt-5-mini" {
			return []string{"low", "medium", "high"}
		}
		return nil
	})
	p.SetConfigSource(func() setting.TinyModelSettings { return setting.TinyModelSettings{} })
	return p
}

func TestTinyPickerEmitsSavedConfig(t *testing.T) {
	p := newTinyPanel()
	p.Enter(120, 40)
	if !p.IsActive() {
		t.Fatal("tiny picker did not open")
	}

	// Rows: session model, anthropic, openai → openai, filter "mini", then a rung.
	pressTiny(&p, keyDown, keyDown, keyEnter)
	if p.model.pickVendor != "openai" {
		t.Fatalf("pickVendor = %q, want openai", p.model.pickVendor)
	}
	typeTiny(&p, "mini")
	pressTiny(&p, keyEnter)
	pressTiny(&p, keyDown) // default → low
	cmd := p.HandleKeypress(keyEnter)
	if cmd == nil {
		t.Fatal("choosing a rung should emit a save")
	}
	msg, ok := cmd().(TinyModelSavedMsg)
	if !ok {
		t.Fatalf("cmd emitted %#v, want TinyModelSavedMsg", cmd())
	}
	if msg.Config.Model != "openai/gpt-5-mini" || msg.Config.ThinkingEffort != "low" {
		t.Fatalf("config = %+v, want openai/gpt-5-mini low", msg.Config)
	}
	if p.IsActive() {
		t.Fatal("tiny picker should close after a save")
	}
}

func TestTinyPickerEscClosesWithoutSaving(t *testing.T) {
	p := newTinyPanel()
	p.Enter(120, 40)
	if cmd := p.HandleKeypress(keyEsc); cmd != nil || p.IsActive() {
		t.Fatal("esc should close the tiny picker without a save")
	}
}

func TestTinyPickerReopensAtSavedChoice(t *testing.T) {
	p := newTinyPanel()
	p.SetConfigSource(func() setting.TinyModelSettings {
		return setting.TinyModelSettings{Model: "openai/gpt-5-mini", ThinkingEffort: "high"}
	})
	p.Enter(120, 40)
	if p.model.ref != "openai/gpt-5-mini" || p.model.effort != "high" {
		t.Fatalf("picker seeded with %q/%q, want the saved choice", p.model.ref, p.model.effort)
	}
	if got := p.model.Choices()[p.model.modelCursor]; got != "openai" {
		t.Fatalf("cursor sits on %q, want the saved provider", got)
	}
}

func pressTiny(p *TinyModelSelector, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		p.HandleKeypress(k)
	}
}

func typeTiny(p *TinyModelSelector, s string) {
	for _, r := range s {
		p.HandleKeypress(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}
