package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRTKDefaultsToAvailabilityAndPersists(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if New(nil).RTK() || New(&Data{}).RTK() {
		t.Fatal("RTK must default off when rtk is not installed")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rtk"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if !New(nil).RTK() || !New(&Data{}).RTK() {
		t.Fatal("unset RTK must default on when rtk is installed")
	}

	off, on := false, true
	if New(&Data{RTK: &off}).RTK() {
		t.Fatal("explicit off must win over an installed rtk")
	}
	t.Setenv("PATH", t.TempDir())
	if !New(&Data{RTK: &on}).RTK() {
		t.Fatal("explicit on must read back on")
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
