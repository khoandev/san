// /settings Models panel: one row per model choice, showing the model in use.
// The row opens the same provider → model → thinking-rung picker as /tiny.
//
// Adding another model setting means one entry in modelRows: the row list,
// navigation, picker and save path stay shared.
package input

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/app/tui/widgets"
	"github.com/genai-io/san/internal/setting"
)

// modelRow is one model-choice row: what it is for, the choice in use, and how
// to save a new one.
type modelRow struct {
	section string
	label   string
	desc    string

	ref    string // saved "vendor/model" ref; "" = session model
	effort string // saved reasoning rung; "" = model default

	save    func(ref, effort string) error
	message func(ref, effort string) tea.Msg
}

// modelRows lists the model choices the Models tab edits, in order. More model
// settings append here.
func modelRows(settings *setting.Settings) []modelRow {
	var tiny setting.TinyModelSettings
	if settings != nil {
		tiny = settings.TinyModel()
	}
	return []modelRow{{
		section: "AUXILIARY",
		label:   "Tiny model",
		desc:    "Memory recall, memory update and the input suggestion",
		ref:     tiny.Model,
		effort:  tiny.ThinkingEffort,
		save: func(ref, effort string) error {
			return setting.UpdateTinyModelAt(setting.TinyModelSettings{Model: ref, ThinkingEffort: effort}, setting.ScopeUser)
		},
		message: func(ref, effort string) tea.Msg {
			return TinyModelSavedMsg{Config: setting.TinyModelSettings{Model: ref, ThinkingEffort: effort}}
		},
	}}
}

type modelsPanel struct {
	settings *setting.Settings

	modelSource func() []string

	rows    []modelRow
	cursor  int
	picking bool // a row's picker is open
	picker  ModelPicker
	err     error
}

func newModelsPanel(settings *setting.Settings) *modelsPanel {
	return &modelsPanel{settings: settings}
}

func (p *modelsPanel) Title() string { return "models" }

// SetSources wires the selectable "vendor/model" refs and their reasoning rungs.
func (p *modelsPanel) SetSources(models func() []string, efforts func(ref string) []string) {
	p.modelSource = models
	p.picker.SetEffortSource(efforts)
}

func (p *modelsPanel) Enter() {
	p.rows = modelRows(p.settings)
	p.cursor = 0
	p.picking = false
	p.err = nil
}

func (p *modelsPanel) Dirty() bool { return false }

// Modal holds the popup's esc and ←→ keys while a pick is under way, so esc
// steps back a stage instead of closing the popup.
func (p *modelsPanel) Modal() bool { return p.picking }

func (p *modelsPanel) Breadcrumb() string {
	if !p.picking {
		return ""
	}
	return p.rows[p.cursor].label
}

func (p *modelsPanel) HandleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if p.picking {
		return p.handlePick(msg)
	}
	switch msg.String() {
	case "up", "k":
		p.cursor = max(p.cursor-1, 0)
		p.err = nil
	case "down", "j":
		p.cursor = min(p.cursor+1, len(p.rows)-1)
		p.err = nil
	case "enter", " ":
		p.open()
	}
	return nil, false
}

func (p *modelsPanel) open() {
	row := p.rows[p.cursor]
	var models []string
	if p.modelSource != nil {
		models = p.modelSource()
	}
	p.picker.Begin(models, row.ref, row.effort)
	p.picking = true
	p.err = nil
}

func (p *modelsPanel) handlePick(msg tea.KeyMsg) (tea.Cmd, bool) {
	done, canceled := p.picker.HandleKey(msg)
	if !done {
		return nil, false
	}
	p.picking = false
	if canceled {
		return nil, false
	}
	row := &p.rows[p.cursor]
	ref, effort := p.picker.Ref()
	if err := row.save(ref, effort); err != nil {
		p.err = err
		return nil, false
	}
	row.ref, row.effort = ref, effort
	p.err = nil
	return func() tea.Msg { return row.message(ref, effort) }, false
}

func (p *modelsPanel) HintLine() string {
	if p.picking {
		return p.picker.Hint()
	}
	return keycap(widgets.ReplaceIcons("↑↓")) + " move  " + keycap("enter") + " pick"
}

func (p *modelsPanel) Render(width, _ int) string {
	var b strings.Builder
	if p.picking {
		b.WriteString(p.picker.Render())
		return b.String()
	}
	previous := ""
	for i, row := range p.rows {
		if row.section != previous {
			if previous != "" {
				b.WriteString("\n")
			}
			b.WriteString(renderAppearanceSection(row.section, width))
			b.WriteString("\n")
			previous = row.section
		}
		b.WriteString(renderModelRow(row, i == p.cursor, width))
		b.WriteString("\n")
	}
	if p.err != nil {
		b.WriteString("\n")
		b.WriteString(appearanceErrorStyle.Render(widgets.ReplaceIcons("⚠ couldn't save: ") + p.err.Error()))
		b.WriteString("\n")
	}
	return b.String()
}

// renderModelRow draws a model choice: the row's label, the model in use, then
// what the choice is for.
func renderModelRow(row modelRow, hovered bool, width int) string {
	head, _ := rowHead(row.label, hovered)
	value := modelChoiceLabel(row.ref, row.effort)
	if width > 0 {
		value = ansi.Truncate(value, max(width/2, 16), "…")
	}
	return withDesc(head+appearanceCursorStyle.Render(value), row.desc, width)
}

// modelChoiceLabel names a saved choice: the ref, its rung when one is pinned,
// or the session model when nothing is saved.
func modelChoiceLabel(ref, effort string) string {
	switch {
	case ref == "":
		return sessionModelLabel
	case effort != "":
		return ref + " · " + effort
	default:
		return ref
	}
}
