package input

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/genai-io/san/internal/app/tui/widgets"
)

func isAppearanceBar(opt appearanceOption) bool {
	return opt.kind == kindContextBar || opt.kind == kindGitBar || opt.kind == kindOptimizationBar
}

// isAppearanceToggle covers every compact Off / On row, including preferences
// outside the status-bar group.
func isAppearanceToggle(opt appearanceOption) bool {
	return isAppearanceBar(opt) || opt.kind == kindNerdFont || opt.kind == kindSkillCommands
}

// resetBarChoices initializes the compact toggles from the saved preferences.
// Leaving a row discards its un-applied preview, just like leaving a radio
// choice: Enter always applies only the focused preference.
func (p *appearancePanel) resetBarChoices() {
	for i := range p.options {
		switch p.options[i].kind {
		case kindContextBar:
			p.options[i].barOn = p.barBaseline
		case kindGitBar:
			p.options[i].barOn = p.gitBarBaseline
		case kindOptimizationBar:
			p.options[i].barOn = p.optimizationBarBaseline
		case kindSkillCommands:
			p.options[i].barOn = p.skillCommandsBaseline
		case kindNerdFont:
			p.options[i].barOn = p.nerdFontBaseline
		case kindBashPreview:
			p.options[i].previewLines = p.bashPreviewBaseline
		case kindAgentPreview:
			p.options[i].previewLines = p.agentPreviewBaseline
		}
	}
}

// renderBarToggle shares a label column and compact Off / On cells between
// both preferences. Only the selected value has a background, not the row.
// Unfocused controls use a neutral fill; the focused value shares the popup's
// active-tab accent so color marks navigation, not every enabled preference.
func renderBarToggle(opt appearanceOption, hovered bool, width int) string {
	return renderToggleRow(opt.label, opt.desc, opt.barOn, hovered, width)
}

// renderToggleRow draws the compact Off / On control shared by every boolean
// preference row. Optimization rows reuse it so a new token option gets the
// same layout as the status-bar toggles.
func renderToggleRow(label, desc string, on, hovered bool, width int) string {
	head, selected := rowHead(label, hovered)
	offStyle, onStyle := appearanceToggleStyle, appearanceToggleStyle
	if on {
		onStyle = selected
	} else {
		offStyle = selected
	}
	return withDesc(head+offStyle.Render("Off")+" "+onStyle.Render("On"), desc, width)
}

// renderPreviewStepper draws the preview-lines row in the toggles' layout: the
// count in one cell between ‹ › arrows, "Off" for 0.
func renderPreviewStepper(opt appearanceOption, hovered bool, width int) string {
	head, selected := appearanceRowHead(opt, hovered)
	value := "Off"
	if opt.previewLines > 0 {
		value = strconv.Itoa(opt.previewLines)
	}
	arrow := appearanceDescStyle.Render
	return withDesc(head+arrow("‹ ")+selected.Render(value)+arrow(" ›"), opt.desc, width)
}

// appearanceRowHead is a control row's caret and padded label, plus the style
// of its selected value: the active-tab accent while the row has the cursor.
func appearanceRowHead(opt appearanceOption, hovered bool) (string, lipgloss.Style) {
	return rowHead(opt.label, hovered)
}

// rowHead is a control row's caret and padded label, plus the style of its
// selected value.
func rowHead(label string, hovered bool) (string, lipgloss.Style) {
	caret, rendered, selected := "  ", appearanceLabelStyle.Render(label), appearanceToggleSelectedStyle
	if hovered {
		caret, rendered, selected = widgets.Cursor(true), appearanceCursorStyle.Render(label), appearanceToggleFocusedStyle
	}
	return caret + rendered + strings.Repeat(" ", max(18-lipgloss.Width(label), 1)), selected
}

// withDesc appends the row's description when it fits.
func withDesc(row, desc string, width int) string {
	if remaining := width - lipgloss.Width(row) - 2; remaining >= 16 {
		row += "  " + appearanceDescStyle.Render(ansi.Truncate(desc, remaining, "…"))
	}
	return row
}

// Adaptive colors resolve at render time, so these shared styles still track
// live theme changes without rebuilding them for every toggle and frame.
var (
	appearanceToggleStyle         = lipgloss.NewStyle().Width(5).Align(lipgloss.Center).Foreground(widgets.CurrentTheme.TextDim)
	appearanceToggleSelectedStyle = appearanceToggleStyle.Background(widgets.CurrentTheme.Border).Foreground(widgets.CurrentTheme.Text).Bold(true)
	appearanceToggleFocusedStyle  = appearanceToggleSelectedStyle.Background(widgets.CurrentTheme.Focus).Foreground(widgets.CurrentTheme.Background)
)
