// Model sub-view for the /autopilot panel: delegates to the shared ModelPicker
// (model_picker.go), which picks the provider, model and thinking rung.
package input

import (
	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/setting"
)

// SetModelSource wires the getter for selectable "vendor/model" refs.
func (p *AutopilotSelector) SetModelSource(fn func() []string) { p.modelSource = fn }

// SetEffortSource wires the lookup for a ref's reasoning rungs.
func (p *AutopilotSelector) SetEffortSource(fn func(ref string) []string) {
	p.model.SetEffortSource(fn)
}

func (p *AutopilotSelector) beginModelPick() {
	p.models = nil
	if p.modelSource != nil {
		p.models = p.modelSource()
	}
	p.model.Begin(p.models, p.snap.Model, p.snap.ThinkingEffort)
	p.view = apModel
}

func (p *AutopilotSelector) handleModelKey(msg tea.KeyMsg) tea.Cmd {
	done, canceled := p.model.HandleKey(msg)
	if !done {
		return nil
	}
	if !canceled {
		p.snap.Model, p.snap.ThinkingEffort = p.model.Ref()
	}
	p.view = apMenu
	return nil
}

func (p *AutopilotSelector) renderModel() string { return p.model.Render() }

func (p *AutopilotSelector) modelHint() string { return p.model.Hint() }

func (p *AutopilotSelector) modelCrumb() string { return p.model.Crumb() }

// modelValue is the Model row's value: the pinned ref and its thinking rung.
func modelValue(s setting.AutoPilotSettings) string {
	if s.Model == "" {
		return "same as session"
	}
	if s.ThinkingEffort == "" {
		return s.Model
	}
	return s.Model + " · " + s.ThinkingEffort
}
