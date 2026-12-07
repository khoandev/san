package setting

import (
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool/fs/sloppy"
	"github.com/genai-io/san/internal/tool/perm"
)

// PermissionDecision carries a permission decision together with the reason
// for the decision, enabling callers to log or display why access was
// granted, denied, or requires confirmation.
type PermissionDecision struct {
	Behavior perm.Decision
	Reason   string // e.g. "deny rule: Read(**/.env)", "confirmation: .git/ directory"
	// By identifies the final authority: config, mode, or grant.
	By string
	// Scope describes authorization scope, not config storage. Only runtime
	// session grants set it to "session"; config and mode leave it empty.
	Scope string
	// Judgeable marks a prompt the Autopilot judge may review. Human-only
	// safety checks and explicit ask rules never set it.
	Judgeable bool
}

// decide is a shorthand for building a PermissionDecision.
func decide(b perm.Decision, by, reason string) PermissionDecision {
	d := PermissionDecision{Behavior: b, By: by, Reason: reason}
	if by == "grant" {
		d.Scope = "session"
	}
	return d
}

// ---------------------------------------------------------------------------
// Main permission gate — HasPermissionToUseTool
// ---------------------------------------------------------------------------
//
// Decision pipeline (inspired by Claude Code's hasPermissionsToUseTool):
//
//  1. Deny rules
//  2. Circuit breaker — recursive removal of the filesystem root or the home
//     directory; the one check held even in bypass mode
//  3. BypassPermissions mode → allow everything else
//  4. Confirmation checks (skipped by bypass): human-only safety checks first;
//     judgeable checks (work-discarding git and native zsh syntax) still yield
//     to explicit ask rules, but outrank grants
//  5. Ask rules — an explicit ask outranks any session grant
//  6. Session permissions (runtime overrides)
//  7. Allow rules
//  8. Mode default
//  9. Headless / DontAsk coercion: Ask → Deny

// DenyRule returns the deny rule that matches the call, or "".
func (s *Data) DenyRule(toolName string, args map[string]any) string {
	return matchAnyForm(toolName, args, s.Permissions.Deny)
}

// matchAnyForm returns the first pattern matching any spelling of the call's
// path (see pathForms), or "". Deny and ask rules use it: a rule on a
// directory must also hold for "dir/../dir/x", "dir//x" and a symlink into it.
func matchAnyForm(toolName string, args map[string]any, patterns []string) string {
	if len(patterns) == 0 {
		return ""
	}
	for _, form := range pathForms(toolName, args) {
		rule := BuildRule(toolName, form)
		for _, pattern := range patterns {
			if MatchesToolPattern(toolName, form, rule, pattern) {
				return pattern
			}
		}
	}
	// Rules written for the retired WebFetch keep matching now that Read owns
	// HTTP: the URL is the same call under a new tool name.
	for _, legacy := range legacyForms(toolName, args) {
		rule := BuildRule(legacy.name, legacy.args)
		for _, pattern := range patterns {
			if MatchesToolPattern(legacy.name, legacy.args, rule, pattern) {
				return pattern
			}
		}
	}
	return ""
}

// legacyForm is one call under a retired tool name.
type legacyForm struct {
	name string
	args map[string]any
}

// legacyForms maps a Read of an http(s) URL to the WebFetch call it replaced.
// Stored deny, ask, and allow rules name WebFetch(domain:host), so a rule
// crosses the rename unchanged.
func legacyForms(toolName string, args map[string]any) []legacyForm {
	if toolName != "Read" {
		return nil
	}
	raw, ok := args["file_path"].(string)
	if !ok || raw == "" {
		return nil
	}
	switch resource.Parse(raw).Scheme {
	case "http", "https":
		return []legacyForm{{name: "WebFetch", args: map[string]any{"url": raw}}}
	}
	return nil
}

// schemeAccess reports the per-scheme authorization a call needs. Read and
// Write name one resource; Edit names every payload target and takes the write
// policy of the first non-file scheme. Plain file paths carry no scheme policy.
func schemeAccess(toolName string, args map[string]any) (resource.Access, string) {
	if toolName == "Edit" {
		for _, raw := range sloppy.TargetPaths(editPayloadString(args)) {
			t := resource.Parse(raw)
			if t.Scheme == resource.FileScheme {
				continue
			}
			return resource.Default().Policy(t.Scheme).Write, t.Scheme
		}
		return resource.AccessAllow, ""
	}
	if toolName != "Read" && toolName != "Write" {
		return resource.AccessAllow, ""
	}
	raw, ok := args["file_path"].(string)
	if !ok || raw == "" {
		return resource.AccessAllow, ""
	}
	t := resource.Parse(raw)
	if t.Scheme == resource.FileScheme {
		return resource.AccessAllow, ""
	}
	policy := resource.Default().Policy(t.Scheme)
	access := policy.Read
	if toolName == "Write" {
		access = policy.Write
	}
	return access, t.Scheme
}

// schemeOperation names the operation for a scheme refusal.
func schemeOperation(toolName string) string {
	switch toolName {
	case "Write":
		return "writable"
	case "Edit":
		return "editable"
	default:
		return "readable"
	}
}

// editPathsKey carries the resolved target list of an Edit payload through the
// permission pipeline. It never reaches the tool: only permission decisions
// clone args, while execution receives the model's original input.
const editPathsKey = "_san_edit_paths"

// pathForms includes every submitted path, its cleaned form, and the resolved
// target when the path is absolute. An Edit payload may target several files,
// so "any path matches" is the deny/ask semantic.
func pathForms(toolName string, args map[string]any) []map[string]any {
	if forms := shellCommandForms(toolName, args); len(forms) > 0 {
		return forms
	}
	paths := ruleFilePaths(toolName, args)
	if len(paths) == 0 {
		return []map[string]any{args}
	}
	forms := []map[string]any{args}
	seen := make(map[string]bool, len(paths)*3)
	add := func(path string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		form := maps.Clone(args)
		delete(form, editPathsKey)
		form["file_path"] = path
		if toolName == "Edit" {
			// Edit reads its targets from the payload; the form carries the one
			// resolved path so BuildRule and MatchesToolPattern see it too.
			form[editPathsKey] = []string{path}
		}
		forms = append(forms, form)
	}
	for _, raw := range paths {
		add(raw)
		// A scheme target is matched as written: cleaning a URL would rewrite
		// its request, and a scheme path is not an OS path.
		if resource.Parse(raw).Scheme != resource.FileScheme {
			continue
		}
		add(filepath.Clean(raw))
		if filepath.IsAbs(raw) {
			add(resolvePath(raw))
		}
	}
	return forms
}

// ruleFilePaths lists the files a call may touch. Read and Write name one path;
// Edit names every target in its payload.
func ruleFilePaths(toolName string, args map[string]any) []string {
	if paths, ok := args[editPathsKey].([]string); ok && len(paths) > 0 {
		return paths
	}
	if path, ok := args["file_path"].(string); ok && path != "" {
		switch toolName {
		case "Read", "Write", "NotebookEdit":
			return []string{path}
		}
	}
	if toolName == "Edit" {
		return sloppy.TargetPaths(editPayloadString(args))
	}
	return nil
}

func ruleFilePath(toolName string, args map[string]any) string {
	if paths := ruleFilePaths(toolName, args); len(paths) > 0 {
		return paths[0]
	}
	return ""
}

func editPayloadString(args map[string]any) string {
	for _, name := range []string{"payload", "patch", "input"} {
		if payload, ok := args[name].(string); ok && payload != "" {
			return payload
		}
	}
	return ""
}

// ShellCommands returns every command a shell call will run, in execution
// order. A macro call carries steps; a normal call carries one command. It
// returns nil for other tools or a malformed call.
func ShellCommands(toolName string, args map[string]any) []string {
	if !isShellTool(toolName) {
		return nil
	}
	if command, ok := args["command"].(string); ok && strings.TrimSpace(command) != "" {
		return []string{command}
	}
	raw, ok := args["steps"]
	if !ok {
		return nil
	}
	switch steps := raw.(type) {
	case [][]string:
		commands := make([]string, 0)
		for _, group := range steps {
			for _, command := range group {
				if strings.TrimSpace(command) == "" {
					return nil
				}
				commands = append(commands, command)
			}
		}
		if len(commands) == 0 {
			return nil
		}
		return commands
	case []any:
		commands := make([]string, 0)
		for _, item := range steps {
			group, ok := item.([]any)
			if !ok {
				if values, ok := item.([]string); ok {
					for _, command := range values {
						if strings.TrimSpace(command) == "" {
							return nil
						}
						commands = append(commands, command)
					}
					continue
				}
				return nil
			}
			for _, item := range group {
				command, ok := item.(string)
				if !ok || strings.TrimSpace(command) == "" {
					return nil
				}
				commands = append(commands, command)
			}
		}
		if len(commands) == 0 {
			return nil
		}
		return commands
	default:
		return nil
	}
}

func isShellTool(name string) bool {
	return name == "Bash" || name == "Fish" || name == "PowerShell"
}

// shellCommandForms expands a macro call into one argument map per command, so
// deny, ask, and allow matching see the commands instead of the wrapper.
func shellCommandForms(toolName string, args map[string]any) []map[string]any {
	commands := ShellCommands(toolName, args)
	if len(commands) == 0 {
		return nil
	}
	forms := make([]map[string]any, 0, len(commands))
	for _, command := range commands {
		form := maps.Clone(args)
		delete(form, "steps")
		form["command"] = command
		forms = append(forms, form)
	}
	return forms
}

// cleanPathArgs normalizes the file path before matching an allow rule.
func cleanPathArgs(toolName string, args map[string]any) map[string]any {
	path := ruleFilePath(toolName, args)
	if path == "" || resource.Parse(path).Scheme != resource.FileScheme {
		return args
	}
	if filepath.Clean(path) != path && args["file_path"] != nil {
		args = maps.Clone(args)
		args["file_path"] = filepath.Clean(path)
	}
	return args
}

// HasPermissionToUseTool is the central permission gate that determines
// whether a tool invocation should be allowed, denied, or prompted.
func (s *Data) HasPermissionToUseTool(toolName string, args map[string]any, session *SessionPermissions) PermissionDecision {
	// One coherent view for the whole decision. The agent goroutine runs this
	// while the UI goroutine may be rewriting the posture (mode cycling), and
	// the steps below read the mode, the allowances and the working
	// directories separately — reading them live would let a single decision
	// straddle two postures.
	session = session.Snapshot()

	// ── Step 1: Deny rules ──
	if pattern := s.DenyRule(toolName, args); pattern != "" {
		return decide(perm.Reject, "config", "deny rule: "+pattern)
	}

	// ── Step 1b: Scheme policy ──
	// A handler can refuse or gate its scheme outright. Deny holds before any
	// mode or rule can grant access; a prompt waits until grants and allow
	// rules have had their say (step 7b).
	scheme, schemeName := schemeAccess(toolName, args)
	if scheme == resource.AccessDeny {
		return decide(perm.Reject, "config", "scheme: "+schemeName+":// is not "+schemeOperation(toolName))
	}

	// ── Step 2: Circuit breaker ──
	// The one check no mode may skip: a recursive removal of the filesystem
	// root or the home directory. A guard against model error, not policy.
	if reason := CircuitBreakerReason(toolName, args); reason != "" {
		return coerceAsk(decide(perm.Prompt, "config", "circuit breaker: "+reason), session)
	}

	// ── Step 3: BypassPermissions mode ──
	if session != nil && session.Mode == ModeBypassPermissions {
		return decide(perm.Permit, "mode", "mode: bypass permissions")
	}

	// ── Step 4: Human-only confirmation checks ──
	confirmation, judgeable := s.confirmationPromptReason(toolName, args, session)
	if confirmation != "" && !judgeable {
		return coerceAsk(decide(perm.Prompt, "config", confirmation), session)
	}

	// ── Step 5: Ask rules ──
	if pattern := matchAnyForm(toolName, args, s.Permissions.Ask); pattern != "" {
		return coerceAsk(decide(perm.Prompt, "config", "ask rule: "+pattern), session)
	}
	if confirmation != "" {
		d := decide(perm.Prompt, "config", confirmation)
		d.Judgeable = session != nil && session.Mode == ModeAutoPilot
		return coerceAsk(d, session)
	}

	// ── Step 6: Session permissions ──
	args = cleanPathArgs(toolName, args)
	if session != nil {
		if session.IsToolAllowed(toolName) {
			return decide(perm.Permit, "grant", "session: allow all "+toolName)
		}
		if pattern, ok := MatchAllowList(toolName, args, slices.Collect(maps.Keys(session.AllowedPatterns))); ok {
			return decide(perm.Permit, "grant", "session pattern: "+pattern)
		}
	}

	// ── Step 7: Allow rules ──
	if pattern, ok := MatchAllowList(toolName, args, s.Permissions.Allow); ok {
		return decide(perm.Permit, "config", "allow rule: "+pattern)
	}

	// ── Step 7b: Scheme prompt ──
	// A scheme that needs confirmation still yields to a session grant or an
	// allow rule, but not to the mode default.
	if scheme == resource.AccessPrompt {
		return coerceAsk(decide(perm.Prompt, "config", "scheme: "+schemeName+":// requires confirmation"), session)
	}

	// ── Step 8/9: Mode default + headless coercion ──
	return coerceAsk(modeDefaultDecision(toolName, args, session), session)
}

// confirmationPromptReason reports why a call requires confirmation and whether
// the Autopilot judge may weigh it. Bypass mode skips this step entirely.
func (s *Data) confirmationPromptReason(toolName string, args map[string]any, session *SessionPermissions) (reason string, judgeable bool) {
	if reason, recoverable := ConfirmationTier(toolName, args); reason != "" {
		return "confirmation: " + reason, recoverable
	}

	if session != nil && len(session.WorkingDirectories) > 0 {
		if toolName == "Edit" || toolName == "Write" {
			for _, path := range ruleFilePaths(toolName, args) {
				path = planPath(session.PlansDir, path)
				if planfs.Contains(session.PlansDir, path) {
					continue // session-owned plan files need no directory grant
				}
				if !isInWorkingDirectory(path, session.WorkingDirectories) {
					return "outside working directory", false
				}
			}
		}
	}
	return "", false
}

// ModeDefault is step 7 of the permission pipeline: the decision for a tool
// when no deny/ask/allow rule matched, decided by the mode alone. Safe tools are
// always permitted; the rest depends on the mode. Exported so the subagent gate
// shares this one mode table instead of carrying its own (perm.Checker).
func ModeDefault(toolName string, mode OperationMode) PermissionDecision {
	if perm.IsSafeTool(toolName) {
		return decide(perm.Permit, "mode", "mode: safe tool")
	}

	switch mode {
	case ModeBypassPermissions:
		return decide(perm.Permit, "mode", "mode: bypass permissions")
	case ModeAutoAccept:
		if perm.IsEditTool(toolName) {
			return decide(perm.Permit, "mode", "mode: accept edits")
		}
		return decide(perm.Prompt, "mode", "mode: accept edits requires confirmation")
	case ModeAutoPilot:
		// Edits are auto-approved like accept-edits; non-edit tools fall to a
		// judgeable Prompt — the gray zone the judge judges.
		if perm.IsEditTool(toolName) {
			return decide(perm.Permit, "mode", "mode: autopilot (edits)")
		}
		d := decide(perm.Prompt, "mode", "mode: autopilot requires confirmation")
		d.Judgeable = true
		return d
	case ModeReadOnly:
		// Shell commands that match no destructive pattern already passed in
		// ModeDefaultForCall. MCP tools are read-tier here: the SDK exposes no
		// readOnlyHint to classify them, so, like the shell classifier, this is
		// fail-open — a deny rule on mcp__<server>__<tool> is how to block one.
		// Everything else is denied. This is also the plan-mode gate, so the
		// reason names the way forward.
		if core.IsMCPToolName(toolName) {
			return decide(perm.Permit, "mode", "mode: read-only MCP tool")
		}
		// Loading a skill reads instruction text; planning researches with skills.
		if toolName == "Skill" {
			return decide(perm.Permit, "mode", "mode: read-only skill load")
		}
		return decide(perm.Reject, "mode", "mode: read-only; write the plan to <plans dir> and submit its slug")
	case ModeDontAsk:
		return decide(perm.Reject, "mode", "mode: don't ask (auto-deny)")
	default: // ModeNormal
		return decide(perm.Prompt, "mode", "mode: default requires confirmation")
	}
}

// ModeDefaultForCall is ModeDefault with the parsed tool input available: a
// shell invocation that matches no destructive pattern is treated like a safe
// tool, so it runs without prompting and stays usable in read-only (explore)
// mode. The classifier is fail-open (see IsReadOnlyBashCommand). Deny/ask rules
// and confirmation checks run earlier in the pipeline and still override this,
// except that Bypass Permissions deliberately skips confirmation checks after
// honoring deny rules.
func ModeDefaultForCall(toolName string, args map[string]any, mode OperationMode) PermissionDecision {
	if commands := ShellCommands(toolName, args); len(commands) > 0 {
		readOnly := true
		for _, cmd := range commands {
			if !IsReadOnlyShellCommand(toolName, cmd) {
				readOnly = false
				break
			}
		}
		if readOnly {
			return decide(perm.Permit, "mode", "mode: read-only "+strings.ToLower(toolName)+" command")
		}
	}
	return ModeDefault(toolName, mode)
}

func modeDefaultDecision(toolName string, args map[string]any, session *SessionPermissions) PermissionDecision {
	mode := ModeNormal
	if session != nil {
		mode = session.Mode
	}
	if session != nil && mode == ModeReadOnly && session.PlansDir != "" {
		if paths := ruleFilePaths(toolName, args); len(paths) > 0 {
			inside := true
			for _, path := range paths {
				if !planfs.Contains(session.PlansDir, planPath(session.PlansDir, path)) {
					inside = false
					break
				}
			}
			if inside {
				return decide(perm.Permit, "mode", "mode: read-only plan artifact")
			}
		}
	}
	return ModeDefaultForCall(toolName, args, mode)
}

// planPath resolves a plan://<slug> target to its backing file, so permission
// checks see the same path the write resolves. Other targets pass through.
func planPath(dir, path string) string {
	if dir == "" {
		return path
	}
	t := resource.Parse(path)
	if t.Scheme != "plan" {
		return path
	}
	s, err := planfs.Slug(t.Path)
	if err != nil {
		return path
	}
	return planfs.Path(dir, s)
}

func coerceAsk(decision PermissionDecision, session *SessionPermissions) PermissionDecision {
	if decision.Behavior != perm.Prompt || session == nil {
		return decision
	}
	if session.Mode == ModeDontAsk {
		return decide(perm.Reject, "mode", "mode: don't ask (auto-deny): "+decision.Reason)
	}
	if session.ShouldAvoidPrompts {
		return decide(perm.Reject, "mode", "headless: "+decision.Reason)
	}
	return decision
}

// CanApproveByHook checks hook approval eligibility without invoking a hook or approving.
// Precedence is deny rules > safety checks > explicit ask rules > hook approval.
func (s *Data) CanApproveByHook(toolName string, args map[string]any, session *SessionPermissions) bool {
	// Same reason HasPermissionToUseTool snapshots: this runs on the agent
	// goroutine, and the working directories it reads below are rewritten by
	// the UI goroutine whenever the user cycles the mode mid-turn.
	session = session.Snapshot()

	if s.DenyRule(toolName, args) != "" {
		return false
	}
	// A hook cannot vouch for anything a safety check holds — the circuit
	// breaker or either confirmation tier: there is no judge in this path to
	// weigh the recoverable one.
	if CircuitBreakerReason(toolName, args) != "" {
		return false
	}
	if reason, _ := s.confirmationPromptReason(toolName, args, session); reason != "" {
		return false
	}
	// A scheme-level prompt or deny is the handler's own policy; a hook cannot
	// vouch for either.
	if access, _ := schemeAccess(toolName, args); access != resource.AccessAllow {
		return false
	}
	return matchAnyForm(toolName, args, s.Permissions.Ask) == ""
}

// CheckPermission is a convenience wrapper returning just the behavior.
func (s *Data) CheckPermission(toolName string, args map[string]any, session *SessionPermissions) perm.Decision {
	return s.HasPermissionToUseTool(toolName, args, session).Behavior
}

// BuildRule builds a rule string from a tool name and arguments.
// Format: "Tool(args)"
//
// Different tools extract different parts of args:
//   - Bash/Fish: "Bash(command)" or "Fish(command)" where command is the shell command
//   - Read/Write: "Read(file_path)"; Edit: "Edit(path)"
//   - WebFetch: "WebFetch(domain:hostname)"
func BuildRule(toolName string, args map[string]any) string {
	var argStr string

	switch toolName {
	case "Bash", "Fish":
		// For the Unix shells, use the command with prefix matching support.
		// A macro call's first command is enough for one rule string; matching
		// expands every command through shellCommandForms.
		if commands := ShellCommands(toolName, args); len(commands) > 0 {
			cmd := commands[0]
			// Prefer the first meaningful subcommand so compound commands like
			// "cd repo && git status" build reusable rules.
			if normalized := meaningfulBashCommands(cmd); len(normalized) > 0 {
				argStr = normalized[0]
			} else {
				argStr = normalizeBashCommand(cmd)
			}
		}

	case "Read", "Write", "Edit":
		argStr = ruleFilePath(toolName, args)

	case "PowerShell":
		// The whole command, so a grant covers exactly the command approved.
		// An empty argument would match every PowerShell call.
		if commands := ShellCommands(toolName, args); len(commands) > 0 {
			argStr = normalizePowerShell(commands[0])
		}

	case "WebFetch":
		// For WebFetch, extract domain from URL
		if u, ok := args["url"].(string); ok {
			if parsed, err := url.Parse(u); err == nil {
				argStr = "domain:" + parsed.Host
			} else {
				argStr = u
			}
		}

	case "Skill":
		// For Skill, use the skill name
		// Supports patterns like "Skill(git:*)", "Skill(test-skill)"
		if s, ok := args["skill"].(string); ok {
			argStr = s
		}

	default:
		// Generic: try common field names
		if fp, ok := args["file_path"].(string); ok {
			argStr = fp
		} else if p, ok := args["path"].(string); ok {
			argStr = p
		} else if p, ok := args["pattern"].(string); ok {
			argStr = p
		}
	}

	return toolName + "(" + argStr + ")"
}

// normalizeBashCommand normalizes a bash command for pattern matching.
// Examples:
//   - "npm install lodash" -> "npm:install lodash"
//   - "git commit -m 'msg'" -> "git:commit -m 'msg'"
//   - "ls -la" -> "ls:-la"
//   - "/bin/rm -rf foo" -> "rm:-rf foo" (strips path prefix)
func normalizeBashCommand(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	parts := strings.SplitN(cmd, " ", 2)

	// Get the base command (without path)
	baseCmd := filepath.Base(parts[0])

	if len(parts) == 1 {
		return baseCmd
	}

	// Return "command:rest"
	return baseCmd + ":" + parts[1]
}

func normalizeParsedCommand(cmd parsedCommand) string {
	if cmd.Name == "" {
		return ""
	}
	if len(cmd.Args) == 0 {
		return cmd.Name
	}
	return cmd.Name + ":" + strings.Join(cmd.Args, " ")
}

func normalizedBashCommands(cmd string) []string {
	if file := parseBashAST(cmd); file != nil {
		parsed := extractCommandsAST(file)
		normalized := make([]string, 0, len(parsed))
		for _, subCmd := range parsed {
			if n := normalizeParsedCommand(subCmd); n != "" {
				normalized = append(normalized, n)
			}
		}
		if len(normalized) > 0 {
			return normalized
		}
	}

	rawCommands := extractBashCommands(cmd)
	normalized := make([]string, 0, len(rawCommands))
	for _, subCmd := range rawCommands {
		if n := normalizeBashCommand(subCmd); n != "" {
			normalized = append(normalized, n)
		}
	}
	return normalized
}

func meaningfulBashCommands(cmd string) []string {
	normalized := normalizedBashCommands(cmd)
	if len(normalized) <= 1 {
		return normalized
	}

	filtered := make([]string, 0, len(normalized))
	for _, subCmd := range normalized {
		if subCmd == "cd" || strings.HasPrefix(subCmd, "cd:") {
			continue
		}
		filtered = append(filtered, subCmd)
	}
	if len(filtered) > 0 {
		return filtered
	}
	return normalized
}

func bashRuleForms(cmd string) []string {
	forms := make([]string, 0, 8)
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		forms = append(forms, s)
	}

	for _, raw := range extractBashCommands(cmd) {
		add(raw)
	}
	for _, normalized := range normalizedBashCommands(cmd) {
		add(normalized)
	}
	return forms
}

// bashSubcommandRuleForms returns the allow-rule forms for each subcommand,
// naming the executable as written (a git rule must not cover ./x/git); nil
// when the command does not parse or expands at run time.
func bashSubcommandRuleForms(toolName, cmd string) [][]string {
	if shellReviewReason(toolName, cmd) != "" {
		return nil
	}
	file := parseBashAST(cmd)
	if file == nil || expandsAtRunTime(file) {
		return nil
	}
	parsed := extractCommandsAST(file)
	result := make([][]string, 0, len(parsed))
	for _, subCmd := range parsed {
		subCmd.Name = subCmd.Argv0
		forms := []string{subCmd.String()}
		if normalized := normalizeParsedCommand(subCmd); normalized != "" && normalized != forms[0] {
			forms = append(forms, normalized)
		}
		result = append(result, forms)
	}
	return result
}

// extractBashCommands extracts individual commands from a chained bash command.
// It splits on && and ; to get each command separately.
func extractBashCommands(cmd string) []string {
	var commands []string

	// Split on && first, then on ;
	for part := range strings.SplitSeq(cmd, "&&") {
		for subPart := range strings.SplitSeq(part, ";") {
			trimmed := strings.TrimSpace(subPart)
			if trimmed != "" {
				commands = append(commands, trimmed)
			}
		}
	}

	return commands
}

// MatchesToolPattern reports whether a tool invocation matches a permission
// pattern. For the Unix shells, any matching subcommand is enough. Allow
// checks must use MatchAllowList, which requires every subcommand to be
// covered by the allow set.
func MatchesToolPattern(toolName string, args map[string]any, rule, pattern string) bool {
	if toolName == "PowerShell" {
		for _, cmd := range ShellCommands(toolName, args) {
			if matchPowerShellDeny(cmd, pattern) {
				return true
			}
		}
		return false
	}
	if path := ruleFilePath(toolName, args); path != "" {
		name, glob := parseRule(pattern)
		if name != toolName {
			return false
		}
		path = strings.TrimPrefix(filepath.ToSlash(path), "./")
		glob = strings.TrimPrefix(filepath.ToSlash(glob), "./")
		if dir, ok := strings.CutSuffix(glob, "/**"); ok && !strings.ContainsAny(dir, "*?") {
			return path == dir || strings.HasPrefix(path, dir+"/")
		}
		return matchGlob(path, glob)
	}
	if isUnixShellTool(toolName) && isBareShellRule(pattern) {
		return true
	}
	if MatchRule(rule, pattern) {
		return true
	}

	if !isUnixShellTool(toolName) {
		return false
	}

	for _, cmd := range ShellCommands(toolName, args) {
		for _, form := range bashRuleForms(cmd) {
			if MatchRule(toolName+"("+form+")", pattern) {
				return true
			}
		}
	}

	return false
}

// MatchAllowList reports whether (toolName, args) matches the allow list.
// For the Unix shells the contract is stricter than MatchesToolPattern: every
// parsed subcommand must independently be covered by at least one pattern.
// Returns the first matching pattern (or "" when no match).
//
// Use this for allow-rule evaluation. Use MatchesToolPattern for deny / ask
// where any-subcommand match is the right semantic.
func MatchAllowList(toolName string, args map[string]any, patterns []string) (string, bool) {
	if len(patterns) == 0 {
		return "", false
	}
	if toolName == "PowerShell" {
		commands := ShellCommands(toolName, args)
		if len(commands) == 0 {
			return "", false
		}
		firstMatch := ""
		for _, cmd := range commands {
			matched := ""
			for _, pattern := range patterns {
				if matchPowerShellAllow(cmd, pattern) {
					matched = pattern
					break
				}
			}
			if matched == "" {
				return "", false
			}
			if firstMatch == "" {
				firstMatch = matched
			}
		}
		return firstMatch, true
	}
	if isUnixShellTool(toolName) {
		if i := slices.IndexFunc(patterns, isBareShellRule); i >= 0 {
			return patterns[i], true
		}
	}
	// A batch Edit is allowed only when every target is covered, the same
	// stricter contract the Unix shells use for their subcommands.
	if toolName == "Edit" {
		paths := ruleFilePaths(toolName, args)
		if len(paths) > 1 {
			first := ""
			for _, path := range paths {
				form := maps.Clone(args)
				delete(form, editPathsKey)
				form["file_path"] = path
				rule := BuildRule(toolName, form)
				matched := ""
				for _, pattern := range patterns {
					if MatchesToolPattern(toolName, form, rule, pattern) {
						matched = pattern
						break
					}
				}
				if matched == "" {
					return "", false
				}
				if first == "" {
					first = matched
				}
			}
			return first, true
		}
	}
	if !isUnixShellTool(toolName) {
		rule := BuildRule(toolName, args)
		for _, pattern := range patterns {
			if MatchesToolPattern(toolName, args, rule, pattern) {
				return pattern, true
			}
		}
		for _, legacy := range legacyForms(toolName, args) {
			rule := BuildRule(legacy.name, legacy.args)
			for _, pattern := range patterns {
				if MatchesToolPattern(legacy.name, legacy.args, rule, pattern) {
					return pattern, true
				}
			}
		}
		return "", false
	}

	commands := ShellCommands(toolName, args)
	if len(commands) == 0 {
		return "", false
	}
	firstMatch := ""
	for _, cmd := range commands {
		if strings.TrimSpace(cmd) == "" {
			return "", false
		}
		subcommands := bashSubcommandRuleForms(toolName, cmd)
		if len(subcommands) == 0 {
			return "", false
		}
		for _, forms := range subcommands {
			matched := ""
			for _, pattern := range patterns {
				for _, form := range forms {
					if MatchRule(toolName+"("+form+")", pattern) {
						matched = pattern
						break
					}
				}
				if matched != "" {
					break
				}
			}
			if matched == "" {
				return "", false
			}
			if firstMatch == "" {
				firstMatch = matched
			}
		}
	}
	return firstMatch, true
}

// CircuitBreakerReason returns a non-empty reason when the call is the one
// thing no mode may run silently: a recursive removal of the filesystem root
// or the home directory. It is the only check bypass mode cannot skip — a
// circuit breaker against model error, not a permission policy.
func CircuitBreakerReason(toolName string, args map[string]any) string {
	for _, cmd := range ShellCommands(toolName, args) {
		if isUnixShellTool(toolName) && isRootOrHomeRemoval(cmd) {
			return "removal targets the filesystem root or home directory"
		}
		if toolName == "PowerShell" && isPowerShellRootOrHomeRemoval(cmd) {
			return "removal targets a drive root or the home directory"
		}
	}
	return ""
}

// ConfirmationTier reports why a call is held and whether Autopilot may
// review it. Gates without a judge must still respect either tier.
func ConfirmationTier(toolName string, args map[string]any) (reason string, judgeable bool) {
	if reason := UnrecoverableReason(toolName, args); reason != "" {
		return reason, false
	}
	if reason := RecoverableReason(toolName, args); reason != "" {
		return reason, true
	}
	if toolName == "Bash" {
		// Native zsh syntax can change what a Bash-parseable command means, so
		// it needs review even when a rule matches. Fish is not fenced here:
		// the Bash parser refuses to derive grants for it (see
		// bashSubcommandRuleForms), leaving the call an ordinary review rather
		// than a confirmation tier that workers hard-deny.
		for _, cmd := range ShellCommands(toolName, args) {
			if reason := nativeZshReviewReason(cmd); reason != "" {
				return reason, true
			}
		}
	}
	return "", false
}

// RecoverableReason is the recoverable confirmation tier (work-discarding git
// commands) — the tier the AutoPilot judge may weigh and bypass mode skips.
func RecoverableReason(toolName string, args map[string]any) string {
	for _, cmd := range ShellCommands(toolName, args) {
		if isUnixShellTool(toolName) && isGitDiscardingCommand(cmd) {
			return "git command that discards work"
		}
		if toolName == "PowerShell" && powerShellGitDiscarding(cmd) {
			return "git command that discards work"
		}
	}
	return ""
}

// UnrecoverableReason reports confirmation checks that Autopilot cannot waive,
// such as destructive commands or sensitive paths. Bypass mode skips these
// checks, but not the circuit breaker.
func UnrecoverableReason(toolName string, args map[string]any) string {
	switch toolName {
	case "Edit", "Write", "NotebookEdit":
		for _, path := range ruleFilePaths(toolName, args) {
			if reason := isSensitivePath(path); reason != "" {
				return reason
			}
		}
	case "Bash", "Fish":
		for _, cmd := range ShellCommands(toolName, args) {
			if isDestructiveCommand(cmd) {
				return "destructive command"
			}
			if reason := checkBashSecurity(cmd); reason != "" {
				return reason
			}
		}
	case "PowerShell":
		for _, cmd := range ShellCommands(toolName, args) {
			if isDestructivePowerShellCommand(cmd) {
				return "destructive command"
			}
		}
	}
	return ""
}

// isUnixShellTool reports whether name is a shell tool whose command the
// Bash-based analysis can inspect: Bash (also zsh) or Fish. PowerShell has its
// own parser.
func isUnixShellTool(name string) bool {
	return name == "Bash" || name == "Fish"
}

// MatchRule checks if a rule matches a pattern.
// Rule format: "Tool(args)"
// Pattern format: "Tool(pattern)" where pattern supports:
//   - "*" matches any sequence of characters
//   - "**" matches any sequence including path separators
//   - "domain:" prefix for WebFetch domain matching
func MatchRule(rule, pattern string) bool {
	// Parse rule
	toolRule, argsRule := parseRule(rule)
	toolPat, argsPat := parseRule(pattern)

	// Tool names must match exactly, except that Bash and Fish are one shell
	// family: a rule written for the interpreter the user had still names the
	// shell tool they have after switching.
	if toolRule != toolPat && !(isUnixShellTool(toolRule) && isUnixShellTool(toolPat)) {
		return false
	}

	// Match arguments using glob-like patterns
	return matchGlob(argsRule, argsPat)
}

// parseRule parses a rule string into tool name and arguments.
// "Bash(npm install)" -> ("Bash", "npm install")
func parseRule(s string) (tool, args string) {
	tool, args, found := strings.Cut(s, "(")
	if !found {
		return s, ""
	}
	return tool, strings.TrimSuffix(args, ")")
}

// matchGlob performs glob-like pattern matching.
// Supports:
//   - "*" matches any sequence of non-separator characters
//   - "**" matches any sequence including separators (path components)
//   - "?" matches a single character
//   - Exact string matching
func matchGlob(str, pattern string) bool {
	// Empty pattern matches empty string
	if pattern == "" {
		return str == ""
	}

	// Handle "**" pattern (matches everything)
	if pattern == "**" {
		return true
	}

	// Handle patterns with "**" (double star - matches any path)
	if strings.Contains(pattern, "**") {
		// Split on "**" and match each segment
		segments := strings.Split(pattern, "**")

		if len(segments) == 2 {
			prefix := segments[0]
			suffix := segments[1]

			// Remove leading/trailing slashes from segments for flexibility
			prefix = strings.TrimSuffix(prefix, "/")
			suffix = strings.TrimPrefix(suffix, "/")

			// Check prefix matches start
			if prefix != "" && !strings.HasPrefix(str, prefix) {
				return false
			}

			// Check suffix matches end (using simple glob for suffix like "*.go")
			if suffix != "" {
				// For suffix matching, we need to find if any suffix of the string matches the pattern
				// e.g., "*.go" should match "file.go" in "/path/to/file.go"
				// e.g., ".env.*" should match ".env.local" in "/path/to/.env.local"

				// Get the filename or last component if suffix looks like a filename pattern
				// For patterns like ".env.*" or "*.go", match against the basename
				if strings.Contains(suffix, "*") {
					// If the pattern looks like a filename (starts with . or contains .), try matching against the last path component
					// Get the last path component of the string
					lastSlash := strings.LastIndex(str, "/")
					var filename string
					if lastSlash >= 0 {
						filename = str[lastSlash+1:]
					} else {
						filename = str
					}

					// Try matching the filename against the suffix pattern
					if matchSimpleWildcard(filename, suffix) {
						return true
					}

					// Also try matching the whole remaining path (for patterns like "test/*.go")
					remaining := str
					if prefix != "" {
						remaining = strings.TrimPrefix(str, prefix)
						remaining = strings.TrimPrefix(remaining, "/")
					}
					return matchSimpleWildcard(remaining, suffix)
				}
				return strings.HasSuffix(str, suffix)
			}

			return true
		}
	}

	// Handle simple wildcard patterns
	if strings.Contains(pattern, "*") || strings.Contains(pattern, "?") {
		return matchSimpleWildcard(str, pattern)
	}

	// Exact match
	return str == pattern
}

// matchSimpleWildcard matches a string against a pattern with * and ? wildcards.
// * matches any sequence of characters (including empty)
// ? matches exactly one character
func matchSimpleWildcard(str, pattern string) bool {
	// Use dynamic programming approach
	s, p := 0, 0
	starIdx, matchIdx := -1, 0

	for s < len(str) {
		if p < len(pattern) && (pattern[p] == '?' || pattern[p] == str[s]) {
			// Characters match or pattern has ?
			s++
			p++
		} else if p < len(pattern) && pattern[p] == '*' {
			// Found *, mark the position
			starIdx = p
			matchIdx = s
			p++
		} else if starIdx != -1 {
			// Mismatch after *, backtrack
			p = starIdx + 1
			matchIdx++
			s = matchIdx
		} else {
			// Hard mismatch
			return false
		}
	}

	// Check remaining pattern characters are all *
	for p < len(pattern) {
		if pattern[p] != '*' {
			return false
		}
		p++
	}

	return true
}
