// Package contextprune trims request-only copies of old tool traffic before
// inference. It never changes stored history.
//
// Two strategies run: duplicate read-only tool calls keep only their latest
// output, and arguments of old failed calls are replaced with a short marker
// while the error stays readable. Both are gated so a prune never becomes a
// net cost: the prompt must be large, the saving must justify invalidating the
// cached prefix after the first changed message, and runs are spaced apart.
package contextprune

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/optimization"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/setting"
)

// Defaults are conservative on purpose. Prompt caching bills a full rewrite
// from the first changed message, so pruning early content usually costs more
// than it saves until the conversation is long and the removed blocks are a
// large share of what follows them.
const (
	DefaultProtectTurns    = 4
	DefaultPurgeErrorTurns = 4
	DefaultMinPromptRatio  = 0.35
	DefaultHighWaterRatio  = 0.75
	DefaultMinSavingRatio  = 0.5
	DefaultCooldownTurns   = 3
	minSavedTokens         = 200
	minErrorInputBytes     = 256
	// minStaleOutputChars is the size above which an old result is worth
	// removing at the high-water mark: below it the marker and the lost
	// context cost more than the bytes.
	minStaleOutputChars = 4_000
)

const (
	duplicateOutput  = "[output removed: duplicate of a later %s call; the latest output is kept]"
	staleOutput      = "[output removed: old %s result; replay the call if you need it again]"
	prunedErrorInput = `{"note":"arguments removed after the call failed"}`
)

// protectedTools are never pruned by either strategy. They carry decisions,
// edits, or delegated results that later turns rely on verbatim.
var protectedTools = map[string]bool{
	"Agent": true, "SendMessage": true,
	"AskUserQuestion": true,
	"Edit":            true, "Write": true,
	"Skill":      true,
	"TaskCreate": true, "TaskGet": true, "TaskUpdate": true,
	"TodoWrite": true, "TodoRead": true,
	"compress": true, "batch": true, "plan_enter": true, "plan_exit": true,
}

// idempotentTools can be replayed without changing state, so keeping the latest
// output loses nothing but a stale copy of the same answer.
var idempotentTools = map[string]bool{
	"Read": true, "WebFetch": true, "WebSearch": true,
}

var shellTools = map[string]bool{"Bash": true, "Fish": true, "PowerShell": true}

// inputProtected names tools whose arguments must survive a failed call:
// user-authored prompts and delegated instructions carry meaning the error
// text does not repeat. Edit and Write are not here; a failed payload is
// exactly what should not stay in the prompt once the error is clear.
var inputProtected = map[string]bool{
	"Agent": true, "SendMessage": true, "AskUserQuestion": true,
	"Skill": true,
}

// Options tunes one Pruner. DefaultOptions carries the shipped values; a zero
// value disables every protection and is meant only for tests.
type Options struct {
	// Enabled is read for every request, so a live settings change applies
	// without rebuilding the agent. Nil means enabled.
	Enabled func() bool
	// ProtectTurns keeps the newest N user turns, including the current one.
	ProtectTurns int
	// PurgeErrorTurns is the minimum age of a failed call before its arguments
	// may be removed. The error output itself is always kept.
	PurgeErrorTurns int
	// MinPromptRatio is the share of the prompt budget that must be in use
	// before a new prune runs.
	MinPromptRatio float64
	// HighWaterRatio allows one maintenance pass mid-turn when the prompt is
	// this close to the budget. The turn boundary normally opens the window.
	// It sits below 1 so a pass can run before compaction claims the history.
	HighWaterRatio float64
	// MinSavingRatio is the saving required against the tokens after the first
	// changed message: the prefix a provider must cache again.
	MinSavingRatio float64
	// CooldownTurns spaces automatic passes, so one conversation does not pay a
	// cache rewrite on every user turn.
	CooldownTurns int
	// ProtectReadPath keeps a Read result whose path satisfies it. Plan files
	// are the case: the executor must see the approved plan verbatim. Nil
	// protects nothing.
	ProtectReadPath func(path string) bool
}

// DefaultOptions returns the shipped policy.
func DefaultOptions() Options {
	return Options{
		Enabled:         func() bool { return true },
		ProtectTurns:    DefaultProtectTurns,
		PurgeErrorTurns: DefaultPurgeErrorTurns,
		MinPromptRatio:  DefaultMinPromptRatio,
		HighWaterRatio:  DefaultHighWaterRatio,
		MinSavingRatio:  DefaultMinSavingRatio,
		CooldownTurns:   DefaultCooldownTurns,
	}
}

// Pruner remembers which calls were pruned so the decision stays stable across
// requests. Its zero value is not usable; call New.
type Pruner struct {
	mu sync.Mutex

	opts Options

	prunedOutputs map[string]string // tool call ID -> replacement
	prunedInputs  map[string]bool   // tool call ID -> arguments replaced

	lastUserID  string
	lastTurn    int
	lastRunTurn int
	ran         bool
}

// New returns a Pruner. Nil Enabled means always on.
func New(opts Options) *Pruner {
	if opts.Enabled == nil {
		opts.Enabled = func() bool { return true }
	}
	return &Pruner{
		opts:          opts,
		prunedOutputs: map[string]string{},
		prunedInputs:  map[string]bool{},
	}
}

// Apply returns a request-only copy of msgs with old tool traffic trimmed.
// Stored messages and their blocks are never modified.
func (p *Pruner) Apply(msgs []core.Message, budget int) []core.Message {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.opts.Enabled() {
		p.prunedOutputs = map[string]string{}
		p.prunedInputs = map[string]bool{}
		return msgs
	}
	if len(msgs) == 0 {
		return msgs
	}

	calls, outputs, currentTurn, lastUserID := index(msgs)

	out := msgs
	// Prior decisions always apply, even when no new pass runs: a later request
	// must not silently restore bytes the conversation already replaced.
	if len(p.prunedOutputs) > 0 || len(p.prunedInputs) > 0 {
		out = apply(out, p.frozen(calls))
	}

	// A compaction replaces the chain, so the turn counter can move backwards.
	// Forget the cooldown with it; the new chain has paid no rewrite yet.
	if currentTurn < p.lastTurn {
		p.ran, p.lastRunTurn = false, 0
	}
	newTurn := lastUserID != "" && lastUserID != p.lastUserID
	if !newTurn && currentTurn > p.lastTurn {
		newTurn = true
	}
	p.lastUserID, p.lastTurn = lastUserID, currentTurn

	if budget <= 0 {
		return out
	}
	prompt := tokens(out)
	urgent := p.opts.HighWaterRatio > 0 && float64(prompt) >= p.opts.HighWaterRatio*float64(budget)
	window := newTurn || urgent
	if !window || float64(prompt) < p.opts.MinPromptRatio*float64(budget) {
		return out
	}
	// A high-water pass ignores the cooldown: the prompt is close to compaction,
	// which costs the whole history, so waiting for the next user turn would
	// lose more than the cache rewrite.
	if p.ran && !urgent && currentTurn-p.lastRunTurn < p.opts.CooldownTurns {
		return out
	}

	plan := p.plan(calls, outputs, currentTurn, urgent)
	if plan.empty() {
		return out
	}
	pruned := apply(out, plan)
	saved := prompt - tokens(pruned)
	invalidated := tokens(out[plan.earliest:])
	// At high water the alternative is compaction, which rewrites the whole
	// history and loses far more than the cache prefix, so an urgent pass
	// takes any worthwhile saving.
	if saved < minSavedTokens || (!urgent && float64(saved) < p.opts.MinSavingRatio*float64(invalidated)) {
		return out
	}
	for id, replacement := range plan.outputs {
		p.prunedOutputs[id] = replacement
	}
	for id := range plan.inputs {
		p.prunedInputs[id] = true
	}
	p.ran = true
	p.lastRunTurn = currentTurn
	optimization.AddContextTokensSaved(saved)
	return pruned
}

// frozen rebuilds the plan from earlier passes, dropping IDs the active
// conversation no longer contains (for example after compaction).
func (p *Pruner) frozen(calls map[string]callMeta) plan {
	pl := plan{outputs: map[string]string{}, inputs: map[string]bool{}}
	for id, replacement := range p.prunedOutputs {
		if _, ok := calls[id]; ok {
			pl.outputs[id] = replacement
		} else {
			delete(p.prunedOutputs, id)
		}
	}
	for id := range p.prunedInputs {
		if _, ok := calls[id]; ok {
			pl.inputs[id] = true
		} else {
			delete(p.prunedInputs, id)
		}
	}
	return pl
}

// plan chooses new candidates. It does not check the cache or prompt gate; the
// caller prices the whole batch once, so one invalidation covers every change.
func (p *Pruner) plan(calls map[string]callMeta, outputs []outputMeta, currentTurn int, urgent bool) plan {
	pl := newPlan(len(calls))
	groups := map[string][]outputMeta{}
	var signatures []string

	for _, out := range outputs {
		if _, done := p.prunedOutputs[out.callID]; done {
			continue
		}
		meta, ok := calls[out.callID]
		if !ok || !out.prunable || out.isError {
			// Errors stay readable: a failed read may be the last observation
			// before a file changed, and its text is what tells the model why.
			continue
		}
		if protectedTools[meta.call.Name] || !idempotent(meta.call.Name, meta.call.Input) || protectedRead(meta, p.opts.ProtectReadPath) {
			continue
		}
		sig := signature(meta.call.Name, meta.call.Input)
		if _, seen := groups[sig]; !seen {
			signatures = append(signatures, sig)
		}
		groups[sig] = append(groups[sig], out)
	}
	for _, sig := range signatures {
		group := groups[sig]
		if len(group) < 2 {
			continue
		}
		// The slice is in conversation order; the last occurrence is the one a
		// later turn can still use, even when it sits inside the protected
		// window. Only the older copies are candidates.
		for _, out := range group[:len(group)-1] {
			if protectedAge(currentTurn, out.turn, p.opts.ProtectTurns) {
				continue
			}
			meta := calls[out.callID]
			pl.outputs[out.callID] = fmt.Sprintf(duplicateOutput, meta.call.Name)
			pl.touch(meta.msgIndex)
		}
	}

	// At high water, dropping an old large result the model can replay buys
	// room that compaction would otherwise take. Only replayable tools and
	// outputs big enough for the marker to pay for itself qualify; of the
	// protected turns, only the current one stays off limits, because a long
	// single-task session may keep all of its work inside one user turn.
	urgentProtectTurns := min(p.opts.ProtectTurns, 1)
	if urgent {
		for _, out := range outputs {
			if out.callID == "" || out.isError || !out.prunable || out.chars < minStaleOutputChars {
				continue
			}
			if _, done := p.prunedOutputs[out.callID]; done {
				continue
			}
			if _, dup := pl.outputs[out.callID]; dup {
				continue
			}
			meta, ok := calls[out.callID]
			if !ok || protectedTools[meta.call.Name] || !idempotent(meta.call.Name, meta.call.Input) || protectedRead(meta, p.opts.ProtectReadPath) {
				continue
			}
			if protectedAge(currentTurn, out.turn, urgentProtectTurns) {
				continue
			}
			pl.outputs[out.callID] = fmt.Sprintf(staleOutput, meta.call.Name)
			pl.touch(meta.msgIndex)
		}
	}

	for _, out := range outputs {
		if out.callID == "" || !out.isError || p.prunedInputs[out.callID] {
			continue
		}
		meta, ok := calls[out.callID]
		if !ok || inputProtected[meta.call.Name] {
			continue
		}
		if protectedAge(currentTurn, out.turn, p.opts.PurgeErrorTurns) || len(meta.call.Input) < minErrorInputBytes {
			continue
		}
		pl.inputs[out.callID] = true
		pl.touch(meta.msgIndex)
	}
	return pl
}

type callMeta struct {
	call     ai.ToolCall
	msgIndex int
	turn     int
}

// protectedRead reports whether a Read result must survive pruning because its
// path is protected.
func protectedRead(meta callMeta, protect func(string) bool) bool {
	if protect == nil || meta.call.Name != "Read" {
		return false
	}
	return protect(resource.StripSelectors(readPath(meta.call.Input)))
}

// readPath extracts a Read call's file_path. A malformed input protects
// nothing.
func readPath(input string) string {
	var args struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal([]byte(input), &args) != nil {
		return ""
	}
	return args.FilePath
}

type outputMeta struct {
	callID   string
	turn     int
	isError  bool
	prunable bool
	chars    int
	msgIndex int
}

// index pairs calls with their results and numbers user turns. A tool result
// belongs to the turn of the user message before it.
func index(msgs []core.Message) (map[string]callMeta, []outputMeta, int, string) {
	calls := map[string]callMeta{}
	var outputs []outputMeta
	turn := -1
	lastUserID := ""
	for i, msg := range msgs {
		if msg.Role == ai.RoleUser && len(msg.ToolResults()) == 0 {
			turn++
			lastUserID = msg.ID
		}
		t := max(turn, 0)
		for _, block := range msg.Content {
			if block.ToolCall != nil {
				calls[block.ToolCall.ID] = callMeta{call: *block.ToolCall, msgIndex: i, turn: t}
			}
			if block.ToolResult != nil && block.ToolResult.ToolCallID != "" {
				outputs = append(outputs, outputMeta{
					callID:   block.ToolResult.ToolCallID,
					turn:     t,
					isError:  block.ToolResult.IsError,
					prunable: textOnly(block.ToolResult.Content),
					chars:    len(block.ToolResult.Content.Text()),
					msgIndex: i,
				})
			}
		}
	}
	return calls, outputs, max(turn, 0), lastUserID
}

// idempotent reports whether replaying the call with the same arguments cannot
// change state. Shell calls use the same read-only classifier that lets a
// command skip approval; a macro counts only when every step qualifies.
func idempotent(name, input string) bool {
	if idempotentTools[name] {
		return true
	}
	if !shellTools[name] {
		return false
	}
	var args struct {
		Command       *string    `json:"command"`
		Steps         [][]string `json:"steps"`
		ExecutionMode *string    `json:"execution_mode"`
	}
	if json.Unmarshal([]byte(input), &args) != nil {
		return false
	}
	if args.ExecutionMode != nil && *args.ExecutionMode != "" && *args.ExecutionMode != "foreground" {
		return false
	}
	if args.Command != nil {
		return readOnlyForPrune(name, *args.Command)
	}
	if len(args.Steps) == 0 {
		return false
	}
	for _, group := range args.Steps {
		for _, command := range group {
			if !readOnlyForPrune(name, command) {
				return false
			}
		}
	}
	return true
}

// readOnlyForPrune classifies a command for pruning, not for approval. Pruning
// replays nothing, so a command only has to match the fail-open read-only
// classifier; fish chaining words and the operators fish spells differently stay
// rejected, because the Bash pattern list does not read fish syntax.
func readOnlyForPrune(name, command string) bool {
	if name != "Fish" {
		return setting.IsReadOnlyShellCommand(name, command)
	}
	for _, word := range strings.Fields(command) {
		switch word {
		case "and", "or", "not":
			return false
		}
	}
	for i := 0; i < len(command); i++ {
		switch command[i] {
		case '$', '`', '(', ')', ';', '&', '<', '>', '\\', '{', '}', '[', ']', '!', '~', '^':
			return false
		}
	}
	return setting.IsReadOnlyBashCommand(command)
}

// signature canonicalizes the arguments so key order and whitespace do not
// hide a duplicate. encoding/json sorts map keys. A shell call keeps only the
// command shape: its description and timeout are display or deadline details,
// not what identifies the work two calls repeat.
func signature(name, input string) string {
	var value any
	if json.Unmarshal([]byte(input), &value) == nil {
		if obj, ok := value.(map[string]any); ok && shellTools[name] {
			value = map[string]any{"command": obj["command"], "steps": obj["steps"]}
		}
		if encoded, err := json.Marshal(value); err == nil {
			return name + "\x00" + string(encoded)
		}
	}
	return name + "\x00" + strings.TrimSpace(input)
}

func textOnly(content ai.Content) bool {
	for _, block := range content {
		if block.Type != ai.BlockText || block.Image != nil {
			return false
		}
	}
	return true
}

type plan struct {
	outputs  map[string]string
	inputs   map[string]bool
	earliest int
}

func newPlan(messageCount int) plan {
	return plan{outputs: map[string]string{}, inputs: map[string]bool{}, earliest: messageCount}
}

func (p plan) empty() bool { return len(p.outputs) == 0 && len(p.inputs) == 0 }

func (p *plan) touch(index int) {
	if index < p.earliest {
		p.earliest = index
	}
}

// apply copies only the messages it changes; strings and image bytes stay
// shared. A request that applies a frozen plan therefore pays for the pruned
// blocks, not for the whole conversation.
func apply(msgs []core.Message, pl plan) []core.Message {
	if pl.empty() {
		return msgs
	}
	out := make([]core.Message, len(msgs))
	copy(out, msgs)
	cloned := make([]bool, len(msgs))
	for i := range out {
		for j := range out[i].Content {
			block := out[i].Content[j]
			replacement := ""
			switch {
			case block.ToolResult != nil:
				replacement = pl.outputs[block.ToolResult.ToolCallID]
				if replacement == "" {
					continue
				}
			case block.ToolCall != nil && pl.inputs[block.ToolCall.ID]:
				replacement = prunedErrorInput
			default:
				continue
			}
			if !cloned[i] {
				out[i].Content = out[i].Content.Clone()
				cloned[i] = true
			}
			if out[i].Content[j].ToolResult != nil {
				out[i].Content[j].ToolResult.Content = ai.TextContent(replacement)
			} else {
				out[i].Content[j].ToolCall.Input = replacement
			}
		}
	}
	return out
}

// protectedAge reports whether a result is newer than the configured window.
// Zero disables protection, which keeps the option useful to a caller that
// wants an aggressive pass; the shipped default keeps the current turn plus
// the three before it.
func protectedAge(currentTurn, resultTurn, turns int) bool {
	return turns > 0 && currentTurn-resultTurn < turns
}

func tokens(msgs []core.Message) int {
	return (&ai.Request{Messages: msgs}).EstimateTokens()
}
