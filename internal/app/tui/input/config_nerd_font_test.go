package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/setting"
)

func TestAppearanceNerdFontDefaultsOffAndSaves(t *testing.T) {
	tempHome(t)
	p := newAppearancePanel(nil)
	p.Enter()
	if p.nerdFontBaseline {
		t.Fatal("Nerd Font must default off")
	}
	row := -1
	for i, opt := range p.options {
		if opt.kind == kindNerdFont {
			row = i
		}
	}
	if row < 0 {
		t.Fatal("Appearance has no Nerd Font row")
	}
	p.cursor = row
	if p.Dirty() || p.options[row].barOn {
		t.Fatal("Nerd Font must start off and clean")
	}

	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyRight})
	if !p.Dirty() || !p.options[row].barOn {
		t.Fatal("right should preview On")
	}
	cmd, done := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !done || cmd == nil || p.saveErr != nil || !p.nerdFontBaseline || p.Dirty() {
		t.Fatalf("done=%v, err=%v, baseline=%v", done, p.saveErr, p.nerdFontBaseline)
	}
	msg, ok := cmd().(NerdFontSavedMsg)
	if !ok || !msg.On {
		t.Fatalf("wrong saved message %#v", msg)
	}

	controller := setting.New(setting.NewData())
	if err := controller.Reload(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !controller.Snapshot().NerdFontEnabled() {
		t.Fatal("Nerd Font choice did not persist")
	}
}
