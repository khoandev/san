package contextprune

import (
	"strings"
	"testing"

	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/core"
)

const bigOutput = "this output is deliberately long enough to matter for the saving gate. " // repeated below

func userMsg(id, text string) core.Message {
	return core.Message{ID: id, Role: ai.RoleUser, Content: ai.TextContent(text)}
}

func assistantMsg(id string, calls ...ai.ToolCall) core.Message {
	content := make(ai.Content, 0, len(calls))
	for _, call := range calls {
		content = append(content, ai.ToolCallBlock(call))
	}
	return core.Message{ID: id, Role: ai.RoleAssistant, Content: content}
}

func resultMsg(id, callID, name, text string, isError bool) core.Message {
	return core.Message{
		ID:   id,
		Role: ai.RoleUser,
		Content: ai.Content{ai.ToolResultBlock(ai.ToolResult{
			ToolCallID: callID,
			ToolName:   name,
			Content:    ai.TextContent(text),
			IsError:    isError,
		})},
	}
}

func bigText(multiplier int) string {
	return strings.Repeat(bigOutput, multiplier)
}

func testOptions() Options {
	opts := DefaultOptions()
	opts.ProtectTurns = 0
	opts.MinPromptRatio = 0
	opts.HighWaterRatio = 0
	opts.MinSavingRatio = 0
	opts.CooldownTurns = 0
	return opts
}

func duplicateConversation() []core.Message {
	return []core.Message{
		userMsg("u1", "first"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"same.go"}`}),
		resultMsg("r1", "c1", "Read", bigText(16), false),

		userMsg("u2", "second"),
		assistantMsg("a2", ai.ToolCall{ID: "c2", Name: "Read", Input: `{"filePath":"same.go"}`}),
		resultMsg("r2", "c2", "Read", bigText(16), false),

		userMsg("u3", "third"),
		assistantMsg("a3", ai.ToolCall{ID: "c3", Name: "Read", Input: `{"filePath":"same.go"}`}),
		resultMsg("r3", "c3", "Read", bigText(16), false),
	}
}

func TestDeduplicationKeepsLatestOutput(t *testing.T) {
	msgs := duplicateConversation()
	out := New(testOptions()).Apply(msgs, 1_000_000)

	if len(out) != len(msgs) {
		t.Fatalf("message count = %d, want %d", len(out), len(msgs))
	}
	for _, i := range []int{2, 5} {
		if got := out[i].ToolResults()[0].Text(); !strings.Contains(got, "duplicate of a later Read call") {
			t.Errorf("result %d = %q, want duplicate placeholder", i, got)
		}
	}
	if got := out[8].ToolResults()[0].Text(); got != bigText(16) {
		t.Errorf("latest result changed: %q", got)
	}
	if got := msgs[2].ToolResults()[0].Text(); got != bigText(16) {
		t.Errorf("stored history mutated: %q", got)
	}
}

// planConversation holds two reads of the same plan file and two reads of a
// working-tree file, so both prune strategies have a candidate.
func planConversation(multiplier int) []core.Message {
	return []core.Message{
		userMsg("u1", "first"),
		assistantMsg("a1", ai.ToolCall{ID: "p1", Name: "Read", Input: `{"file_path":"/plans/ship-plan.md"}`}),
		resultMsg("r1", "p1", "Read", bigText(multiplier), false),
		assistantMsg("a2", ai.ToolCall{ID: "p2", Name: "Read", Input: `{"file_path":"/plans/ship-plan.md"}`}),
		resultMsg("r2", "p2", "Read", bigText(multiplier), false),

		userMsg("u2", "second"),
		assistantMsg("a3", ai.ToolCall{ID: "w1", Name: "Read", Input: `{"file_path":"main.go"}`}),
		resultMsg("r3", "w1", "Read", bigText(multiplier), false),
	}
}

func TestPlanFileReadsSurvivePruning(t *testing.T) {
	isPlan := func(path string) bool { return strings.HasPrefix(path, "/plans/") }

	// Duplicate strategy: the older plan read would normally be replaced.
	opts := testOptions()
	opts.ProtectReadPath = isPlan
	out := New(opts).Apply(planConversation(16), 1_000_000)
	for _, i := range []int{2, 4} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(16) {
			t.Errorf("plan result %d was pruned: %q", i, got)
		}
	}

	// High-water strategy: a large old result is dropped unless protected.
	urgent := testOptions()
	urgent.HighWaterRatio = 0.1
	urgent.ProtectReadPath = isPlan
	out = New(urgent).Apply(planConversation(100), 100)
	for _, i := range []int{2, 4} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(100) {
			t.Errorf("plan result %d was pruned at high water: %q", i, got)
		}
	}
	if got := out[7].ToolResults()[0].Text(); !strings.Contains(got, "output removed") {
		t.Errorf("non-plan result survived: %q", got)
	}

	// Without the matcher the same conversation still prunes.
	unprotected := New(testOptions()).Apply(planConversation(16), 1_000_000)
	if got := unprotected[2].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Errorf("non-plan duplicate was not pruned: %q", got)
	}
}

// TestPlanURIReadsSurvivePruning guards the plan:// spelling: the runtime
// resolves the slug before checking containment, so a scheme read stays in
// view exactly like its <plans dir>/<slug>-plan.md path.
func TestPlanURIReadsSurvivePruning(t *testing.T) {
	opts := testOptions()
	opts.ProtectReadPath = func(path string) bool {
		if slug, ok := strings.CutPrefix(path, "plan://"); ok {
			path = "/plans/" + slug + "-plan.md"
		}
		return strings.HasPrefix(path, "/plans/")
	}
	msgs := []core.Message{
		userMsg("u1", "first"),
		assistantMsg("a1", ai.ToolCall{ID: "p1", Name: "Read", Input: `{"file_path":"plan://ship"}`}),
		resultMsg("r1", "p1", "Read", bigText(16), false),
		assistantMsg("a2", ai.ToolCall{ID: "p2", Name: "Read", Input: `{"file_path":"plan://ship"}`}),
		resultMsg("r2", "p2", "Read", bigText(16), false),
		userMsg("u2", "second"),
		assistantMsg("a3", ai.ToolCall{ID: "w1", Name: "Read", Input: `{"file_path":"main.go"}`}),
		resultMsg("r3", "w1", "Read", bigText(16), false),
		assistantMsg("a4", ai.ToolCall{ID: "w2", Name: "Read", Input: `{"file_path":"main.go"}`}),
		resultMsg("r4", "w2", "Read", bigText(16), false),
	}

	out := New(opts).Apply(msgs, 1_000_000)
	for _, i := range []int{2, 4} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(16) {
			t.Errorf("plan:// result %d was pruned: %q", i, got)
		}
	}
	if got := out[7].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Errorf("non-plan duplicate was not pruned: %q", got)
	}
	if got := out[9].ToolResults()[0].Text(); got != bigText(16) {
		t.Errorf("latest non-plan result changed: %q", got)
	}
}

// TestPlanURISelectorReadsSurvivePruning keeps a protected plan read that
// carries a selector: the protector sees the selector-free spelling.
func TestPlanURISelectorReadsSurvivePruning(t *testing.T) {
	opts := testOptions()
	opts.ProtectReadPath = func(path string) bool {
		if slug, ok := strings.CutPrefix(path, "plan://"); ok {
			path = "/plans/" + slug + "-plan.md"
		}
		return strings.HasPrefix(path, "/plans/")
	}
	msgs := []core.Message{
		userMsg("u1", "first"),
		assistantMsg("a1", ai.ToolCall{ID: "p1", Name: "Read", Input: `{"file_path":"plan://ship?ifVersion=1-2"}`}),
		resultMsg("r1", "p1", "Read", bigText(16), false),
		assistantMsg("a2", ai.ToolCall{ID: "p2", Name: "Read", Input: `{"file_path":"plan://ship?ifVersion=1-2"}`}),
		resultMsg("r2", "p2", "Read", bigText(16), false),
	}

	out := New(opts).Apply(msgs, 1_000_000)
	for _, i := range []int{2, 4} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(16) {
			t.Errorf("plan://?ifVersion result %d was pruned: %q", i, got)
		}
	}
}

func TestDecisionsStayStableAcrossRequests(t *testing.T) {
	msgs := duplicateConversation()
	pruner := New(testOptions())
	first := pruner.Apply(msgs, 1_000_000)

	second := pruner.Apply(msgs, 0) // no new pass; frozen decisions still apply

	if got := second[2].ToolResults()[0].Text(); got != first[2].ToolResults()[0].Text() {
		t.Fatalf("frozen placeholder changed: %q", got)
	}
	if got := second[2].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Fatalf("earlier prune was not replayed: %q", got)
	}
}

func TestProtectsRecentTurns(t *testing.T) {
	msgs := duplicateConversation()
	opts := testOptions()
	opts.ProtectTurns = 2
	out := New(opts).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Error("a result older than the protected window should be pruned")
	}
	for _, i := range []int{5, 8} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(16) {
			t.Errorf("result %d in protected turns was pruned", i)
		}
	}
}

func TestOnlyIdempotentCallsAreDeduplicated(t *testing.T) {
	cases := []struct {
		name string
		call ai.ToolCall
		want bool
	}{
		{"read", ai.ToolCall{ID: "c", Name: "Read", Input: `{"filePath":"x"}`}, true},
		{"read-only shell", ai.ToolCall{ID: "c", Name: "Bash", Input: `{"command":"git status"}`}, true},
		{"mutating shell", ai.ToolCall{ID: "c", Name: "Bash", Input: `{"command":"rm -rf build"}`}, false},
		{"read-only macro", ai.ToolCall{ID: "c", Name: "Bash", Input: `{"steps":[["git status"],["git diff"]]}`}, true},
		{"macro with mutation", ai.ToolCall{ID: "c", Name: "Bash", Input: `{"steps":[["git status"],["rm -rf build"]]}`}, false},
		{"background read", ai.ToolCall{ID: "c", Name: "Bash", Input: `{"command":"git status","execution_mode":"background_job"}`}, false},
		{"fish pipeline", ai.ToolCall{ID: "c", Name: "Fish", Input: `{"command":"rg -n \"x\" internal | head -20"}`}, true},
		{"fish redirect", ai.ToolCall{ID: "c", Name: "Fish", Input: `{"command":"go test ./... > /tmp/out"}`}, false},
		{"fish chain", ai.ToolCall{ID: "c", Name: "Fish", Input: `{"command":"git status; git diff"}`}, false},
		{"fish read-only macro", ai.ToolCall{ID: "c", Name: "Fish", Input: `{"steps":[["ls -la","git status"]]}`}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := idempotent(tc.call.Name, tc.call.Input); got != tc.want {
				t.Fatalf("idempotent(%s, %s) = %v, want %v", tc.call.Name, tc.call.Input, got, tc.want)
			}
		})
	}

	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "e1", Name: "Edit", Input: `{"sections":"same"}`}),
		resultMsg("r1", "e1", "Edit", bigText(16), false),
		userMsg("u2", "two"),
		assistantMsg("a2", ai.ToolCall{ID: "e2", Name: "Edit", Input: `{"sections":"same"}`}),
		resultMsg("r2", "e2", "Edit", bigText(16), false),
	}
	for i, got := range New(testOptions()).Apply(msgs, 1_000_000) {
		if got.ToolResults() != nil && got.ToolResults()[0].Text() != bigText(16) {
			t.Fatalf("message %d: protected Edit result was pruned", i)
		}
	}
}

func TestFailedDuplicateDoesNotHideTheLastSuccess(t *testing.T) {
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"x"}`}),
		resultMsg("r1", "c1", "Read", "old but valid contents", false),
		userMsg("u2", "two"),
		assistantMsg("a2", ai.ToolCall{ID: "c2", Name: "Read", Input: `{"filePath":"x"}`}),
		resultMsg("r2", "c2", "Read", "file not found", true),
	}
	out := New(testOptions()).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); got != "old but valid contents" {
		t.Fatalf("successful output was hidden behind a later error: %q", got)
	}
	if got := out[5].ToolResults()[0].Text(); got != "file not found" {
		t.Fatalf("error output changed: %q", got)
	}
}

func TestPurgeOldErrorArguments(t *testing.T) {
	input := `{"sections":"` + strings.Repeat("x", 1200) + `"}`
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "e1", Name: "Edit", Input: input}),
		resultMsg("r1", "e1", "Edit", "no match", true),
		userMsg("u2", "two"),
		userMsg("u3", "three"),
		userMsg("u4", "four"),
		userMsg("u5", "five"),
	}
	out := New(testOptions()).Apply(msgs, 1_000_000)

	if got := out[1].ToolCalls()[0].Input; got != prunedErrorInput {
		t.Fatalf("failed call input = %q, want the short marker", got)
	}
	if got := out[2].ToolResults()[0].Text(); got != "no match" || !out[2].ToolResults()[0].IsError {
		t.Fatalf("error result changed: %+v", out[2].ToolResults()[0])
	}

	young := msgs[:3]
	for _, got := range New(testOptions()).Apply(young, 1_000_000) {
		if calls := got.ToolCalls(); len(calls) > 0 && calls[0].Input != input {
			t.Fatal("young error input was pruned")
		}
	}
}

func TestCacheGateSkipsSmallSavingAgainstLongPrefix(t *testing.T) {
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"x"}`}),
		resultMsg("r1", "c1", "Read", bigText(16), false),
		userMsg("u2", "two"),
		assistantMsg("a2", ai.ToolCall{ID: "c2", Name: "Read", Input: `{"filePath":"x"}`}),
		resultMsg("r2", "c2", "Read", bigText(16), false),
		userMsg("u3", strings.Repeat("later context ", 20_000)),
	}
	opts := testOptions()
	opts.MinSavingRatio = 0.9
	out := New(opts).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); got != bigText(16) {
		t.Fatal("small saving invalidated a long cached prefix")
	}

	opts.MinSavingRatio = 0
	out = New(opts).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Fatal("saving above the gate should prune")
	}
}

func TestNoBudgetMeansNoNewPruning(t *testing.T) {
	msgs := duplicateConversation()
	out := New(testOptions()).Apply(msgs, 0)
	for _, i := range []int{2, 5, 8} {
		if got := out[i].ToolResults()[0].Text(); got != bigText(16) {
			t.Fatalf("result %d pruned without a known budget", i)
		}
	}
}

func TestCanonicalArgumentsFindDuplicates(t *testing.T) {
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"x","limit":10}`}),
		resultMsg("r1", "c1", "Read", bigText(16), false),
		userMsg("u2", "two"),
		assistantMsg("a2", ai.ToolCall{ID: "c2", Name: "Read", Input: `{ "limit" : 10, "filePath" : "x" }`}),
		resultMsg("r2", "c2", "Read", bigText(16), false),
	}
	out := New(testOptions()).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "duplicate") {
		t.Fatal("differently formatted arguments were not recognized as duplicates")
	}
}

func TestImageResultsAreNotPruned(t *testing.T) {
	image := ai.ImageBlock(ai.Image{MediaType: "image/png", Data: "AAAA"})
	result := func(id, callID string) core.Message {
		return core.Message{ID: id, Role: ai.RoleUser, Content: ai.Content{ai.ToolResultBlock(ai.ToolResult{
			ToolCallID: callID, ToolName: "Read", Content: ai.Content{image},
		})}}
	}
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"x"}`}),
		result("r1", "c1"),
		userMsg("u2", "two"),
		assistantMsg("a2", ai.ToolCall{ID: "c2", Name: "Read", Input: `{"filePath":"x"}`}),
		result("r2", "c2"),
	}
	out := New(testOptions()).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Content; len(got) != 1 || got[0].Type != ai.BlockImage {
		t.Fatal("an image result was replaced by text")
	}
}

func TestStaleOutputIsOnlyTrimmedAtHighWater(t *testing.T) {
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"big.go"}`}),
		resultMsg("r1", "c1", "Read", bigText(100), false),
		userMsg("u2", "two"),
		userMsg("u3", "three"),
		userMsg("u4", "four"),
		userMsg("u5", "five"),
		userMsg("u6", "six"),
	}
	opts := testOptions()
	opts.HighWaterRatio = 0.9

	// Room to spare: the old result stays, because a rewrite would cost more.
	out := New(opts).Apply(msgs, 1_000_000)
	if got := out[2].ToolResults()[0].Text(); got != bigText(100) {
		t.Fatal("stale output trimmed while the prompt had room")
	}

	// High water: the alternative is compaction, so the result is dropped.
	out = New(opts).Apply(msgs, 1)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "old Read result") {
		t.Fatalf("stale output kept at high water: %q", got)
	}
	if got := msgs[2].ToolResults()[0].Text(); got != bigText(100) {
		t.Fatal("stored history mutated")
	}
}

func TestStaleTrimSkipsSmallAndMutatingOutputs(t *testing.T) {
	cases := []struct {
		name string
		call ai.ToolCall
		text string
	}{
		{"small output", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"x"}`}, bigText(10)},
		{"mutating shell", ai.ToolCall{ID: "c1", Name: "Bash", Input: `{"command":"rm -rf build"}`}, bigText(100)},
		{"protected edit", ai.ToolCall{ID: "c1", Name: "Edit", Input: `{"filePath":"x"}`}, bigText(100)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msgs := []core.Message{
				userMsg("u1", "one"),
				assistantMsg("a1", tc.call),
				resultMsg("r1", "c1", tc.call.Name, tc.text, false),
				userMsg("u2", "two"),
				userMsg("u3", "three"),
			}
			opts := testOptions()
			opts.HighWaterRatio = 0.9
			out := New(opts).Apply(msgs, 1)
			if got := out[2].ToolResults()[0].Text(); got != tc.text {
				t.Fatalf("output was trimmed: %q", got)
			}
		})
	}
}

func TestDisabledRestoresFullContent(t *testing.T) {
	msgs := duplicateConversation()
	opts := testOptions()
	enabled := true
	opts.Enabled = func() bool { return enabled }
	pruner := New(opts)
	pruned := pruner.Apply(msgs, 1_000_000)
	if !strings.Contains(pruned[2].ToolResults()[0].Text(), "duplicate") {
		t.Fatal("setup: expected a prune")
	}

	enabled = false
	restored := pruner.Apply(msgs, 1_000_000)
	if got := restored[2].ToolResults()[0].Text(); got != bigText(16) {
		t.Fatal("turning pruning off must send the full content again")
	}
}

func TestHighWaterTrimsStaleOutputInsideProtectedTurns(t *testing.T) {
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"big.go"}`}),
		resultMsg("r1", "c1", "Read", bigText(100), false),
		userMsg("u2", "two"),
		userMsg("u3", "three"), // current turn; c1 sits two turns back and is protected
	}
	opts := DefaultOptions()
	opts.MinPromptRatio = 0
	opts.MinSavingRatio = 1 // proves the urgent pass skips the cache ratio
	out := New(opts).Apply(msgs, 1)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "old Read result") {
		t.Fatalf("high water kept a stale output inside the protected turns: %q", got)
	}
}

func TestHighWaterIgnoresCooldown(t *testing.T) {
	opts := DefaultOptions()
	opts.MinPromptRatio = 0
	pruner := New(opts)
	// A pass already ran this turn; a normal pass would wait for the cooldown.
	pruner.ran = true
	pruner.lastRunTurn = 2
	msgs := []core.Message{
		userMsg("u1", "one"),
		assistantMsg("a1", ai.ToolCall{ID: "c1", Name: "Read", Input: `{"filePath":"big.go"}`}),
		resultMsg("r1", "c1", "Read", bigText(100), false),
		userMsg("u2", "two"),
		userMsg("u3", "three"),
	}
	out := pruner.Apply(msgs, 1)
	if got := out[2].ToolResults()[0].Text(); !strings.Contains(got, "old Read result") {
		t.Fatalf("cooldown blocked a high-water pass: %q", got)
	}
}
