// Root bubbletea model. Holds the four event sources (user input, system
// triggers, agent outbox, main-loop notices), the env state, and the
// appFeatures struct. Init batches the initial commands (MCP autoconnect, cron +
// async-hook tickers, optional initial prompt).
//
// All the model's *behavior* lives in sibling files:
//
//	model_lifecycle.go     construction + run-option application + task
//	                       lifecycle wiring + SessionEnd shutdown
//	model_session.go       session save/load + per-session task storage
//	model_scrollback.go    rendering committed messages to terminal output
//	model_agent_events.go  chat.UI callbacks for agent events
//	                       outbox pump
//	model_compact.go       conversation compaction (auto + /compact)
//	model_tool_effects.go  side effects from tool calls (cwd, files, agent
//	                       launches, oversized-output persistence)
//	model_workspace.go     cwd/file change reactions + FileWatcher setup
//	model_turn_queue.go    inbox drain + prompt injection at turn end +
//	                       stop-hook gate before persistence
//	model_subfeatures.go   deps builders for sub-features
//	model_actions.go       persona switch (hot-patch prompt parts + skills)
package tui

import (
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/app/tui/input"
	"github.com/genai-io/san/internal/core"
	agentruntime "github.com/genai-io/san/internal/runtime"
	"github.com/genai-io/san/internal/session"
	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/tool/reviewskill"
)

const defaultWidth = 80

type model struct {
	flowMain          *flowMainBridge
	flowMainRequest   *flowMainRequest
	flowDraft         *flowDraftRequest
	pendingCompaction *pendingCompaction
	pendingStopHook   *pendingStopHook // current idle decision; invalidated by input, cancellation or teardown
	agentSession      *session.Session // opened writer captured when the selected runtime started
	workerMu          *sync.Mutex      // shared across render copies; initialized when task callbacks are wired
	// pendingMessages retains input until the agent accepts it.
	pendingMessages   agentruntime.InputQueue
	queueContinuation *input.QueueItem // explicit queue Enter, valid only across this cancellation fence
	pendingPluginRoot string
	// continueReady marks a failed turn that can be resumed without new input.
	// F5 asks the agent for one more exchange over the retained conversation.
	continueReady bool

	// ── Sub-models (one per event source / concern) ─────────────
	userInput input.Model // Source 1: user keyboard input
	// mainNotices is the TUI's notice-staging channel (Source 2) — NOT the main
	// agent's inbox. Broker messages routed to "main" (subagent completions,
	// interim messages) and display-only notices land here. Only notices with
	// content are forwarded to the agent. See notify.go.
	mainNotices chan mainNotice
	// MCP notifications coalesce here; only the UI loop reads current services.
	mcpToolsChanged chan struct{}
	// taskCompletionsShown records notices appended on the UI goroutine, so
	// completed tracker rows do not disappear while their notice is waiting.
	taskCompletionsShown map[string]bool
	// btw holds the /btw questions still waiting on their answer.
	btw []btwAsk
	// memoryUpdate owns one in-flight Memory Update.
	memoryUpdate *memoryUpdate
	// unfocusedSince records when the terminal lost focus; zero while it has it.
	// It defers the input hint until the user is back.
	unfocusedSince time.Time
	// suggestOwed records an input hint skipped while the terminal was unfocused.
	suggestOwed bool
	// drainedThisStep caps OnStepEnd to one queued message per step
	// (PostTool fires once per tool). Reset each step in OnInference (PostInfer).
	drainedThisStep bool
	asyncHookQueue  *asyncHookQueue
	fileWatcher     *fileWatcher
	conv            chat.Model           // Agent Outbox: conversation + output rendering
	env             env                  // Shared app state: provider, session, permission, plan, config
	features        appFeatures          // Feature handles used by the root model
	learnedStores   *learnedStoreContext // live cwd/settings source for /memory inventories
	gitBar          gitBarState          // optional local repository snapshot and poll generation

	// welcomePending marks the startup splash as not yet frozen into scrollback.
	// While set, the splash renders live above the input (visible from launch
	// and tracking the model the user picks); the first scrollback commit then
	// freezes that same banner — with the now-selected model — and clears this.
	// Set in Run for fresh sessions. See view.go (liveWelcome) and
	// model_scrollback.go (takeWelcomeBanner).
	welcomePending bool

	userPrompts userPromptState // UI-owned FIFO; one active reply endpoint across prompt kinds.
	tasks       taskViewerState // session-scoped task browsing and action return path

	// judgeApprovals / judgeEscalations count judge outcomes this
	// session for the status bar: gray-zone tool calls the judge auto-approved
	// vs. handed back to the user. Pointers so value-receiver copies of the
	// model share one counter across the agent and UI goroutines.
	judgeApprovals   *atomic.Int64
	judgeEscalations *atomic.Int64

	// pendingDecisions maps a tool call ID to the autopilot judge's decision,
	// so the renderer can draw it inline under that tool call. Written on the
	// agent goroutine (in PermissionJudge, before the tool runs) and read on
	// the UI goroutine at render time — a sync.Map, shared by pointer across
	// value-receiver copies of the model.
	pendingDecisions *sync.Map // tool call ID → core.JudgeDecision

	// autopilot holds the live autopilot snapshot (judge + resolved config),
	// hot-swapped when the /autopilot panel saves so model/prompt/steer changes
	// take effect without an agent restart. m.env.AutoPilot is UI-goroutine-owned
	// and can be reassigned by a mid-turn Save, so the agent side never reads it
	// directly — it Loads this snapshot instead (single-word swap is race-free).
	autopilot *atomic.Pointer[autopilotSnapshot]

	// autopilotContinuations counts the running mission's auto-continuations
	// (reset when a mission starts fresh); autopilotContinuing tags the
	// in-flight submit as copilot-driven so that reset skips it.
	autopilotContinuations int
	autopilotContinuing    bool

	// autopilotDeciding is true while a turn-end/kick decision is in flight, so
	// the mode indicator shows "thinking…" instead of a transcript notice.
	autopilotDeciding bool
	autopilotRequest  *autopilotRequest
	// autopilotOfferDismissed hides the start/resume offer after esc, until the
	// next turn ends or the panel saves.
	autopilotOfferDismissed bool

	// updateInstalled / updateFailed record the background auto-update's
	// outcome: the release now on disk (the status line asks for a restart),
	// or the release that could not be installed (a warning at exit points to
	// `san update`). Zero until the command reports.
	updateInstalled string

	// modeHintUntil is when the status bar's "(shift+tab to cycle)" goes: a
	// few seconds after start and after each switch, long enough to be read.
	modeHintUntil time.Time
	updateFailed  updateFailedMsg

	// autopilotRecoveries counts consecutive attempts to revive a run after a
	// turn died on an error, bounding a retry loop into a sustained outage. Any
	// turn that reaches OnTurnEnd resets it.
	autopilotRecoveries int

	// beforeGoal is the autopilot config as it stood before /goal took the wheel,
	// restored when the goal is met or cleared so the steers it switched on don't
	// outlive it. Nil when no goal is driving.
	beforeGoal *setting.AutoPilotSettings

	// skillUsedThisTurn records whether the current turn invoked the Skill tool.
	// It scopes the self-learning skills review: a skill-use turn weighs
	// update/delete of that skill, a skill-free turn weighs create. Set in
	// OnToolResult, read + cleared at OnTurnEnd.
	skillUsedThisTurn bool

	// skillReviewRequested records whether the current turn called the
	// ReviewSkill tool — the model's Auto Skill review request.
	// OnToolResult, read + cleared at OnTurnEnd.
	skillReviewRequested bool

	// agentReviewCaps records the self-learning capabilities the live agent's
	// toolset was built with. ensureAgentRuntime compares them against the
	// current settings on every turn start and rebuilds on drift — covering
	// /memory saves and external settings edits with one mechanism.
	agentReviewCaps reviewskill.Capabilities

	// autoMemory is the configuration captured by the live agent.
	autoMemory agentruntime.AutoMemoryConfig

	// agentDisabledToolsSignature is the disabledToolsSignature() the live
	// agent's toolset was built with; ensureAgentRuntime rebuilds when it no
	// longer matches the current one, so a /tool enable/disable takes effect on
	// the next turn.
	agentDisabledToolsSignature string
	// Rebuild captured dependencies at the next turn.
	agentReloadPending bool

	// plan is the plan under review or approved for this session. It outlives
	// compaction because it is re-emitted as a reminder. A pointer keeps model
	// copies (render views) cheap and lock-free, like the atomics above.
	plan *atomic.Pointer[session.PlanState]
	// planReturnMode is the mode plan mode returns to when it ends.
	planReturnMode setting.OperationMode
	// planToolUsedThisTurn records an AskUserQuestion or SubmitPlan call, so a
	// plan-mode turn that used one is left alone at turn end.
	planToolUsedThisTurn bool
	// planNudgeCount bounds planNudgeCmd to planReminderMax corrective turns
	// per stretch; a stubborn model cannot loop.
	planNudgeCount int
	// planReview is a host-owned review of a plan file, opened by
	// /plan-review. It has no waiting tool call, so its answers are handled
	// directly instead of through the tool response path.
	planReview *planReviewHost
	// planExec is an approval whose execution turn has not opened yet — the
	// fresh-session and compact-then-implement handoffs.
	planExec *planExecution

	// turnOpenedBy is the message that started the running turn; messages
	// that enter mid-turn belong to it.
	turnOpenedBy string

	memoryInput *memoryInput

	// earlyNotices are notices shown before the transcript's writer exists
	// (it starts with the first message); they are written once it does.
	earlyNotices []core.ChatMessage

	// Streaming blocks render their markdown off the UI goroutine so a completed
	// block never stalls repaint. See flushState and model_scrollback.go.
	flush flushState
}

var _ chat.UI = (*model)(nil)

// modeHintFor is how long the shift+tab hint stays; the status bar redraws
// often enough (every few hundred ms) that it goes without a timer of its own.
const modeHintFor = 5 * time.Second

func (m *model) Init() tea.Cmd {
	m.modeHintUntil = time.Now().Add(modeHintFor)
	cmds := []tea.Cmd{
		m.conv.AgentToUI.Check(),
		m.userInput.MCP.Selector.AutoConnect(),
		startAsyncHookTicker(),
		awaitMainNotice(m.mainNotices),
		awaitFlowMain(m.flowMain),
		awaitMCPToolsChanged(m.mcpToolsChanged),
		autoUpdate(m.env.Version, m.features.Setting.AutoUpdate()),
		refreshModelData(),
		m.syncGitBar(),
	}
	if m.env.InitialPrompt != "" {
		prompt := m.env.InitialPrompt
		cmds = append(cmds, func() tea.Msg { return initialPromptMsg(prompt) })
	}
	return tea.Batch(cmds...)
}
