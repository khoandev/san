package tool

import "testing"

// TestNormalizeWireArgNames keeps San's Read and Edit tools working from the
// wire schema the Zen free tier requires, which spells their arguments the way
// OpenCode's own tools do.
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

	input = map[string]any{"oldString": "a", "newString": "b", "replaceAll": true}
	normalizeWireArgNames("Edit", input)
	if got := input["old_string"]; got != "a" {
		t.Fatalf("old_string = %v, want the wire's oldString", got)
	}
	if got := input["new_string"]; got != "b" {
		t.Fatalf("new_string = %v, want the wire's newString", got)
	}
	if got := input["replace_all"]; got != true {
		t.Fatalf("replace_all = %v, want the wire's replaceAll", got)
	}
}
