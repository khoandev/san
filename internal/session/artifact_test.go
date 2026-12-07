package session

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestArtifactRefRoundTrip(t *testing.T) {
	ref := ArtifactRef("call-1")
	if ref != "[Full output persisted: artifact://call-1]" {
		t.Fatalf("ArtifactRef = %q", ref)
	}
	id, ok := ParseArtifactRef("preview\n\n" + ref)
	if !ok || id != "call-1" {
		t.Fatalf("ParseArtifactRef = %q, %v", id, ok)
	}
}

func TestParseArtifactRefLegacyMarker(t *testing.T) {
	id, ok := ParseArtifactRef("preview\n\n[Full output persisted to blobs/tool-result/origin/call-1]")
	if !ok || id != "call-1" {
		t.Fatalf("legacy ParseArtifactRef = %q, %v", id, ok)
	}
	for _, text := range []string{"", "plain output", "[Full output persisted: artifact://]"} {
		if id, ok := ParseArtifactRef(text); ok {
			t.Errorf("ParseArtifactRef(%q) = %q, want no match", text, id)
		}
	}
}

func TestToolResultPathValidation(t *testing.T) {
	store, err := openStoreIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := store.ToolResultPath("session", "call-1")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(store.toolResultsDir("session"), "call-1")
	if path != want {
		t.Errorf("ToolResultPath = %q, want %q", path, want)
	}
	if _, err := store.ToolResultPath("session", "../escape"); err == nil || err.Error() != ValidateStorageID("../escape").Error() {
		t.Errorf("invalid call ID error = %v", err)
	}
}

func TestReadAndListToolResults(t *testing.T) {
	store, err := openStoreIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	opened := createTyped(t, store, CreateOptions{ID: "artifacts"})
	defer opened.Close()
	if err := store.PersistToolResult("artifacts", "call-b", "second"); err != nil {
		t.Fatal(err)
	}
	if err := store.PersistToolResult("artifacts", "call-a", "first"); err != nil {
		t.Fatal(err)
	}
	data, err := store.ReadToolResult("artifacts", "call-a")
	if err != nil || string(data) != "first" {
		t.Fatalf("ReadToolResult = %q, %v", data, err)
	}
	ids, err := store.ListToolResults("artifacts")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ids, ","); got != "call-a,call-b" {
		t.Fatalf("ListToolResults = %q", got)
	}
	if _, err := store.ListToolResults("missing"); err != nil {
		t.Fatalf("ListToolResults(no blobs) = %v", err)
	}
}
