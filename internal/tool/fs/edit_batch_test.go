package fs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/tool/toolresult"
)

func runEditPayload(t *testing.T, cwd, payload string) toolresult.ToolResult {
	t.Helper()
	return (&EditTool{}).ExecuteApproved(context.Background(), map[string]any{"payload": payload}, cwd)
}

// One payload edits several files: relative and absolute targets resolve, and
// one receipt reports every file.
func TestEditBatchAppliesEveryFile(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	for path, text := range map[string]string{first: "alpha = 1\n", second: "beta = 2\n"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		readForEdit(t, path, dir)
	}

	result := runEditPayload(t, dir,
		"*** SM:EDIT first.txt\n*** SM:FIND\nalpha = 1\n*** SM:PUT\nalpha = 10\n"+
			"*** SM:EDIT "+second+"\n*** SM:FIND\nbeta = 2\n*** SM:PUT\nbeta = 20\n")
	if !result.Success {
		t.Fatalf("batch edit failed: %s", result.Error)
	}
	for path, want := range map[string]string{first: "alpha = 10\n", second: "beta = 20\n"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, err = %v, want %q", path, got, err, want)
		}
	}
	details, ok := result.Details.(toolresult.FileChangeDetails)
	if !ok {
		t.Fatalf("details = %#v", result.Details)
	}
	if details.EditCount != 2 || details.AddedLines != 2 || details.RemovedLines != 2 {
		t.Fatalf("batch details = %#v", details)
	}
	if !strings.Contains(details.Path, "first.txt") || !strings.Contains(details.Path, "second.txt") {
		t.Fatalf("receipt path = %q, want both files", details.Path)
	}
	if !strings.Contains(details.UnifiedDiff, "alpha = 10") || !strings.Contains(details.UnifiedDiff, "beta = 20") {
		t.Fatalf("receipt diff does not cover the batch: %q", details.UnifiedDiff)
	}
	if !strings.Contains(result.Output, "Edited 2 files") {
		t.Fatalf("output = %q, want a batch summary", result.Output)
	}
}

// A failure in a later section leaves every earlier file untouched.
func TestEditBatchIsAtomicAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	for path, text := range map[string]string{first: "alpha = 1\n", second: "beta = 2\n"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		readForEdit(t, path, dir)
	}

	result := runEditPayload(t, dir,
		"*** SM:EDIT first.txt\n*** SM:FIND\nalpha = 1\n*** SM:PUT\nalpha = 10\n"+
			"*** SM:EDIT second.txt\n*** SM:FIND\nmissing text\n*** SM:PUT\nbeta = 20\n")
	if result.Success || !strings.Contains(result.Error, "did not match") {
		t.Fatalf("batch with a missing anchor = %+v", result)
	}
	if got, _ := os.ReadFile(first); string(got) != "alpha = 1\n" {
		t.Fatalf("first file was written before the batch failed: %q", got)
	}
	if got, _ := os.ReadFile(second); string(got) != "beta = 2\n" {
		t.Fatalf("second file changed: %q", got)
	}
}

// Every target in a batch needs its own current view.
func TestEditBatchRequiresEveryTargetRead(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	for path, text := range map[string]string{first: "alpha = 1\n", second: "beta = 2\n"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	readForEdit(t, first, dir)

	result := runEditPayload(t, dir,
		"*** SM:EDIT first.txt\n*** SM:FIND\nalpha = 1\n*** SM:PUT\nalpha = 10\n"+
			"*** SM:EDIT second.txt\n*** SM:FIND\nbeta = 2\n*** SM:PUT\nbeta = 20\n")
	if result.Success || !strings.Contains(result.Error, "has not been read in this session") {
		t.Fatalf("unread batch target = %+v", result)
	}
	if got, _ := os.ReadFile(first); string(got) != "alpha = 1\n" {
		t.Fatalf("first file was written before the gate failed: %q", got)
	}
}

// The same file under two spellings is one section, not two racing writes.
func TestEditBatchRejectsDuplicateTargets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(path, []byte("value = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readForEdit(t, path, dir)

	result := runEditPayload(t, dir,
		"*** SM:EDIT target.txt\n*** SM:FIND\nvalue = 1\n*** SM:PUT\nvalue = 2\n"+
			"*** SM:EDIT "+path+"\n*** SM:FIND\nvalue = 2\n*** SM:PUT\nvalue = 3\n")
	if result.Success || !strings.Contains(result.Error, "targeted twice") {
		t.Fatalf("duplicate targets = %+v", result)
	}
	if got, _ := os.ReadFile(path); string(got) != "value = 1\n" {
		t.Fatalf("duplicate-target payload wrote: %q", got)
	}
}

// The approval request describes and diffs every file the batch will change.
func TestEditPreparePermissionCoversEveryTarget(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	second := filepath.Join(dir, "second.txt")
	for path, text := range map[string]string{first: "alpha = 1\n", second: "beta = 2\n"} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		readForEdit(t, path, dir)
	}

	request, err := (&EditTool{}).PreparePermission(context.Background(), map[string]any{
		"payload": "*** SM:EDIT first.txt\n*** SM:FIND\nalpha = 1\n*** SM:PUT\nalpha = 10\n" +
			"*** SM:EDIT second.txt\n*** SM:FIND\nbeta = 2\n*** SM:PUT\nbeta = 20\n",
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if request.Description != "Edit 2 files" || request.FilePath == "" ||
		!strings.Contains(request.FilePath, "first.txt") || !strings.Contains(request.FilePath, "second.txt") {
		t.Fatalf("approval = %+v", request)
	}
	if request.DiffMeta == nil ||
		!strings.Contains(request.DiffMeta.UnifiedDiff, "alpha = 10") ||
		!strings.Contains(request.DiffMeta.UnifiedDiff, "beta = 20") {
		t.Fatalf("approval diff does not cover the batch: %#v", request.DiffMeta)
	}
}

// Each file keeps its own BOM and line-ending convention in a batch.
func TestEditBatchPreservesEachFilesEncoding(t *testing.T) {
	dir := t.TempDir()
	lf := filepath.Join(dir, "lf.txt")
	crlf := filepath.Join(dir, "crlf.txt")
	if err := os.WriteFile(lf, []byte("first: old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crlf, []byte("\ufefffirst: old\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readForEdit(t, lf, dir)
	readForEdit(t, crlf, dir)

	result := runEditPayload(t, dir,
		"*** SM:EDIT lf.txt\n*** SM:FIND\nfirst: old\n*** SM:PUT\nfirst: new\n"+
			"*** SM:EDIT crlf.txt\n*** SM:FIND\nfirst: old\n*** SM:PUT\nfirst: new\n")
	if !result.Success {
		t.Fatalf("batch edit failed: %s", result.Error)
	}
	if got, _ := os.ReadFile(lf); string(got) != "first: new\n" {
		t.Fatalf("LF file = %q", got)
	}
	if got, _ := os.ReadFile(crlf); string(got) != "\ufefffirst: new\r\n" {
		t.Fatalf("CRLF file = %q", got)
	}
}
