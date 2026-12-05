package setting

import "testing"

func TestContextPruningDefaultsOnAndPersistsOverrides(t *testing.T) {
	if !New(nil).ContextPruning() || !New(&Data{}).ContextPruning() {
		t.Fatal("context pruning must default on")
	}

	off, on := false, true
	if New(&Data{ContextPruning: &off}).ContextPruning() {
		t.Fatal("explicit off must win")
	}
	if !New(&Data{ContextPruning: &on}).ContextPruning() {
		t.Fatal("explicit on must read back on")
	}
	if !New(mergeSettings(&Data{ContextPruning: &on}, NewData())).ContextPruning() {
		t.Fatal("an unset overlay dropped the base preference")
	}
	if New(mergeSettings(&Data{ContextPruning: &on}, &Data{ContextPruning: &off})).ContextPruning() {
		t.Fatal("an explicit false must override true")
	}

	clone := (&Data{ContextPruning: &on}).Clone()
	if clone.ContextPruning == nil || !New(clone).ContextPruning() {
		t.Fatal("clone must preserve the context pruning pointer")
	}
	*clone.ContextPruning = false
	if !New(&Data{ContextPruning: &on}).ContextPruning() {
		t.Fatal("changing a clone changed the original")
	}
}
