// Model picker shared by the /autopilot judge setting and the /tiny auxiliary
// model setting: provider, then one of its cached models, then (for a model
// that reasons) its thinking rung. The pick is a "vendor/model" ref so it stays
// pinned to its provider when the session model changes.
package input

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/app/tui/widgets"
	"github.com/genai-io/san/internal/llm"
)

// mpListRows caps how many model rows the picker shows at once.
const mpListRows = 12

// sessionModelLabel names the unset choice: the auxiliary call follows the
// session model.
const sessionModelLabel = "session model"

// defaultEffortLabel names the unset rung: the model's own default thinking.
const defaultEffortLabel = "default"

// ModelPicker is the provider → model → thinking-rung picker.
type ModelPicker struct {
	effortSource func(ref string) []string // injected; a ref's reasoning rungs

	models      []string // refs loaded on Begin
	ref         string   // saved "vendor/model" ref; "" = session model
	effort      string   // saved rung; "" = model default
	pickVendor  string   // chosen provider; "" = provider list
	pickModel   string   // chosen "vendor/model"; set = rung list
	efforts     []string // pickModel's reasoning rungs
	modelFilter string   // typed filter over pickVendor's models
	modelCursor int      // selection in Choices
}

// SetEffortSource wires the lookup for a ref's reasoning rungs.
func (p *ModelPicker) SetEffortSource(fn func(ref string) []string) { p.effortSource = fn }

// Begin starts a pick at the provider list, seeded with the models to offer and
// the saved ref and rung.
func (p *ModelPicker) Begin(models []string, ref, effort string) {
	p.models, p.ref, p.effort = models, ref, effort
	p.pickVendor, p.pickModel, p.efforts = "", "", nil
	p.modelFilter = ""
	p.modelCursor = 0
	if vendor, _, ok := llm.ParseVendorModel(ref); ok {
		p.modelCursor = max(slices.Index(p.Choices(), string(vendor)), 0)
	}
}

// Choices lists the current stage's rows: the session model plus each
// provider; then a provider's models matching the filter; then, for a model
// that reasons, its thinking rungs.
func (p *ModelPicker) Choices() []string {
	switch {
	case p.pickModel != "":
		return append([]string{defaultEffortLabel}, p.efforts...)
	case p.pickVendor != "":
		var out []string
		q := strings.ToLower(p.modelFilter)
		for _, ref := range p.models {
			vendor, id, _ := llm.ParseVendorModel(ref)
			if string(vendor) == p.pickVendor && strings.Contains(strings.ToLower(id), q) {
				out = append(out, id)
			}
		}
		return out
	default:
		out := []string{sessionModelLabel}
		for _, ref := range p.models {
			if vendor, _, ok := llm.ParseVendorModel(ref); ok && !slices.Contains(out, string(vendor)) {
				out = append(out, string(vendor))
			}
		}
		return out
	}
}

// HandleKey works the picker. done reports a final choice (read it with Ref) or
// a cancel; canceled distinguishes the two.
func (p *ModelPicker) HandleKey(msg tea.KeyMsg) (done, canceled bool) {
	choices := p.Choices()
	switch msg.String() {
	case "esc":
		switch {
		case p.pickModel != "":
			p.pickModel, p.efforts, p.modelCursor = "", nil, 0
		case p.pickVendor != "":
			p.pickVendor, p.modelFilter, p.modelCursor = "", "", 0
		default:
			return true, true
		}
	case "up":
		p.modelCursor = max(p.modelCursor-1, 0)
	case "down":
		p.modelCursor = min(p.modelCursor+1, max(len(choices)-1, 0))
	case "enter", "space":
		if len(choices) == 0 {
			return false, false
		}
		pick := choices[min(p.modelCursor, len(choices)-1)]
		switch {
		case p.pickModel != "":
			p.setModel(p.pickModel, pick)
			return true, false
		case p.pickVendor != "":
			ref := p.pickVendor + "/" + pick
			if p.effortSource != nil {
				p.efforts = p.effortSource(ref)
			}
			if len(p.efforts) == 0 {
				p.setModel(ref, "")
				return true, false
			}
			p.pickModel, p.modelCursor = ref, 0
			if ref == p.ref {
				p.modelCursor = max(slices.Index(p.Choices(), p.effort), 0)
			}
			return false, false
		case pick == sessionModelLabel:
			p.setModel("", "")
			return true, false
		default:
			p.pickVendor, p.modelFilter, p.modelCursor = pick, "", 0
			return false, false
		}
	case "backspace":
		if r := []rune(p.modelFilter); p.Filtering() && len(r) > 0 {
			p.modelFilter = string(r[:len(r)-1])
			p.modelCursor = 0
		}
	default:
		if t := msg.Key().Text; p.Filtering() && t != "" {
			p.modelFilter += t
			p.modelCursor = 0
		}
	}
	return false, false
}

// Filtering reports the model stage, where typed text narrows the list.
func (p *ModelPicker) Filtering() bool { return p.pickVendor != "" && p.pickModel == "" }

// AtRoot reports the provider list, where esc leaves the picker instead of
// stepping back a stage.
func (p *ModelPicker) AtRoot() bool { return p.pickVendor == "" && p.pickModel == "" }

// setModel stores the pick. The rung label "default" stores nothing so the
// model's own default applies.
func (p *ModelPicker) setModel(ref, effort string) {
	if effort == defaultEffortLabel {
		effort = ""
	}
	p.ref, p.effort = ref, effort
}

// Ref returns the saved choice.
func (p *ModelPicker) Ref() (ref, effort string) { return p.ref, p.effort }

// Render draws the current stage.
func (p *ModelPicker) Render() string {
	var b strings.Builder
	switch {
	case p.pickModel != "":
		b.WriteString(apDescStyle.Render("How hard it thinks before each call. Lower is faster and cheaper."))
	case p.pickVendor != "":
		b.WriteString(apLabelStyle.Render("Filter") + "  " + apValueStyle.Render(p.modelFilter) + apCursorStyle.Render("_"))
	default:
		b.WriteString(apDescStyle.Render("Pick a connected provider, or keep the session model. A cheap, fast model is usually enough."))
	}
	b.WriteString("\n\n")

	choices := p.Choices()
	current := p.currentChoice()
	start := max(min(p.modelCursor-mpListRows/2, len(choices)-mpListRows), 0)
	end := min(start+mpListRows, len(choices))
	for i := start; i < end; i++ {
		text := choices[i]
		if text == current {
			text += widgets.ReplaceIcons("  ✓")
		}
		mark, label := "  ", apLabelStyle.Render(text)
		if i == p.modelCursor {
			mark, label = widgets.Cursor(true), apBreadcrumbSubStyle.Render(text)
		}
		b.WriteString(mark + label + "\n")
	}
	if len(p.models) == 0 {
		b.WriteString("\n" + apSummaryStyle.Render("No cached models — open /model once to load a provider's list."))
	}
	return b.String()
}

// currentChoice names the saved setting as it appears in the current stage, so
// the list can tick it.
func (p *ModelPicker) currentChoice() string {
	v, id, _ := llm.ParseVendorModel(p.ref)
	vendor := string(v)
	switch {
	case p.pickModel != "":
		if p.pickModel != p.ref {
			return ""
		}
		if p.effort == "" {
			return defaultEffortLabel
		}
		return p.effort
	case p.pickVendor != "":
		if vendor != p.pickVendor {
			return ""
		}
		return id
	case p.ref == "":
		return sessionModelLabel
	default:
		return vendor
	}
}

// Hint is the key line for the current stage.
func (p *ModelPicker) Hint() string {
	if p.Filtering() {
		return widgets.HintLine(keycap(widgets.ReplaceIcons("↑↓"))+" navigate", "type to filter", keycap("enter")+" pick", keycap("esc")+" back")
	}
	return widgets.HintLine(keycap(widgets.ReplaceIcons("↑↓"))+" navigate", keycap("enter")+" pick", keycap("esc")+" back")
}

// Crumb names the current stage for the header.
func (p *ModelPicker) Crumb() string {
	switch {
	case p.pickModel != "":
		return widgets.ReplaceIcons("Model › ") + p.pickModel + widgets.ReplaceIcons(" › Thinking")
	case p.pickVendor != "":
		return widgets.ReplaceIcons("Model › ") + p.pickVendor
	default:
		return "Model"
	}
}
