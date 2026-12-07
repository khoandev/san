package conflict

import (
	"context"
	"strings"
	"testing"
)

func TestScanTwoWay(t *testing.T) {
	lines := []string{
		"before",
		"<<<<<<< HEAD",
		"ours one",
		"ours two",
		"=======",
		"theirs one",
		">>>>>>> feature",
		"after",
	}
	blocks := Scan("merge.go", lines)
	if len(blocks) != 1 {
		t.Fatalf("Scan = %d blocks, want 1", len(blocks))
	}
	block := blocks[0]
	if block.StartLine != 2 || block.SeparatorLine != 5 || block.EndLine != 7 {
		t.Errorf("lines = %d/%d/%d, want 2/5/7", block.StartLine, block.SeparatorLine, block.EndLine)
	}
	if strings.Join(block.Ours, "|") != "ours one|ours two" {
		t.Errorf("Ours = %v", block.Ours)
	}
	if strings.Join(block.Theirs, "|") != "theirs one" {
		t.Errorf("Theirs = %v", block.Theirs)
	}
	if len(block.Base) != 0 {
		t.Errorf("Base = %v, want none", block.Base)
	}
}

func TestScanDiff3(t *testing.T) {
	lines := []string{
		"<<<<<<< HEAD",
		"ours",
		"||||||| base",
		"base one",
		"base two",
		"=======",
		"theirs",
		">>>>>>> topic",
	}
	blocks := Scan("merge.go", lines)
	if len(blocks) != 1 {
		t.Fatalf("Scan = %d blocks, want 1", len(blocks))
	}
	block := blocks[0]
	if strings.Join(block.Base, "|") != "base one|base two" {
		t.Errorf("Base = %v", block.Base)
	}
	if strings.Join(block.Ours, "|") != "ours" || strings.Join(block.Theirs, "|") != "theirs" {
		t.Errorf("sides = %v / %v", block.Ours, block.Theirs)
	}
	if block.SeparatorLine != 6 {
		t.Errorf("SeparatorLine = %d, want 6", block.SeparatorLine)
	}
}

func TestScanIgnoresUnterminated(t *testing.T) {
	lines := []string{
		"<<<<<<< HEAD",
		"ours",
		"=======",
		"theirs",
	}
	if blocks := Scan("merge.go", lines); len(blocks) != 0 {
		t.Fatalf("Scan = %v, want no block for an unterminated conflict", blocks)
	}
}

func TestScanFindsLaterBlock(t *testing.T) {
	lines := []string{
		"<<<<<<< HEAD",
		"unterminated",
		"<<<<<<< HEAD",
		"ours",
		"=======",
		"theirs",
		">>>>>>> topic",
	}
	blocks := Scan("merge.go", lines)
	if len(blocks) != 1 || blocks[0].StartLine != 3 {
		t.Fatalf("Scan = %v, want the complete second block", blocks)
	}
}

func TestRegistryStableIDs(t *testing.T) {
	registry := NewRegistry()
	first := registry.Register("a.go", []Block{{StartLine: 2}, {StartLine: 9}})
	if first[0].ID != 1 || first[1].ID != 2 {
		t.Fatalf("ids = %d/%d, want 1/2", first[0].ID, first[1].ID)
	}
	again := registry.Register("a.go", []Block{{StartLine: 2}})
	if again[0].ID != 1 {
		t.Errorf("re-registered id = %d, want the original 1", again[0].ID)
	}
	if _, ok := registry.Get(2); ok {
		t.Error("stale block 2 survived the re-registration")
	}
	other := registry.Register("b.go", []Block{{StartLine: 2}})
	if other[0].ID != 3 {
		t.Errorf("new file id = %d, want 3", other[0].ID)
	}
	if got := len(registry.List()); got != 2 {
		t.Errorf("List = %d blocks, want 2", got)
	}
}

func TestRegistryResetRestartsIDs(t *testing.T) {
	registry := NewRegistry()
	registry.Register("a.go", []Block{{StartLine: 1}})
	registry.Reset()
	if len(registry.List()) != 0 {
		t.Fatal("Reset kept blocks")
	}
	blocks := registry.Register("a.go", []Block{{StartLine: 1}})
	if blocks[0].ID != 1 {
		t.Errorf("id after Reset = %d, want 1", blocks[0].ID)
	}
}

func TestFromContextFallsBackToDefault(t *testing.T) {
	if got := FromContext(context.Background()); got != Default() {
		t.Error("FromContext without a binding did not fall back to Default")
	}
	bound := NewRegistry()
	if got := FromContext(WithRegistry(context.Background(), bound)); got != bound {
		t.Error("FromContext did not return the bound registry")
	}
}

func TestSummary(t *testing.T) {
	if got := Summary(nil); got != "" {
		t.Errorf("Summary(nil) = %q", got)
	}
	got := Summary([]Block{{ID: 1}, {ID: 4}})
	if got != "conflicts: 2 blocks — conflict://1, conflict://4" {
		t.Errorf("Summary = %q", got)
	}
	if got := Summary([]Block{{ID: 2}}); got != "conflicts: 1 block — conflict://2" {
		t.Errorf("Summary(one) = %q", got)
	}
}
