package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRTKIsOptInAndPersists(t *testing.T) {
	if New(nil).RTK() {
		t.Fatal("RTK must default off")
	}
	off, on := false, true
	if New(&Data{RTK: &off}).RTK() {
		t.Fatal("explicit off must stay off")
	}
	if !New(&Data{RTK: &on}).RTK() {
		t.Fatal("explicit on must read back on")
	}
	if New(&Data{}).RTK() {
		t.Fatal("unset RTK must default off")
	}
	if !New(mergeSettings(&Data{RTK: &on}, NewData())).RTK() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if New(mergeSettings(&Data{RTK: &on}, &Data{RTK: &off})).RTK() {
		t.Fatal("an explicit false must override true")
	}
	clone := (&Data{RTK: &on}).Clone()
	if clone.RTK == nil || !New(clone).RTK() {
		t.Fatal("clone must preserve the RTK pointer")
	}
	*clone.RTK = false
	if !New(&Data{RTK: &on}).RTK() {
		t.Fatal("changing a clone changed the original")
	}
}

func TestSaveRTKPersistsExplicitValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, on := range []bool{true, false} {
		if err := SaveRTK(on); err != nil {
			t.Fatal(err)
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
		if data.RTK == nil || *data.RTK != on {
			t.Fatalf("persisted rtk = %v, want explicit %v", data.RTK, on)
		}
	}
}
