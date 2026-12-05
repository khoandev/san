package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMacroCommandsDefaultsOn(t *testing.T) {
	if !New(nil).MacroCommands() {
		t.Fatal("macro commands must default on")
	}
	off, on := false, true
	if New(&Data{MacroCommands: &off}).MacroCommands() {
		t.Fatal("explicit off must stay off")
	}
	if !New(&Data{}).MacroCommands() {
		t.Fatal("unset macro commands must default on")
	}
	if !New(mergeSettings(&Data{MacroCommands: &on}, NewData())).MacroCommands() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if New(mergeSettings(&Data{MacroCommands: &on}, &Data{MacroCommands: &off})).MacroCommands() {
		t.Fatal("an explicit false must override true")
	}
	clone := (&Data{MacroCommands: &on}).Clone()
	if clone.MacroCommands == nil || !New(clone).MacroCommands() {
		t.Fatal("clone must preserve the macro pointer")
	}
	*clone.MacroCommands = false
	if !New(&Data{MacroCommands: &on}).MacroCommands() {
		t.Fatal("changing a clone changed the original")
	}
}

func TestSaveMacroCommandsPersistsExplicitValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, on := range []bool{false, true} {
		if err := SaveMacroCommands(on); err != nil {
			t.Fatal(err)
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
		if data.Macro == nil || *data.Macro != on {
			t.Fatalf("persisted macroCommands = %v, want explicit %v", data.Macro, on)
		}
	}
}
