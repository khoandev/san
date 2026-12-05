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

func focusSkillCommands(t *testing.T, p *appearancePanel) {
	t.Helper()
	for i, opt := range p.options {
		if opt.kind == kindSkillCommands {
			p.cursor = i
			return
		}
	}
	t.Fatal("appearance panel has no Skill commands row")
}

// Skill commands are opt-in and use the compact Off / On control.
func TestAppearanceSkillCommandsDefaultOffAndEnable(t *testing.T) {
	home := tempHome(t)

	p := newAppearancePanel(nil)
	p.Enter()
	focusSkillCommands(t, p)
	if p.options[p.cursor].barOn || p.Dirty() {
		t.Fatal("skill commands should default off and start clean")
	}
	row := ansi.Strip(p.Render(80, 24))
	if !strings.Contains(row, "COMMANDS") || !strings.Contains(row, "Skill commands") {
		t.Fatalf("appearance should show the skill-command row:\n%s", row)
	}
	if hint := ansi.Strip(p.HintLine()); !strings.Contains(hint, "off/on") {
		t.Fatalf("compact toggle must advertise its Off/On keys, got %q", hint)
	}

	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyRight}) // preview On
	if !p.Dirty() {
		t.Fatal("moving to On must mark the row dirty")
	}
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.saveErr != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.saveErr)
	}
	if msg, ok := cmd().(SkillCommandsSavedMsg); !ok || !msg.On {
		t.Fatalf("got %#v, want SkillCommandsSavedMsg{On:true}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		SkillCommands *bool `json:"skillCommands"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.SkillCommands == nil || !*data.SkillCommands {
		t.Fatalf("persisted skillCommands = %v, want explicit true", data.SkillCommands)
	}
}

// An explicit on opens the row On and turning it off writes false.
func TestAppearanceSkillCommandsOffPersistsExplicitFalse(t *testing.T) {
	home := tempHome(t)
	on := true

	p := newAppearancePanel(setting.New(&setting.Data{SkillCommands: &on}))
	p.Enter()
	focusSkillCommands(t, p)
	if !p.options[p.cursor].barOn || p.Dirty() {
		t.Fatal("skill commands should open on the persisted On")
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyLeft}) // preview Off
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.saveErr != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.saveErr)
	}
	if msg, ok := cmd().(SkillCommandsSavedMsg); !ok || msg.On {
		t.Fatalf("got %#v, want SkillCommandsSavedMsg{On:false}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		SkillCommands *bool `json:"skillCommands"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.SkillCommands == nil || *data.SkillCommands {
		t.Fatalf("persisted skillCommands = %v, want explicit false", data.SkillCommands)
	}
}
