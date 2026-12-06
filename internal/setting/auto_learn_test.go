package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAutoLearnDefaultsOn(t *testing.T) {
	if !New(nil).AutoLearn() {
		t.Fatal("auto learn must default on")
	}
	off, on := false, true
	if New(&Data{AutoLearn: &off}).AutoLearn() {
		t.Fatal("explicit off must stay off")
	}
	if !New(&Data{}).AutoLearn() {
		t.Fatal("unset auto learn must default on")
	}
	if !New(mergeSettings(&Data{AutoLearn: &on}, NewData())).AutoLearn() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if New(mergeSettings(&Data{AutoLearn: &on}, &Data{AutoLearn: &off})).AutoLearn() {
		t.Fatal("an explicit false must override true")
	}
	clone := (&Data{AutoLearn: &on}).Clone()
	if clone.AutoLearn == nil || !New(clone).AutoLearn() {
		t.Fatal("clone must preserve the auto-learn pointer")
	}
	*clone.AutoLearn = false
	if !New(&Data{AutoLearn: &on}).AutoLearn() {
		t.Fatal("changing a clone changed the original")
	}
}

func TestSaveAutoLearnPersistsExplicitValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, on := range []bool{false, true} {
		if err := SaveAutoLearn(on); err != nil {
			t.Fatal(err)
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
		if data.AutoLearn == nil || *data.AutoLearn != on {
			t.Fatalf("persisted autoLearn = %v, want explicit %v", data.AutoLearn, on)
		}
	}
}
