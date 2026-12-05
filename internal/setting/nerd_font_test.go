package setting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestNerdFontEnabled(t *testing.T) {
	on, off := true, false
	for _, tt := range []struct {
		name string
		data *Data
		want bool
	}{
		{"nil", nil, false},
		{"unset", NewData(), false},
		{"on", &Data{NerdFont: &on}, true},
		{"off", &Data{NerdFont: &off}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.data.NerdFontEnabled(); got != tt.want {
				t.Fatalf("NerdFontEnabled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNerdFontMergeAndClone(t *testing.T) {
	on, off := true, false
	base := &Data{NerdFont: &on}
	if !mergeSettings(base, NewData()).NerdFontEnabled() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if got := mergeSettings(base, &Data{NerdFont: &off}); got.NerdFont == nil || got.NerdFontEnabled() {
		t.Fatal("an explicit false must override true")
	}
	if !mergeSettings(&Data{NerdFont: &off}, base).NerdFontEnabled() {
		t.Fatal("an explicit true must override false")
	}
	clone := base.Clone()
	if !clone.NerdFontEnabled() || clone.NerdFont == base.NerdFont {
		t.Fatal("clone must preserve and deep-copy the Nerd Font pointer")
	}
	*clone.NerdFont = false
	if !base.NerdFontEnabled() {
		t.Fatal("changing a clone changed the original Nerd Font preference")
	}
	if NewData().Clone().NerdFont != nil {
		t.Fatal("clone must preserve unset")
	}
}

func TestSaveNerdFont(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := SaveTheme("dark"); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if err := SaveNerdFont(on); err != nil {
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
		if got.NerdFont == nil || got.NerdFontEnabled() != on || got.Theme != "dark" {
			t.Fatalf("saved on=%v: NerdFont=%v, theme=%q", on, got.NerdFont, got.Theme)
		}
		controller := New(NewData())
		if err := controller.Reload(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if controller.Snapshot().NerdFontEnabled() != on {
			t.Fatalf("reloaded on=%v as %v", on, controller.Snapshot().NerdFontEnabled())
		}
	}
}
