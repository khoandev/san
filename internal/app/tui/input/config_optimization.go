// /settings Optimization panel: the TOKEN section holds token-saving switches.
//
//   - RTK — off / on, a compact toggle like the status-bar rows. Unset follows
//     the binary: On when rtk is on PATH, Off otherwise. On asks rtk to rewrite
//     supported commands (for example `git status` becomes `rtk git status`) so
//     their output reaches the model compressed.
//
// Turning it on first checks that rtk is on PATH. A missing binary keeps the
// choice off and reports it inline, because a saved "on" that silently did
// nothing would be worse than refusing the toggle. The preference persists to
// the user settings file and applies to the next shell command; no restart.
//
// Future token optimizations add rows to optimizationOptions in the same
// section; navigation and persistence stay the same.
package input

import (
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/app/tui/widgets"
	"github.com/genai-io/san/internal/setting"
)

// RTKSavedMsg is emitted after the optimization panel persists the token
// switch so the app can refresh its settings handle and confirm.
type RTKSavedMsg struct {
	On bool
}

// MacroSavedMsg is emitted after the shell batching switch is persisted.
type MacroSavedMsg struct {
	On bool
}

// ContextPruningSavedMsg is emitted after the context-pruning switch is
// persisted.
type ContextPruningSavedMsg struct {
	On bool
}

// AutoLearnSavedMsg is emitted after the lesson-capture switch is persisted.
type AutoLearnSavedMsg struct {
	On bool
}

// PlanSavedMsg is emitted after a plan-mode switch is persisted.
type PlanSavedMsg struct {
	Kind string
	On   bool
}

type optimizationKind int

const (
	optimizationRTK optimizationKind = iota
	optimizationMacro
	optimizationContextPruning
	optimizationAutoLearn
	optimizationPlanEnabled
	optimizationPlanStartup
	optimizationPlanAutosave
)

// optimizationOption is one boolean preference row. on is the working preview;
// Enter applies only the focused row.
type optimizationOption struct {
	section string
	label   string
	desc    string
	kind    optimizationKind
	saved   bool // the value on disk
	on      bool // the working preview
}

// optimizationOptions is the full row list. More token switches append here,
// under TOKEN or a new section heading.
func optimizationOptions() []optimizationOption {
	return []optimizationOption{
		{section: "TOKEN", label: "RTK", kind: optimizationRTK, desc: "Compress supported shell output through rtk"},
		{section: "TOKEN", label: "Macro", kind: optimizationMacro, desc: "Batch known shell commands in one call"},
		{section: "TOKEN", label: "Context", kind: optimizationContextPruning, desc: "Drop duplicate and failed tool output near the context limit"},
		{section: "LEARNING", label: "Auto Learn", kind: optimizationAutoLearn, desc: "Save one durable lesson from each Auto Skill review"},
		{section: "PLAN", label: "Plan mode", kind: optimizationPlanEnabled, desc: "Read-only research ending with a reviewed plan file"},
		{section: "PLAN", label: "Start in plan", kind: optimizationPlanStartup, desc: "Enter plan mode when a new session starts"},
		{section: "PLAN", label: "Autosave plans", kind: optimizationPlanAutosave, desc: "Copy an approved plan to a durable file"},
	}
}

type optimizationPanel struct {
	settings *setting.Settings

	options []optimizationOption
	cursor  int

	// err holds a failed availability check or persist so Render can surface it.
	err error
}

func newOptimizationPanel(settings *setting.Settings) *optimizationPanel {
	return &optimizationPanel{settings: settings}
}

func (p *optimizationPanel) Title() string { return "optimization" }

func (p *optimizationPanel) Enter() {
	p.options = optimizationOptions()
	for i := range p.options {
		switch p.options[i].kind {
		case optimizationRTK:
			p.options[i].saved = p.settings != nil && p.settings.RTK()
		case optimizationMacro:
			p.options[i].saved = p.settings == nil || p.settings.MacroCommands()
		case optimizationContextPruning:
			p.options[i].saved = p.settings == nil || p.settings.ContextPruning()
		case optimizationAutoLearn:
			p.options[i].saved = p.settings == nil || p.settings.AutoLearn()
		case optimizationPlanEnabled:
			p.options[i].saved = p.settings == nil || p.settings.PlanEnabled()
		case optimizationPlanStartup:
			p.options[i].saved = p.settings != nil && p.settings.PlanDefaultOnStartup()
		case optimizationPlanAutosave:
			p.options[i].saved = p.settings != nil && p.settings.PlanAutosave()
		}
	}
	p.resetPreviews()
	p.cursor = 0
	p.err = nil
}

// resetPreviews restores every row to the persisted value, discarding an
// un-applied preview when the cursor leaves it.
func (p *optimizationPanel) resetPreviews() {
	for i := range p.options {
		p.options[i].on = p.options[i].saved
	}
}

func (p *optimizationPanel) Dirty() bool {
	return p.options[p.cursor].on != p.options[p.cursor].saved
}

func (p *optimizationPanel) HandleKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "up", "k":
		if p.cursor > 0 {
			p.resetPreviews()
			p.cursor--
		}
		p.err = nil
	case "down", "j":
		if p.cursor < len(p.options)-1 {
			p.resetPreviews()
			p.cursor++
		}
		p.err = nil
	case "left", "h":
		p.options[p.cursor].on = false
		p.err = nil
	case "right", "l":
		p.options[p.cursor].on = true
		p.err = nil
	case "enter", " ":
		return p.apply(p.options[p.cursor])
	}
	return nil, false
}

func (p *optimizationPanel) apply(opt optimizationOption) (tea.Cmd, bool) {
	switch opt.kind {
	case optimizationRTK:
		if opt.on && !setting.RTKInstalled() {
			p.err = errors.New("rtk is not installed — install it first (https://github.com/rtk-ai/rtk)")
			return nil, false
		}
		if err := setting.SaveRTK(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return RTKSavedMsg{On: opt.on} }, true
	case optimizationMacro:
		if err := setting.SaveMacroCommands(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return MacroSavedMsg{On: opt.on} }, true
	case optimizationContextPruning:
		if err := setting.SaveContextPruning(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return ContextPruningSavedMsg{On: opt.on} }, true
	case optimizationAutoLearn:
		if err := setting.SaveAutoLearn(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return AutoLearnSavedMsg{On: opt.on} }, true
	case optimizationPlanEnabled:
		if err := setting.SavePlanEnabled(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return PlanSavedMsg{Kind: "plan mode", On: opt.on} }, true
	case optimizationPlanStartup:
		if err := setting.SavePlanDefaultOnStartup(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return PlanSavedMsg{Kind: "Start in plan", On: opt.on} }, true
	case optimizationPlanAutosave:
		if err := setting.SavePlanAutosave(opt.on); err != nil {
			p.err = fmt.Errorf("couldn't save: %w", err)
			return nil, false
		}
		p.options[p.cursor].saved = opt.on
		return func() tea.Msg { return PlanSavedMsg{Kind: "plan autosave", On: opt.on} }, true
	}
	return nil, false
}

func (p *optimizationPanel) HintLine() string {
	return keycap("↑↓") + " move  " + keycap("←→") + " off/on  " + keycap("enter") + " apply"
}

func (p *optimizationPanel) Render(width, _ int) string {
	var b strings.Builder
	previous := ""
	for i, opt := range p.options {
		if opt.section != previous {
			if previous != "" {
				b.WriteString("\n")
			}
			b.WriteString(renderAppearanceSection(opt.section, width))
			b.WriteString("\n")
			previous = opt.section
		}
		b.WriteString(renderToggleRow(opt.label, opt.desc, opt.on, i == p.cursor, width))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	switch p.options[p.cursor].kind {
	case optimizationMacro:
		b.WriteString(appearanceDescStyle.Render("Batching applies to the next shell call. Model restart updates the tool schema."))
	case optimizationContextPruning:
		b.WriteString(appearanceDescStyle.Render("Runs only near the context limit and spaces passes, so cached input is rarely rewritten."))
	case optimizationAutoLearn:
		b.WriteString(appearanceDescStyle.Render("Lessons go to project memory during an Auto Skill review; skill changes still apply when off."))
	case optimizationPlanEnabled:
		b.WriteString(appearanceDescStyle.Render("Off removes the plan contract, review, and SubmitPlan; read-only remains a plain permission mode."))
	case optimizationPlanStartup:
		b.WriteString(appearanceDescStyle.Render("Applies to the next new session; --plan still overrides it."))
	case optimizationPlanAutosave:
		b.WriteString(appearanceDescStyle.Render("Writes approved plans to .san/plans, or planAutosaveDir when set."))
	default:
		b.WriteString(appearanceDescStyle.Render("RTK (Rust Token Killer) must be on PATH. Applies to the next shell command."))
	}
	b.WriteString("\n")
	if p.err != nil {
		b.WriteString("\n")
		b.WriteString(appearanceErrorStyle.Render(widgets.ReplaceIcons("⚠ ") + p.err.Error()))
		b.WriteString("\n")
	}
	return b.String()
}
