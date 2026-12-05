package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestShowOptimizationBar(t *testing.T) {
	on, off := true, false
	for _, tt := range []struct {
		name string
		data *Data
		want bool
	}{
		{"nil", nil, false},
		{"unset", NewData(), false},
		{"on", &Data{OptimizationBar: &on}, true},
		{"off", &Data{OptimizationBar: &off}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.data.ShowOptimizationBar(); got != tt.want {
				t.Fatalf("ShowOptimizationBar = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOptimizationBarMergeAndClone(t *testing.T) {
	on, off := true, false
	base := &Data{OptimizationBar: &on}
	if !mergeSettings(base, NewData()).ShowOptimizationBar() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if got := mergeSettings(base, &Data{OptimizationBar: &off}); got.OptimizationBar == nil || got.ShowOptimizationBar() {
		t.Fatal("an explicit false must override true")
	}
	clone := base.Clone()
	if !clone.ShowOptimizationBar() || clone.OptimizationBar == base.OptimizationBar {
		t.Fatal("clone must preserve and deep-copy the optimization bar pointer")
	}
	*clone.OptimizationBar = false
	if !base.ShowOptimizationBar() {
		t.Fatal("changing a clone changed the original optimization bar preference")
	}
}

func TestSaveOptimizationBar(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, on := range []bool{true, false} {
		if err := SaveOptimizationBar(on); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(home, ".config", "san", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got Data
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.OptimizationBar == nil || got.ShowOptimizationBar() != on {
			t.Fatalf("saved on=%v: OptimizationBar=%v", on, got.OptimizationBar)
		}
	}
}
