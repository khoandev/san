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

// With no settings handle the panel cannot probe PATH, so RTK starts Off.
func TestOptimizationPanelDefaultsOff(t *testing.T) {
	p := newOptimizationPanel(nil)
	p.Enter()
	if p.options[p.cursor].on || p.Dirty() {
		t.Fatal("RTK should default off and start clean")
	}
	row := ansi.Strip(p.Render(80, 24))
	if !strings.Contains(row, "TOKEN") || !strings.Contains(row, "RTK") {
		t.Fatalf("panel should show the TOKEN section and RTK row:\n%s", row)
	}
	if off, on := strings.Index(row, "Off"), strings.Index(row, "On"); off < 0 || on <= off {
		t.Fatalf("RTK should be a compact Off / On toggle:\n%s", row)
	}
	if hint := ansi.Strip(p.HintLine()); !strings.Contains(hint, "←/→") {
		t.Fatalf("compact toggle must advertise its Off/On keys, got %q", hint)
	}
}

// Unset RTK follows the binary; an explicit choice still wins.
func TestOptimizationPanelRTKFollowsBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	p := newOptimizationPanel(setting.New(&setting.Data{}))
	p.Enter()
	if p.options[0].on || p.Dirty() {
		t.Fatal("missing rtk must open Off")
	}

	fakeRTK(t)
	p = newOptimizationPanel(setting.New(&setting.Data{}))
	p.Enter()
	if !p.options[0].on || p.Dirty() {
		t.Fatal("installed rtk must open On")
	}

	off := false
	p = newOptimizationPanel(setting.New(&setting.Data{RTK: &off}))
	p.Enter()
	if p.options[0].on {
		t.Fatal("explicit off must open Off")
	}
}

// Enabling without the binary must keep the setting off and say why.
func TestOptimizationPanelMissingRTKKeepsOff(t *testing.T) {
	home := tempHome(t)
	t.Setenv("PATH", t.TempDir())

	p := newOptimizationPanel(nil)
	p.Enter()
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyRight}) // preview On
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if done || cmd != nil {
		t.Fatalf("missing rtk must keep the popup open and emit nothing, done=%v cmd=%#v", done, cmd)
	}
	if p.err == nil || p.options[p.cursor].saved || !p.Dirty() {
		t.Fatalf("missing rtk must report an error and keep off, err=%v saved=%v", p.err, p.options[p.cursor].saved)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "san", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("missing rtk must not write settings, stat err=%v", err)
	}
}

// With rtk on PATH, enabling persists an explicit true and confirms.
func TestOptimizationPanelEnablePersistsTrue(t *testing.T) {
	home := tempHome(t)
	fakeRTK(t)

	p := newOptimizationPanel(nil)
	p.Enter()
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyRight}) // preview On
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.err != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.err)
	}
	msg, ok := cmd().(RTKSavedMsg)
	if !ok || !msg.On {
		t.Fatalf("got %#v, want RTKSavedMsg{On:true}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		RTK *bool `json:"rtk"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.RTK == nil || !*data.RTK {
		t.Fatalf("persisted rtk = %v, want explicit true", data.RTK)
	}
}

// Turning an already-on setting off writes an explicit false.
func TestOptimizationPanelOffPersistsFalse(t *testing.T) {
	home := tempHome(t)
	t.Setenv("PATH", t.TempDir()) // Off does not need the binary.
	on := true

	p := newOptimizationPanel(setting.New(&setting.Data{RTK: &on}))
	p.Enter()
	if !p.options[p.cursor].on || p.Dirty() {
		t.Fatal("panel should open clean with RTK On")
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyLeft}) // preview Off
	if !p.Dirty() || !p.options[p.cursor].saved {
		t.Fatal("preview must not mutate the persisted baseline")
	}
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.err != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.err)
	}
	if msg, ok := cmd().(RTKSavedMsg); !ok || msg.On {
		t.Fatalf("got %#v, want RTKSavedMsg{On:false}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		RTK *bool `json:"rtk"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.RTK == nil || *data.RTK {
		t.Fatalf("persisted rtk = %v, want explicit false", data.RTK)
	}
}

// The macro row sits directly below RTK and is on by default.
func TestOptimizationPanelMacroDefaultsOn(t *testing.T) {
	p := newOptimizationPanel(nil)
	p.Enter()
	if len(p.options) != 7 || p.options[1].label != "Macro" || !p.options[1].on {
		t.Fatalf("macro row = %+v, want a second row defaulting on", p.options)
	}
	if p.options[2].label != "Context" || !p.options[2].on {
		t.Fatalf("context row = %+v, want a third row defaulting on", p.options[2])
	}
	if p.options[3].label != "Auto Learn" || !p.options[3].on {
		t.Fatalf("lesson row = %+v, want a fourth row defaulting on", p.options[3])
	}
	if p.options[4].label != "Plan mode" || !p.options[4].on {
		t.Fatalf("plan row = %+v, want a fifth row defaulting on", p.options[4])
	}
	if p.options[5].label != "Start in plan" || p.options[5].on {
		t.Fatalf("start-in-plan row = %+v, want off by default", p.options[5])
	}
	if p.options[6].label != "Autosave plans" || p.options[6].on {
		t.Fatalf("autosave row = %+v, want off by default", p.options[6])
	}
	if p.cursor != 0 || p.Dirty() {
		t.Fatal("panel should open on RTK with no pending change")
	}
	row := ansi.Strip(p.Render(80, 24))
	if rtk, macro := strings.Index(row, "RTK"), strings.Index(row, "Macro"); macro < 0 || macro <= rtk {
		t.Fatalf("macro row must follow RTK:\n%s", row)
	}
	if macro, context := strings.Index(row, "Macro"), strings.Index(row, "Context"); context < 0 || context <= macro {
		t.Fatalf("context row must follow Macro:\n%s", row)
	}
}

// Turning batching off writes an explicit false and emits the macro message.
func TestOptimizationPanelMacroOffPersistsFalse(t *testing.T) {
	home := tempHome(t)

	p := newOptimizationPanel(nil)
	p.Enter()
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyDown}) // RTK -> Macro
	if !p.options[p.cursor].on || p.Dirty() {
		t.Fatal("macro should open clean and on")
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyLeft}) // preview Off
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.err != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.err)
	}
	if msg, ok := cmd().(MacroSavedMsg); !ok || msg.On {
		t.Fatalf("got %#v, want MacroSavedMsg{On:false}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Macro *bool `json:"macroCommands"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.Macro == nil || *data.Macro {
		t.Fatalf("persisted macroCommands = %v, want explicit false", data.Macro)
	}
}

// Turning lesson capture off writes an explicit false and emits its message.
func TestOptimizationPanelAutoLearnOffPersistsFalse(t *testing.T) {
	home := tempHome(t)

	p := newOptimizationPanel(nil)
	p.Enter()
	for range 3 {
		p.HandleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if p.options[p.cursor].label != "Auto Learn" || !p.options[p.cursor].on || p.Dirty() {
		t.Fatalf("auto learn should open clean and on: %+v", p.options[p.cursor])
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyLeft}) // preview Off
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || p.err != nil {
		t.Fatalf("save failed: done=%v err=%v", done, p.err)
	}
	if msg, ok := cmd().(AutoLearnSavedMsg); !ok || msg.On {
		t.Fatalf("got %#v, want AutoLearnSavedMsg{On:false}", cmd())
	}

	raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		AutoLearn *bool `json:"autoLearn"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if data.AutoLearn == nil || *data.AutoLearn {
		t.Fatalf("persisted autoLearn = %v, want explicit false", data.AutoLearn)
	}
}

// fakeRTK installs a minimal rtk executable for the availability check.
func fakeRTK(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rtk")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}
