package memory

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/core/system"
	"github.com/genai-io/san/internal/infra/markdown"
)

// learned.md is the durable lesson note written by the Auto Skill reviewer. It
// is a normal indexed note, so recall and forget already work on it; keeping
// lessons in one note bounds index churn and makes deduplication a line check.
const (
	learnedFile        = "learned.md"
	learnedName        = "Learned lessons"
	learnedDescription = "Durable lessons captured from completed turns"
	learnedType        = "feedback"

	maxLearnedLessons = 100
	maxLearnedBytes   = 1000
)

// RememberLesson appends one durable lesson to the project's learned.md,
// newest-first. It deduplicates the normalized lesson, redacts credentials, and
// keeps the note within the memory size limit. It returns a notice only when a
// lesson was written.
func RememberLesson(ctx context.Context, store system.MemoryStore, lesson string) (string, error) {
	if store.Off() {
		return "", nil
	}
	lesson = normalizeLesson(lesson)
	if lesson == "" {
		return "", nil
	}
	path, err := canonicalPath(string(store))
	if err != nil {
		return "", err
	}
	snapshot, err := snapshotStore(ctx, path)
	if err != nil {
		return "", err
	}
	root, _, err := openStore(path)
	if err != nil {
		return "", err
	}
	var old revision
	if root != nil {
		defer func() { _ = root.Close() }()
		old, err = readRevision(root, learnedFile, maxNote)
		if err != nil {
			return "", err
		}
	}
	snapshot.notes = append(snapshot.notes, noteRevision{name: learnedFile, rev: old})

	if old.info == nil {
		notice, err := apply(ctx, path, snapshot, proposal{
			Action: actionRemember, File: learnedFile,
			Name: learnedName, Description: learnedDescription, Type: learnedType,
			Text: renderLessonNote(lessonFrontmatter(), "- "+lesson),
		})
		if err != nil {
			return "", err
		}
		return notice, nil
	}

	text, changed, err := appendLesson(old.text, lesson)
	if err != nil || !changed {
		return "", err
	}
	notice, err := apply(ctx, path, snapshot, proposal{
		Action: actionUpdate, File: learnedFile, Text: text,
	})
	if err != nil {
		return "", err
	}
	return notice, nil
}

// normalizeLesson makes a model-proposed lesson safe for a Markdown bullet that
// is later replayed into a prompt: one line, no control or delimiter runes, and
// no credential-shaped token.
func normalizeLesson(lesson string) string {
	previousTilde := false
	lesson = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		switch r {
		case '<', '>', '`':
			return -1
		case '~':
			if previousTilde {
				return -1
			}
			previousTilde = true
			return r
		}
		previousTilde = false
		return r
	}, lesson)
	lesson = strings.Join(strings.Fields(lesson), " ")
	lesson = core.RedactSecrets(lesson)
	return core.UTF8Prefix(strings.TrimSpace(lesson), maxLearnedBytes)
}

// appendLesson removes an existing copy of lesson, inserts the new copy at the
// head of the bullet list, and drops the oldest bullets to stay within the
// count and size caps. Prose and headings outside the bullet list survive.
func appendLesson(text, lesson string) (string, bool, error) {
	frontmatter, body, err := markdown.SplitFrontmatter(text)
	if err != nil {
		return "", false, err
	}
	lines := strings.Split(strings.Trim(body, "\n"), "\n")
	if strings.TrimSpace(body) == "" {
		lines = nil
	}
	kept := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		if normalizedLessonLine(line) == lesson {
			continue
		}
		kept = append(kept, line)
	}
	newLine := "- " + lesson
	insert := -1
	for i, line := range kept {
		if isLessonLine(line) {
			insert = i
			break
		}
	}
	switch {
	case insert >= 0:
		kept = append(kept[:insert], append([]string{newLine}, kept[insert:]...)...)
	case len(kept) == 0:
		kept = []string{newLine}
	default:
		kept = append(kept, newLine)
	}

	for countLessons(kept) > maxLearnedLessons {
		kept = dropLastLesson(kept)
	}
	render := func() string { return renderLessonNote(frontmatter, strings.Join(kept, "\n")) }
	for len(render()) > maxNote && countLessons(kept) > 1 {
		kept = dropLastLesson(kept)
	}
	if len(render()) > maxNote {
		return "", false, fmt.Errorf("learned lessons note is full; forget an old lesson first")
	}
	rendered := render()
	if rendered == text {
		return "", false, nil
	}
	return rendered, true, nil
}

func isLessonLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "- ")
}

func normalizedLessonLine(line string) string {
	line = strings.TrimSpace(line)
	lesson, ok := strings.CutPrefix(line, "- ")
	if !ok {
		return ""
	}
	return normalizeLesson(lesson)
}

func countLessons(lines []string) int {
	count := 0
	for _, line := range lines {
		if isLessonLine(line) {
			count++
		}
	}
	return count
}

func dropLastLesson(lines []string) []string {
	for i := len(lines) - 1; i >= 0; i-- {
		if isLessonLine(lines[i]) {
			return append(lines[:i], lines[i+1:]...)
		}
	}
	return lines
}

func renderLessonNote(frontmatter, body string) string {
	frontmatter = strings.TrimRight(frontmatter, "\n")
	body = strings.Trim(body, "\n")
	if frontmatter == "" {
		if body == "" {
			return ""
		}
		return body + "\n"
	}
	return "---\n" + frontmatter + "\n---\n\n" + body + "\n"
}

// A newly created lesson note carries the metadata recall needs to index it.
func lessonFrontmatter() string {
	return "name: " + learnedName + "\n" +
		"description: " + learnedDescription + "\n" +
		"type: " + learnedType + "\n"
}
