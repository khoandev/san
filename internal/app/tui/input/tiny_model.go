// /tiny: pick the one connected model simple auxiliary calls run on — memory
// recall, memory update and the input suggestion. The overlay opens straight
// into the shared ModelPicker; esc leaves the saved choice untouched.
package input

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/app/tui/widgets"
	"github.com/genai-io/san/internal/setting"
)

// TinyModelSavedMsg is emitted when the picker chooses a model.
type TinyModelSavedMsg struct{ Config setting.TinyModelSettings }

// TinyModelSelector is the /tiny overlay.
type TinyModelSelector struct {
	modelSource  func() []string
	configSource func() setting.TinyModelSettings

	model  ModelPicker
	saved  setting.TinyModelSettings
	active bool
	width  int
	height int
}

// NewTinyModelSelector builds the overlay. Its sources are wired by the app.
func NewTinyModelSelector() TinyModelSelector { return TinyModelSelector{} }

// SetModelSource wires the getter for selectable "vendor/model" refs.
func (p *TinyModelSelector) SetModelSource(fn func() []string) { p.modelSource = fn }

// SetEffortSource wires the lookup for a ref's reasoning rungs.
func (p *TinyModelSelector) SetEffortSource(fn func(ref string) []string) {
	p.model.SetEffortSource(fn)
}

// SetConfigSource wires the getter for the saved tiny-model choice.
func (p *TinyModelSelector) SetConfigSource(fn func() setting.TinyModelSettings) { p.configSource = fn }

// Enter opens the picker at the saved choice.
func (p *TinyModelSelector) Enter(width, height int) {
	p.Resize(width, height)
	p.active = true
	cfg := setting.TinyModelSettings{}
	if p.configSource != nil {
		cfg = p.configSource()
	}
	var models []string
	if p.modelSource != nil {
		models = p.modelSource()
	}
	p.saved = cfg
	p.model.Begin(models, cfg.Model, cfg.ThinkingEffort)
}

// Resize refreshes the dimensions used by the frame.
func (p *TinyModelSelector) Resize(width, height int) {
	p.width, p.height = width, height
}

// IsActive implements overlayPanel.
func (p *TinyModelSelector) IsActive() bool { return p.active }

// HandleKeypress implements overlayPanel.
func (p *TinyModelSelector) HandleKeypress(msg tea.KeyMsg) tea.Cmd {
	if !p.active {
		return nil
	}
	done, canceled := p.model.HandleKey(msg)
	if !done {
		return nil
	}
	p.active = false
	if canceled {
		return nil
	}
	ref, effort := p.model.Ref()
	p.saved = setting.TinyModelSettings{Model: ref, ThinkingEffort: effort}
	return func() tea.Msg {
		return TinyModelSavedMsg{Config: p.saved}
	}
}

// Render implements overlayPanel.
func (p *TinyModelSelector) Render() string {
	if !p.active {
		return ""
	}
	return panelFrame(p.width, p.height, min(max(p.width-16, 1), 122), p.header(), p.model.Render(), p.model.Hint())
}

func (p *TinyModelSelector) header() string {
	left := apTitleGlyphStyle.Render(widgets.ReplaceIcons("✦ ")) + apTitleStyle.Render("Tiny Model")
	if crumb := strings.TrimPrefix(p.model.Crumb(), "Model"); crumb != "" {
		left += apBreadcrumbDimStyle.Render(widgets.ReplaceIcons("  ›  ")) + apBreadcrumbSubStyle.Render(strings.TrimPrefix(crumb, widgets.ReplaceIcons(" › ")))
		return left
	}
	// At the provider list, name the choice in effect instead of a stage.
	return left + apBreadcrumbDimStyle.Render(widgets.ReplaceIcons("  ·  ")) + apValueStyle.Render(modelChoiceLabel(p.saved.Model, p.saved.ThinkingEffort))
}
