package input

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/setting"
)

func newTestModelsPanel(t *testing.T) *modelsPanel {
	t.Helper()
	p := newModelsPanel(setting.New(&setting.Data{}))
	p.SetSources(
		func() []string { return []string{"anthropic/alpha"} },
		func(string) []string { return []string{"low", "high"} },
	)
	p.Enter()
	return p
}

func pressKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

// The Models tab saves the same `tinyModel` block /tiny writes: provider, then
// model, then the thinking rung.
func TestModelsPanelSavesTinyModel(t *testing.T) {
	home := tempHome(t)
	p := newTestModelsPanel(t)

	if _, done := p.HandleKey(pressKey(tea.KeyEnter)); done {
		t.Fatal("opening the picker closed the panel")
	}
	if !p.Modal() {
		t.Fatal("the open picker should hold esc and ←→")
	}
	p.HandleKey(pressKey(tea.KeyDown)) // session model → provider
	p.HandleKey(pressKey(tea.KeyEnter))
	p.HandleKey(pressKey(tea.KeyEnter)) // provider → its model → rung list
	p.HandleKey(pressKey(tea.KeyDown))  // default → low
	cmd, done := p.HandleKey(pressKey(tea.KeyEnter))
	if done {
		t.Fatal("saving a pick should keep the panel open")
	}
	if cmd == nil {
		t.Fatal("saving a pick emitted nothing")
	}
	msg, ok := cmd().(TinyModelSavedMsg)
	if !ok {
		t.Fatalf("got %T, want TinyModelSavedMsg", cmd())
	}
	if msg.Config.Model != "anthropic/alpha" || msg.Config.ThinkingEffort != "low" {
		t.Fatalf("saved %+v, want anthropic/alpha at low", msg.Config)
	}
	if p.Modal() {
		t.Fatal("the panel did not return to the row list")
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		TinyModel struct {
			Model          string `json:"model"`
			ThinkingEffort string `json:"thinkingEffort"`
		} `json:"tinyModel"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("settings file not valid JSON: %v\n%s", err, raw)
	}
	if data.TinyModel.Model != "anthropic/alpha" || data.TinyModel.ThinkingEffort != "low" {
		t.Fatalf("persisted tinyModel = %+v, want anthropic/alpha at low\n%s", data.TinyModel, raw)
	}
}

// Esc steps back a picker stage instead of closing the popup; the row list
// leaves esc to the popup shell.
func TestModelsPanelEscStepsBackToRoot(t *testing.T) {
	p := newTestModelsPanel(t)
	if p.Modal() {
		t.Fatal("the row list should not hold esc")
	}
	p.HandleKey(pressKey(tea.KeyEnter))
	if !p.Modal() {
		t.Fatal("the open picker should hold esc")
	}
	p.HandleKey(pressKey(tea.KeyDown))
	p.HandleKey(pressKey(tea.KeyEnter))
	if _, done := p.HandleKey(pressKey(tea.KeyEscape)); done {
		t.Fatal("esc inside the picker closed the panel")
	}
	if !p.Modal() {
		t.Fatal("esc skipped past the provider list")
	}
	p.HandleKey(pressKey(tea.KeyEscape))
	if p.Modal() {
		t.Fatal("esc at the provider list did not close the picker")
	}
}

// The picker opens on the saved choice so a reopen shows what is in effect.
func TestModelsPanelOpensAtSavedChoice(t *testing.T) {
	p := newModelsPanel(setting.New(&setting.Data{TinyModel: setting.TinyModelSettings{Model: "anthropic/alpha"}}))
	p.SetSources(
		func() []string { return []string{"anthropic/alpha"} },
		func(string) []string { return []string{"low"} },
	)
	p.Enter()
	p.HandleKey(pressKey(tea.KeyEnter))

	if got := p.picker.Choices()[p.picker.modelCursor]; got != "anthropic" {
		t.Fatalf("cursor on %q, want the saved provider", got)
	}
	if ref, _ := p.picker.Ref(); ref != "anthropic/alpha" {
		t.Fatalf("picker ref = %q, want the saved ref", ref)
	}
}

// The row itself names the choice, so the tab reads without opening the picker.
func TestModelsPanelRowShowsChosenModel(t *testing.T) {
	p := newModelsPanel(setting.New(&setting.Data{TinyModel: setting.TinyModelSettings{Model: "anthropic/alpha", ThinkingEffort: "low"}}))
	p.SetSources(func() []string { return []string{"anthropic/alpha"} }, nil)
	p.Enter()
	if got := ansi.Strip(p.Render(120, 20)); !strings.Contains(got, "anthropic/alpha · low") {
		t.Fatalf("row does not name the chosen model:\n%s", got)
	}

	p = newTestModelsPanel(t)
	if got := ansi.Strip(p.Render(120, 20)); !strings.Contains(got, sessionModelLabel) {
		t.Fatalf("unset row does not fall back to the session model:\n%s", got)
	}
}

// A settings rebind rebuilds the panels; the wired model sources must survive it.
func TestSettingsPopupKeepsModelSourcesAcrossRebind(t *testing.T) {
	c := NewSettingsSelector(nil)
	c.SetModelSources(
		func() []string { return []string{"anthropic/alpha"} },
		func(string) []string { return []string{"low"} },
	)
	c.SetSettings(setting.New(&setting.Data{}))

	for _, p := range c.panels {
		panel, ok := p.(*modelsPanel)
		if !ok {
			continue
		}
		if panel.modelSource == nil {
			t.Fatal("rebind dropped the model sources")
		}
		return
	}
	t.Fatal("settings popup has no models panel")
}
