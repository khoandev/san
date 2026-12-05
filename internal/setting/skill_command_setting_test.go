package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSkillCommandsDefaultsOff(t *testing.T) {
	if New(nil).SkillCommands() {
		t.Fatal("skill commands must default off")
	}
	off, on := false, true
	if New(&Data{SkillCommands: &off}).SkillCommands() {
		t.Fatal("explicit off must stay off")
	}
	if !New(&Data{SkillCommands: &on}).SkillCommands() {
		t.Fatal("explicit on must stay on")
	}
	if New(&Data{}).SkillCommands() {
		t.Fatal("unset skill commands must default off")
	}
	if !New(mergeSettings(&Data{SkillCommands: &on}, NewData())).SkillCommands() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if New(mergeSettings(&Data{SkillCommands: &on}, &Data{SkillCommands: &off})).SkillCommands() {
		t.Fatal("an explicit false must override true")
	}
	clone := (&Data{SkillCommands: &on}).Clone()
	if clone.SkillCommands == nil || !New(clone).SkillCommands() {
		t.Fatal("clone must preserve the skill-commands pointer")
	}
	*clone.SkillCommands = false
	if !New(&Data{SkillCommands: &on}).SkillCommands() {
		t.Fatal("changing a clone changed the original")
	}
}

func TestSaveSkillCommandsPersistsExplicitValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, on := range []bool{true, false} {
		if err := SaveSkillCommands(on); err != nil {
			t.Fatal(err)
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
		if data.SkillCommands == nil || *data.SkillCommands != on {
			t.Fatalf("persisted skillCommands = %v, want explicit %v", data.SkillCommands, on)
		}
	}
}
