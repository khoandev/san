package fs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/genai-io/san/internal/infra/atomicfile"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool"
	"github.com/genai-io/san/internal/tool/fs/sloppy"
	"github.com/genai-io/san/internal/tool/fs/sloppyedit"
	"github.com/genai-io/san/internal/tool/perm"
	"github.com/genai-io/san/internal/tool/toolresult"
)

const IconEdit = "✏️"

// maxStoredDiffLines caps the unified diff persisted with a result so a huge
// rewrite doesn't bloat the session transcript; the UI shows the cap notice.
const maxStoredDiffLines = 400

// maxEditWorkers bounds batch parallelism. Edits are CPU-bound while matching
// and IO-bound while reading and writing; more workers than this stop helping
// and start competing for disk and memory.
const maxEditWorkers = 8

// EditTool applies sloppy anchored patches: a single payload may edit several
// files, and every operation applies atomically against the file as it was
// read. Each file is read, matched, and written once per call.
type EditTool struct{}

func (t *EditTool) Name() string { return "Edit" }
func (t *EditTool) Description() string {
	return "Edit files or writable resources with an anchored sloppy patch"
}
func (t *EditTool) Icon() string { return IconEdit }

func (t *EditTool) RequiresPermission() bool { return true }

// editTarget is one file section being planned or applied.
type editTarget struct {
	section sloppy.Section
	path    string // absolute path
	display string // cwd-relative when possible

	oldText string // LF-normalized, BOM stripped
	newText string
	crlf    bool
	bom     bool
	view    fileView
	diff    *perm.DiffMetadata // memoized: GenerateDiff is the expensive part of a batch

	result sloppyedit.Result
	err    error
	wrote  bool
}

// changes returns the target's diff, computing it once per call. The output
// summary and the combined approval/receipt diff both need the same line
// counts, and Myers diff cost dominates large edits. An unchanged non-empty
// file needs no diff at all.
func (t *editTarget) changes() *perm.DiffMetadata {
	if t.diff == nil {
		if t.oldText == t.newText && t.oldText != "" {
			t.diff = &perm.DiffMetadata{OldContent: t.oldText, NewContent: t.newText}
		} else {
			t.diff = perm.GenerateDiff(t.path, t.oldText, t.newText)
		}
	}
	return t.diff
}

// PreparePermission plans the whole payload and asks once for every file in it.
func (t *EditTool) PreparePermission(ctx context.Context, params map[string]any, cwd string) (*perm.PermissionRequest, error) {
	payload, err := editPayload(params)
	if err != nil {
		return nil, err
	}
	sections, err := parseEditSections(payload)
	if err != nil {
		return nil, err
	}
	targets, err := planEdit(ctx, sections, cwd)
	if err != nil {
		return nil, err
	}

	description := "Edit file"
	if len(targets) > 1 {
		description = fmt.Sprintf("Edit %d files", len(targets))
	}
	return &perm.PermissionRequest{
		ID:          tool.GenerateRequestID(),
		ToolName:    t.Name(),
		FilePath:    permissionFilePath(targets),
		Description: description,
		DiffMeta:    combinedDiff(targets),
	}, nil
}

// ExecuteApproved re-plans from the current bytes and writes only after every
// section applied. A batch therefore never leaves an earlier file edited
// because a later anchor failed.
func (t *EditTool) ExecuteApproved(ctx context.Context, params map[string]any, cwd string) toolresult.ToolResult {
	start := time.Now()
	payload, err := editPayload(params)
	if err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}
	sections, err := parseEditSections(payload)
	if err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}
	targets, err := planEdit(ctx, sections, cwd)
	if err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}

	if err := writeEditTargets(ctx, targets); err != nil {
		return toolresult.NewErrorResult(t.Name(), err.Error())
	}

	changes := combinedDiff(targets)
	storedDiff, truncatedDiffLines := perm.CapUnifiedDiff(changes.UnifiedDiff, maxStoredDiffLines)
	return toolresult.ToolResult{
		Success: true,
		Output:  editOutput(targets),
		Details: toolresult.FileChangeDetails{
			Path:               permissionFilePath(targets),
			EditCount:          operationCount(targets),
			AddedLines:         changes.AddedCount,
			RemovedLines:       changes.RemovedCount,
			UnifiedDiff:        storedDiff,
			TruncatedDiffLines: truncatedDiffLines,
		},
		HookResponse: hookResponse(payload, targets),
		Metadata: toolresult.ResultMetadata{
			Title:    t.Name(),
			Icon:     t.Icon(),
			Subtitle: displayPaths(targets),
			Duration: time.Since(start),
		},
	}
}

func (t *EditTool) Execute(ctx context.Context, params map[string]any, cwd string) toolresult.ToolResult {
	return t.ExecuteApproved(ctx, params, cwd)
}

func init() {
	tool.Register(&EditTool{})
}

// editPayload reads the payload under its canonical name and the two aliases
// models reach for when they imitate other edit tools.
func editPayload(params map[string]any) (string, error) {
	for _, name := range []string{"payload", "patch", "input"} {
		if value, ok := params[name].(string); ok && strings.TrimSpace(value) != "" {
			return value, nil
		}
	}
	return "", &tool.ToolError{Message: "edit requires a payload: start it with *** SM:EDIT relative/path"}
}

func parseEditSections(payload string) ([]sloppy.Section, error) {
	sections, err := sloppy.Parse(payload)
	if err != nil {
		return nil, &tool.ToolError{Message: err.Error()}
	}
	if len(sections) == 0 {
		return nil, &tool.ToolError{Message: "missing file target: start the payload with *** SM:EDIT relative/path"}
	}
	return sections, nil
}

// planEdit loads every target and applies every section. Loading and applying
// run in parallel across files; errors are reported in payload order so a
// retry always sees the same first failure.
func planEdit(ctx context.Context, sections []sloppy.Section, cwd string) ([]*editTarget, error) {
	ctx = resource.WithCWD(ctx, cwd)
	targets := make([]*editTarget, 0, len(sections))
	seen := make(map[string]string, len(sections))
	for _, section := range sections {
		path, display, err := resolveEditTarget(ctx, section.Path, cwd)
		if err != nil {
			return nil, err
		}
		key := filepath.Clean(path)
		if previous, exists := seen[key]; exists {
			return nil, &tool.ToolError{Message: fmt.Sprintf(
				"%s is targeted twice (%q and %q); put every operation for a file under one *** SM:EDIT header",
				display, previous, section.Path)}
		}
		seen[key] = section.Path
		targets = append(targets, &editTarget{
			section: section,
			path:    path,
			display: display,
		})
	}

	workers := editWorkers(len(targets))
	parallelFor(len(targets), workers, func(i int) {
		targets[i].err = targets[i].load(ctx)
	})
	if err := firstTargetError(targets); err != nil {
		return nil, err
	}

	standalone := len(targets) == 1 && len(targets[0].section.Ops) == 1
	parallelFor(len(targets), workers, func(i int) {
		target := targets[i]
		target.result, target.err = sloppyedit.Apply(target.oldText, target.section, standalone)
		if target.err == nil {
			target.newText = target.result.Content
		}
	})
	if err := firstTargetError(targets); err != nil {
		return nil, err
	}
	return targets, nil
}

// load reads one file and records how current the model's view of it is.
func (t *editTarget) load(ctx context.Context) error {
	raw, err := os.ReadFile(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return &tool.ToolError{Message: "file not found: " + t.path}
		}
		return &tool.ToolError{Message: "failed to read file: " + err.Error()}
	}
	view, err := requireObservedView(t.path, ctx)
	if err != nil {
		return &tool.ToolError{Message: err.Error()}
	}
	text, crlf, bom, err := decodeEditContent(string(raw))
	if err != nil {
		return &tool.ToolError{Message: t.path + ": " + err.Error()}
	}
	t.view, t.oldText, t.crlf, t.bom = view, text, crlf, bom
	return nil
}

// writeEditTargets writes changed files in parallel. If one write fails, files
// this call already wrote are restored, keeping the batch all-or-nothing for
// the failures we can still recover from.
func writeEditTargets(ctx context.Context, targets []*editTarget) error {
	changed := make([]*editTarget, 0, len(targets))
	for _, target := range targets {
		if target.newText != target.oldText {
			changed = append(changed, target)
		}
	}
	if len(changed) == 0 {
		return nil
	}

	parallelFor(len(changed), editWorkers(len(changed)), func(i int) {
		target := changed[i]
		if err := atomicfile.WriteFile(target.path, []byte(encodeEditContent(target.newText, target.crlf, target.bom)), 0o644); err != nil {
			target.err = fmt.Errorf("failed to write %s: %w", target.path, err)
			return
		}
		target.wrote = true
		RecordFileWritten(target.path, ctx)
	})

	failed := false
	for _, target := range changed {
		if target.err != nil {
			failed = true
			break
		}
	}
	if !failed {
		return nil
	}

	var rollbackErr error
	for _, target := range changed {
		if !target.wrote {
			continue
		}
		if err := atomicfile.WriteFile(target.path, []byte(encodeEditContent(target.oldText, target.crlf, target.bom)), 0o644); err != nil {
			rollbackErr = errors.Join(rollbackErr, err)
			continue
		}
		RecordFileWritten(target.path, ctx)
	}
	for _, target := range changed {
		if target.err != nil {
			message := target.err.Error()
			if rollbackErr != nil {
				message += "; rollback also failed: " + rollbackErr.Error()
			} else {
				message += "; no files were modified"
			}
			return errors.New(message)
		}
	}
	return nil
}

// firstTargetError returns the first failure in payload order.
func firstTargetError(targets []*editTarget) error {
	for _, target := range targets {
		if target.err != nil {
			if target.view == viewStale {
				return &tool.ToolError{Message: fmt.Sprintf(
					"%s changed on disk after it was last read, and the payload could not apply against its current content: %s. Read the file again",
					target.path, target.err)}
			}
			return target.err
		}
	}
	return nil
}

func editOutput(targets []*editTarget) string {
	var sb strings.Builder
	if len(targets) == 1 {
		target := targets[0]
		changes := target.changes()
		fmt.Fprintf(&sb, "Edited %s (%d operation(s), +%d -%d)", target.display, len(target.section.Ops), changes.AddedCount, changes.RemovedCount)
	} else {
		fmt.Fprintf(&sb, "Edited %d files: ", len(targets))
		for i, target := range targets {
			if i > 0 {
				sb.WriteString(", ")
			}
			changes := target.changes()
			fmt.Fprintf(&sb, "%s (+%d -%d)", target.display, changes.AddedCount, changes.RemovedCount)
		}
	}
	fresh := true
	for _, target := range targets {
		for _, note := range target.result.Notes {
			sb.WriteString("\n")
			sb.WriteString(note)
		}
		if target.view == viewStale {
			fresh = false
			fmt.Fprintf(&sb, "\nNote: %s changed on disk since your last read — this edit applied cleanly, but the file contains other changes not in your context; Read it before edits that depend on surrounding content", target.display)
		}
	}
	if fresh {
		sb.WriteString("; file state is current — no need to re-read")
	}
	return sb.String()
}

func operationCount(targets []*editTarget) int {
	total := 0
	for _, target := range targets {
		total += len(target.section.Ops)
	}
	return total
}

// combinedDiff builds one approval/receipt diff for the batch. Diffs are
// independent per file, so a batch computes them in parallel; editOutput then
// reuses the memoized results instead of diffing every file again.
func combinedDiff(targets []*editTarget) *perm.DiffMetadata {
	parallelFor(len(targets), editWorkers(len(targets)), func(i int) {
		targets[i].changes()
	})
	if len(targets) == 1 {
		return targets[0].changes()
	}
	combined := &perm.DiffMetadata{}
	var diff strings.Builder
	for _, target := range targets {
		changes := target.changes()
		diff.WriteString(changes.UnifiedDiff)
		combined.Lines = append(combined.Lines, changes.Lines...)
		combined.AddedCount += changes.AddedCount
		combined.RemovedCount += changes.RemovedCount
	}
	combined.UnifiedDiff = diff.String()
	return combined
}

func permissionFilePath(targets []*editTarget) string {
	if len(targets) == 1 {
		return targets[0].path
	}
	return displayPaths(targets)
}

func displayPaths(targets []*editTarget) string {
	paths := make([]string, 0, len(targets))
	for _, target := range targets {
		paths = append(paths, target.display)
	}
	return strings.Join(paths, ", ")
}

func hookResponse(payload string, targets []*editTarget) map[string]any {
	files := make([]any, 0, len(targets))
	for _, target := range targets {
		files = append(files, map[string]any{
			"filePath":        target.path,
			"originalFile":    encodeEditContent(target.oldText, target.crlf, target.bom),
			"structuredPatch": []any{},
		})
	}
	first := ""
	if len(targets) > 0 {
		first = targets[0].path
	}
	return map[string]any{
		"filePath":        first,
		"files":           files,
		"payload":         payload,
		"structuredPatch": []any{},
		"userModified":    false,
	}
}

// resolveEditTarget resolves a payload target. Plain paths and file:// keep
// their old joining behavior; another scheme must name a backing file through
// a writable handler. display is the submitted spelling for a scheme target
// and the cwd-relative path for a file.
func resolveEditTarget(ctx context.Context, raw, cwd string) (path, display string, err error) {
	t := resource.Parse(raw)
	if t.HasSelector() {
		return "", "", &tool.ToolError{Message: "selectors are read-only; remove ?meta, ?ifVersion, or #L"}
	}
	if t.Scheme == resource.FileScheme {
		path = resolveEditPath(t.Path, cwd)
		return path, displayPath(path, cwd), nil
	}
	notEditable := &tool.ToolError{Message: raw + " is not an editable resource"}
	router := resource.Default()
	handler, ok := router.Handler(t.Scheme)
	if !ok {
		return "", "", notEditable
	}
	if _, ok := handler.(resource.Writer); !ok {
		return "", "", notEditable
	}
	if router.Policy(t.Scheme).Write == resource.AccessDeny {
		return "", "", notEditable
	}
	path, ok = router.Locate(ctx, raw)
	if !ok || path == "" {
		return "", "", notEditable
	}
	return path, raw, nil
}

func resolveEditPath(filePath, cwd string) string {
	if filepath.IsAbs(filePath) {
		return filePath
	}
	return filepath.Join(cwd, filePath)
}

func displayPath(path, cwd string) string {
	if cwd != "" {
		if rel, err := filepath.Rel(cwd, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel
		}
	}
	return path
}

// decodeEditContent remembers the file's transport shape — BOM and CRLF — and
// hands the matcher LF text. Mixed line endings are refused rather than
// silently normalized, because rewriting them would touch every line.
func decodeEditContent(raw string) (text string, crlf, bom bool, err error) {
	if after, ok := strings.CutPrefix(raw, "\ufeff"); ok {
		bom, raw = true, after
	}
	crlf = strings.Contains(raw, "\r\n")
	if crlf {
		for i := 0; i < len(raw); i++ {
			if raw[i] == '\n' && (i == 0 || raw[i-1] != '\r') {
				return "", false, false, errors.New("file has mixed line endings; normalize it before editing")
			}
		}
		raw = strings.ReplaceAll(raw, "\r\n", "\n")
	}
	return raw, crlf, bom, nil
}

func encodeEditContent(text string, crlf, bom bool) string {
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if bom {
		text = "\ufeff" + text
	}
	return text
}

// editWorkers keeps small batches sequential and caps large ones.
func editWorkers(n int) int {
	if n <= 1 {
		return 1
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > maxEditWorkers {
		workers = maxEditWorkers
	}
	if workers > n {
		workers = n
	}
	if workers < 1 {
		workers = 1
	}
	return workers
}

// parallelFor runs fn for every index with a fixed worker pool. It is used for
// batches whose tasks are independent and write only their own slot.
func parallelFor(n, workers int, fn func(int)) {
	if n <= 0 {
		return
	}
	// One task is the common single-file edit: running it on a fresh goroutine
	// costs more in scheduler wakeups than the work itself.
	if n == 1 || workers <= 1 {
		fn(0)
		return
	}
	if workers >= n {
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { fn(i) })
		}
		wg.Wait()
		return
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	jobs := make(chan int)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range jobs {
				fn(i)
			}
		}()
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}
