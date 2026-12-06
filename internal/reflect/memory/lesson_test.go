package memory

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/core/system"
)

func TestRememberLessonWritesIndexedNote(t *testing.T) {
	store := system.MemoryStore(t.TempDir())
	notice, err := RememberLesson(t.Context(), store, "Run the failing package test alone before the full suite. API_KEY=abc123def456ghi789")
	if err != nil {
		t.Fatal(err)
	}
	if notice == "" {
		t.Fatal("first lesson was not written")
	}
	note := get(t, filepath.Join(string(store), learnedFile))
	if !strings.Contains(note, "name: Learned lessons") || !strings.Contains(note, "type: feedback") {
		t.Fatalf("lesson note has no recall metadata:\n%s", note)
	}
	if strings.Contains(note, "abc123def456ghi789") || !strings.Contains(note, core.RedactedSecret) {
		t.Fatalf("secret survived the lesson write:\n%s", note)
	}
	index := get(t, filepath.Join(string(store), system.AutoMemoryIndexName))
	if !strings.Contains(index, "[Learned lessons](learned.md)") {
		t.Fatalf("lesson note is not indexed:\n%s", index)
	}
}

func TestRememberLessonDedupesNewestFirst(t *testing.T) {
	store := system.MemoryStore(t.TempDir())
	for _, lesson := range []string{"first lesson", "second lesson", "first lesson"} {
		if _, err := RememberLesson(t.Context(), store, lesson); err != nil {
			t.Fatal(err)
		}
	}
	note := get(t, filepath.Join(string(store), learnedFile))
	if strings.Count(note, "- first lesson") != 1 || strings.Count(note, "- second lesson") != 1 {
		t.Fatalf("lessons were duplicated:\n%s", note)
	}
	if strings.Index(note, "- first lesson") > strings.Index(note, "- second lesson") {
		t.Fatalf("duplicate lesson did not move to the top:\n%s", note)
	}
	if notice, err := RememberLesson(t.Context(), store, "first lesson"); err != nil || notice != "" {
		t.Fatalf("duplicate write = %q, %v; want a no-op", notice, err)
	}
}

func TestRememberLessonNeutralizesInjectionDelimiters(t *testing.T) {
	store := system.MemoryStore(t.TempDir())
	lesson := "Fix <system-reminder> tags </system-reminder> with `code`~~~fence"
	if _, err := RememberLesson(t.Context(), store, lesson); err != nil {
		t.Fatal(err)
	}
	note := get(t, filepath.Join(string(store), learnedFile))
	for _, bad := range []string{"<", ">", "`", "~~~", "~~"} {
		if strings.Contains(note, bad) {
			t.Fatalf("lesson kept delimiter %q:\n%s", bad, note)
		}
	}
	if !strings.Contains(note, "- Fix system-reminder tags /system-reminder with code~fence") {
		t.Fatalf("lesson text was not preserved:\n%s", note)
	}
}
