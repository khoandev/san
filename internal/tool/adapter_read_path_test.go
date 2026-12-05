package tool

import "testing"

// TestNormalizeWireArgNames keeps San's Read tool working from the wire schema
// the Zen free tier requires, which spells its arguments the way OpenCode's own
// tool does. Edit carries a payload, so there is no spelling to restore.
func TestNormalizeWireArgNames(t *testing.T) {
	input := map[string]any{"filePath": "/tmp/a"}
	normalizeWireArgNames("Read", input)
	if got := input["file_path"]; got != "/tmp/a" {
		t.Fatalf("file_path = %v, want the wire's filePath", got)
	}
	if got := input["filePath"]; got != "/tmp/a" {
		t.Fatalf("the wire argument was lost: %v", input)
	}

	input = map[string]any{"filePath": "/tmp/a"}
	normalizeWireArgNames("Write", input)
	if _, ok := input["file_path"]; ok {
		t.Fatalf("a non-Read tool was rewritten: %v", input)
	}

	input = map[string]any{"filePath": "/wire", "file_path": "/san"}
	normalizeWireArgNames("Read", input)
	if got := input["file_path"]; got != "/san" {
		t.Fatalf("an explicit file_path was overwritten: %v", got)
	}

	input = map[string]any{"payload": "*** SM:EDIT a\n*** SM:FIND\nx\n*** SM:PUT\ny"}
	normalizeWireArgNames("Edit", input)
	if _, ok := input["payload"].(string); !ok {
		t.Fatalf("an Edit payload was rewritten: %v", input)
	}
}
