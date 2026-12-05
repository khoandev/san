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

// RTK is opt-in and uses the compact Off / On toggle, like the status bars.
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
