package setting

import (
	"encoding/json"
	"testing"
)

func TestTinyModelSurvivesConfigMergeCloneAndSnapshot(t *testing.T) {
	base := NewData()
	base.TinyModel = TinyModelSettings{Model: "user/tiny", ThinkingEffort: "low"}
	overlay := NewData()
	if got := mergeSettings(base, overlay).TinyModel; got != base.TinyModel {
		t.Fatalf("unset overlay erased tiny model: %+v", got)
	}
	overlay.TinyModel = TinyModelSettings{Model: "project/tiny"}
	merged := mergeSettings(base, overlay)
	if got := New(merged).TinyModel(); got.Model != "project/tiny" || got.ThinkingEffort != "low" {
		t.Fatalf("merged tiny model = %+v", got)
	}
	if got := New(merged).Snapshot().TinyModel; got != merged.TinyModel {
		t.Fatalf("snapshot lost tiny model: %+v", got)
	}
	if got := New(nil).TinyModel(); !got.IsZero() {
		t.Fatalf("unset tiny model = %+v", got)
	}
}

func TestTinyModelJSONRoundTrip(t *testing.T) {
	var loaded Data
	if err := json.Unmarshal([]byte(`{"tinyModel":{"model":"openai/gpt-5-nano","thinkingEffort":"low"}}`), &loaded); err != nil {
		t.Fatal(err)
	}
	want := TinyModelSettings{Model: "openai/gpt-5-nano", ThinkingEffort: "low"}
	if loaded.TinyModel != want {
		t.Fatalf("tiny model = %+v, want %+v", loaded.TinyModel, want)
	}
	if loaded.Clone().TinyModel != want {
		t.Fatal("clone lost tiny model")
	}
	out, err := json.Marshal(NewData())
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "{}" {
		t.Fatalf("unset tiny model should be omitted, got %s", out)
	}
}
