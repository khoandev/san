package setting

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/genai-io/san/internal/infra/confdir"
)

// destructiveCommands are patterns that should always require user confirmation,
// even when session permissions like AllowAllBash are enabled.
// These commands can cause irreversible data loss or system damage, and no
// judge may lift them — see gitDiscardingCommands for the recoverable tier.
var destructiveCommands = []string{
	"rm:-rf",
	"rm:-fr",
	"rm:-r",
	"chmod:777",
	"chmod:-R 777",
	":(){ :|:& };:", // fork bomb
	"> /dev/",       // device writes
	"dd:if=",        // direct disk access
	"mkfs",          // filesystem creation
	"fdisk",         // disk partitioning
	// Privilege escalation & persistence — confirm even in autopilot, since a
	// wrong auto-approval here installs a backdoor or survives the session.
	"sudo:",      // run as another user
	"visudo",     // edit sudoers
	"chsh:",      // change the login shell
	"crontab:",   // schedule persistent jobs
	"launchctl:", // macOS launch agents / daemons
}

// gitDiscardingCommands are the git operations that throw work away or rewrite
// history. They are never silently allowed either — but unlike the list above,
// git can bring their effect back (the reflog, other clones), and inside a
// repository they are ordinary tools of the trade. That makes them the one tier
// the AutoPilot judge may weigh against the session's intent instead of costing
// a human interrupt every time; every other gate treats them exactly like the
// destructive list, since none of those has a judge in the loop.
var gitDiscardingCommands = []string{
	"git:reset --hard",
	"git:clean -fd",
	"git:clean -f",
	"git:push -f",
	"git:checkout --",
	"git:stash drop",
	"git:stash clear",
	"git:branch -D",
	"git:branch -d -f",
}

// isDestructiveCommand checks if a bash command matches any destructive pattern.
// Returns true if the command should always require user confirmation.
func isDestructiveCommand(cmd string) bool {
	return matchesBashPatterns(stripBenignRedirects(cmd), destructiveCommands)
}

// isRootOrHomeRemoval reports whether the command contains a recursive rm
// aimed at the filesystem root or the home directory — the circuit breaker
// that even bypass mode cannot skip (CircuitBreakerReason). Substitution
// forms ($(rm -rf ~), backticks) are caught because extractCommandsAST
// descends into them; a command that fails to parse falls back to a coarse
// token scan rather than passing silently.
func isRootOrHomeRemoval(cmd string) bool {
	file := parseBashAST(cmd)
	if file == nil {
		return crudeRootOrHomeRemovalScan(cmd)
	}
	for _, c := range extractCommandsAST(file) {
		if slices.ContainsFunc(recursiveRemovalTargets(c), isRootOrHomePath) {
			return true
		}
	}
	return removesWorkingDirectory(file)
}

// removesWorkingDirectory tracks literal directory changes in their shell scope.
// A child inherits the current directory, but only changes its own copy.
func removesWorkingDirectory(file *syntax.File) bool {
	type frame struct {
		node         syntax.Node
		restoreDir   bool
		atRootOrHome bool
	}
	var stack []frame
	atRootOrHome, found := false, false
	syntax.Walk(file, func(node syntax.Node) bool {
		if node == nil {
			current := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if call, ok := current.node.(*syntax.CallExpr); ok && !found {
				c := extractFromCall(call, false, false)
				switch c.Argv0 {
				case "cd", "pushd":
					atRootOrHome = c.Argv0 == "cd" && len(c.Args) == 0 ||
						len(c.Args) == 1 && isRootOrHomePath(c.Args[0])
				case "popd":
					atRootOrHome = false
				default:
					found = atRootOrHome && slices.ContainsFunc(recursiveRemovalTargets(c), isWorkingDirContents)
				}
			}
			if current.restoreDir {
				atRootOrHome = current.atRootOrHome
			}
			return true
		}
		if found {
			return false
		}

		isolated := false
		switch n := node.(type) {
		case *syntax.Subshell, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.CoprocClause, *syntax.FuncDecl:
			isolated = true
		case *syntax.Stmt:
			isolated = n.Background
			if len(stack) > 0 {
				if parent, ok := stack[len(stack)-1].node.(*syntax.BinaryCmd); ok {
					isolated = isolated || parent.Op == syntax.Pipe || parent.Op == syntax.PipeAll
				}
			}
		}
		stack = append(stack, frame{node: node, restoreDir: isolated, atRootOrHome: atRootOrHome})
		return true
	})
	return found
}

func recursiveRemovalTargets(c parsedCommand) []string {
	name, args := c.Name, c.Args
	// Unwrap sudo and any neutral wrapper it exposes.
	for (name == "sudo" || safeWrapperCommands[name]) && len(args) > 0 {
		for len(args) > 0 && !looksLikeCommand(args[0]) {
			args = args[1:]
		}
		if len(args) == 0 {
			break
		}
		name, args = filepath.Base(args[0]), args[1:]
	}
	if name != "rm" {
		return nil
	}
	recursive := false
	var targets []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			recursive = recursive || arg == "--recursive" ||
				!strings.HasPrefix(arg, "--") && strings.ContainsAny(arg, "rR")
			continue
		}
		targets = append(targets, arg)
	}
	if !recursive {
		return nil
	}
	return targets
}

// crudeRootOrHomeRemovalScan is the parse-failure fallback for
// isRootOrHomeRemoval: a flat token scan that trades precision for never
// letting an unparseable root/home removal through.
func crudeRootOrHomeRemovalScan(cmd string) bool {
	hasRM, recursive, rootHome := false, false, false
	for f := range strings.FieldsSeq(cmd) {
		switch {
		case f == "rm" || strings.HasSuffix(f, "/rm"):
			hasRM = true
		case strings.HasPrefix(f, "-") && strings.ContainsAny(f, "rR"):
			recursive = true
		case isRootOrHomePath(f):
			rootHome = true
		}
	}
	return hasRM && recursive && rootHome
}

// isRootOrHomePath reports whether an rm target denotes the filesystem root
// or the home directory itself (including ~/*-style glob forms). Paths BELOW
// home ("~/project") are ordinary destructive targets, not circuit-breaker ones.
func isRootOrHomePath(target string) bool {
	if target == "/" || target == "/*" {
		return true
	}
	t := strings.TrimSuffix(target, "/*")
	t = strings.TrimSuffix(t, "/")
	switch t {
	case "~", "$HOME", "${HOME}":
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if t == strings.TrimSuffix(home, "/") {
			return true
		}
	}
	return false
}

// isWorkingDirContents reports whether an rm target names the current
// directory itself or all of its entries.
func isWorkingDirContents(target string) bool {
	switch strings.TrimSuffix(target, "/") {
	case ".", "*", "./*", ".*", "./.*":
		return true
	}
	return false
}

// isGitDiscardingCommand reports whether the command is a git operation that
// discards work — confirmation-worthy, but recoverable, so the judge may weigh
// it. "git push --force" is matched by parsing the flags rather than by pattern,
// so "--force-with-lease" and "--force-if-includes" stay out of it. One parse of
// the command line covers both checks; this runs on every tool call.
func isGitDiscardingCommand(cmd string) bool {
	for _, normalized := range normalizedBashCommands(cmd) {
		if matchesAnyPattern(normalized, gitDiscardingCommands) {
			return true
		}
		if after, ok := strings.CutPrefix(normalized, "git:push "); ok &&
			slices.Contains(strings.Fields(after), "--force") {
			return true
		}
	}
	return false
}

func matchesBashPatterns(cmd string, patterns []string) bool {
	for _, normalized := range normalizedBashCommands(cmd) {
		if matchesAnyPattern(normalized, patterns) {
			return true
		}
	}
	return false
}

func matchesAnyPattern(normalized string, patterns []string) bool {
	for _, pattern := range patterns {
		if strings.Contains(normalized, pattern) {
			return true
		}
	}
	return false
}

// readOnlyDestructivePatterns is oh-my-pi's DESTRUCTIVE_PATTERNS, ported
// verbatim from packages/coding-agent/examples/extensions/plan-mode.ts. A shell
// command is read-only unless one of these patterns matches it: the classifier
// is fail-open, exactly as in oh-my-pi, so a command nobody anticipated still
// counts as a read. oh-my-pi's SAFE_COMMANDS list is not ported because it can
// never change the verdict — a command on it passes only by not matching this
// list.
var readOnlyDestructivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\b`),
	regexp.MustCompile(`(?i)\brmdir\b`),
	regexp.MustCompile(`(?i)\bmv\b`),
	regexp.MustCompile(`(?i)\bcp\b`),
	regexp.MustCompile(`(?i)\bmkdir\b`),
	regexp.MustCompile(`(?i)\btouch\b`),
	regexp.MustCompile(`(?i)\bchmod\b`),
	regexp.MustCompile(`(?i)\bchown\b`),
	regexp.MustCompile(`(?i)\bchgrp\b`),
	regexp.MustCompile(`(?i)\bln\b`),
	regexp.MustCompile(`(?i)\btee\b`),
	regexp.MustCompile(`(?i)\btruncate\b`),
	regexp.MustCompile(`(?i)\bdd\b`),
	regexp.MustCompile(`(?i)\bshred\b`),
	// ">" that is neither "<>" nor ">>". Go's regexp has no lookahead, so
	// oh-my-pi's (?!>) becomes an explicit next-character check.
	regexp.MustCompile(`[^<]>(?:[^>]|$)`),
	regexp.MustCompile(`>>`),
	regexp.MustCompile(`(?i)\bnpm\s+(install|uninstall|update|ci|link|publish)`),
	regexp.MustCompile(`(?i)\byarn\s+(add|remove|install|publish)`),
	regexp.MustCompile(`(?i)\bpnpm\s+(add|remove|install|publish)`),
	regexp.MustCompile(`(?i)\bpip\s+(install|uninstall)`),
	regexp.MustCompile(`(?i)\bapt(-get)?\s+(install|remove|purge|update|upgrade)`),
	regexp.MustCompile(`(?i)\bbrew\s+(install|uninstall|upgrade)`),
	regexp.MustCompile(`(?i)\bgit\s+(add|commit|push|pull|merge|rebase|reset|checkout\s+-b|branch\s+-[dD]|stash|cherry-pick|revert|tag|init|clone)`),
	regexp.MustCompile(`(?i)\bsudo\b`),
	regexp.MustCompile(`(?i)\bsu\b`),
	regexp.MustCompile(`(?i)\bkill\b`),
	regexp.MustCompile(`(?i)\bpkill\b`),
	regexp.MustCompile(`(?i)\bkillall\b`),
	regexp.MustCompile(`(?i)\breboot\b`),
	regexp.MustCompile(`(?i)\bshutdown\b`),
	regexp.MustCompile(`(?i)\bsystemctl\s+(start|stop|restart|enable|disable)`),
	regexp.MustCompile(`(?i)\bservice\s+\S+\s+(start|stop|restart)`),
	regexp.MustCompile(`(?i)\b(vim?|nano|emacs|code|subl)\b`),
}

// benignRedirect is a redirect that writes nothing: output going to /dev/null,
// or a file descriptor duplicated onto another. oh-my-pi's patterns call any
// ">" a write; these two forms are stripped first so a read-only command that
// silences or merges its output stays a read. "> file" and ">> file" are
// untouched.
var benignRedirect = regexp.MustCompile(`(?:[0-9]|&)?>>?&?\s*/dev/null\b|(?:[0-9]|&)?>>?&\s*[0-9-]+`)

// stripBenignRedirects removes the harmless redirects in cmd, leaving the rest
// exactly as written.
func stripBenignRedirects(cmd string) string {
	return benignRedirect.ReplaceAllString(cmd, " ")
}

// IsReadOnlyBashCommand reports whether a shell invocation runs without asking:
// it matches no readOnlyDestructivePatterns. The classifier is a prompt guard,
// not a sandbox. oh-my-pi treats an unlisted command as a read, so any command
// not named above runs unprompted, in every mode.
//
// Quoted text is data, not syntax: `rg "truncate"` searches for the word, it
// does not run truncate. It is masked before matching, except for the arguments
// of commands that execute their operands (sh -c, eval, sudo, ssh, xargs, the
// interpreters), where quoting makes nothing inert.
func IsReadOnlyBashCommand(cmd string) bool {
	cmd = stripBenignRedirects(cmd)
	file := parseBashAST(cmd)
	if file == nil {
		// Unparsable: keep the conservative whole-text match.
		return !matchesDestructive(cmd)
	}
	if matchesDestructive(quotedData(cmd, file)) {
		return false
	}
	return !matchesDestructive(codeRunnerArgs(file))
}

func matchesDestructive(text string) bool {
	for _, pattern := range readOnlyDestructivePatterns {
		if pattern.MatchString(text) {
			return true
		}
	}
	return false
}

// quotedData blanks the quoted literal spans of cmd. Single quotes are inert,
// and inside double quotes only expansions run, so command and process
// substitutions stay visible.
func quotedData(cmd string, file *syntax.File) string {
	out := []byte(cmd)
	var keep [][2]int
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.SglQuoted:
			maskSpan(out, n.Pos(), n.End())
		case *syntax.DblQuoted:
			maskSpan(out, n.Pos(), n.End())
		case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp, *syntax.ParamExp:
			keep = append(keep, [2]int{int(n.Pos().Offset()), int(n.End().Offset())})
		}
		return true
	})
	for _, span := range keep {
		if span[0] >= 0 && span[1] <= len(cmd) && span[0] < span[1] {
			copy(out[span[0]:span[1]], cmd[span[0]:span[1]])
		}
	}
	return string(out)
}

func maskSpan(out []byte, from, to syntax.Pos) {
	start, end := int(from.Offset()), int(to.Offset())
	if start < 0 {
		start = 0
	}
	if end > len(out) {
		end = len(out)
	}
	for i := start; i < end; i++ {
		out[i] = ' '
	}
}

// codeRunnerArgs returns the operand text of every command that runs what it
// is handed: a shell's -c script, eval, sudo, ssh, xargs, an interpreter. That
// text stays live inside quotes, so it is matched as written.
func codeRunnerArgs(file *syntax.File) string {
	var b strings.Builder
	for _, c := range extractCommandsAST(file) {
		name, args := c.Name, c.Args
		for (safeWrapperCommands[name] || execWrapperCommands[name]) && len(args) > 0 {
			next := 0
			for next < len(args) && !looksLikeCommand(args[next]) {
				next++
			}
			if next == len(args) {
				break
			}
			name, args = filepath.Base(args[next]), args[next+1:]
		}
		if !runsCode(name) && name != "awk" {
			continue
		}
		b.WriteString(strings.Join(args, " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// CommonAllowPatterns contains commonly allowed patterns.
var CommonAllowPatterns = []string{
	"Bash(git:*)",
	"Bash(npm:*)",
	"Bash(yarn:*)",
	"Bash(pnpm:*)",
	"Bash(go:*)",
	"Bash(make:*)",
	"Bash(ls:*)",
	"Bash(cat:*)",
	"Bash(head:*)",
	"Bash(tail:*)",
	"Bash(pwd)",
}

// ---------------------------------------------------------------------------
// Bypass-immune path safety checks
// Inspired by Claude Code's checkPathSafetyForAutoEdit — these checks cannot
// be bypassed by session permissions or allow rules.
// ---------------------------------------------------------------------------

// sensitiveDirectories are directory names that should always require
// confirmation when editing files within them. They contain configuration or
// metadata that, if tampered with, can execute code or break tooling.
var sensitiveDirectories = []string{
	".git",    // Git hooks can execute arbitrary code
	".claude", // Claude Code configuration
	".san",    // San configuration
	".vscode", // VS Code extensions, launch configs
	".idea",   // JetBrains IDE configs
	".ssh",    // SSH keys and config
	".aws",    // AWS credentials
	".gnupg",  // GPG keys
	".kube",   // Kubernetes configs
}

// sensitiveFiles are specific filenames (basenames) that should always require
// confirmation because they can execute code on shell startup or contain
// credentials.
var sensitiveFiles = map[string]string{
	".bashrc":             "shell startup script",
	".bash_profile":       "shell startup script",
	".zshrc":              "shell startup script",
	".zprofile":           "shell startup script",
	".profile":            "shell startup script",
	".zshenv":             "shell startup script",
	".login":              "shell startup script",
	".gitconfig":          "git configuration (hooks, aliases)",
	".gitmodules":         "git submodule config",
	".npmrc":              "npm config (may contain auth tokens)",
	".pypirc":             "PyPI config (may contain auth tokens)",
	".netrc":              "network credentials",
	".docker/config.json": "Docker credentials",
}

// isSensitivePath checks if a file path points to a sensitive location that
// requires user confirmation (unrecoverable tier; bypass mode skips it).
// Returns a human-readable reason if sensitive, or empty string if safe.
func isSensitivePath(filePath string) string {
	if reason := sensitivePathReason(cleanPath(filePath)); reason != "" {
		return reason
	}
	return sensitivePathReason(resolvePath(filePath))
}

func sensitivePathReason(filePath string) string {
	if userDir := confdir.UserDir(); userDir != "" {
		if rel, err := filepath.Rel(userDir, filePath); err == nil && rel != "." && filepath.IsLocal(rel) {
			return "~/.config/san/ directory"
		}
	}

	// Check each path component for sensitive directories
	parts := strings.Split(filePath, string(os.PathSeparator))
	for _, part := range parts {
		for _, dir := range sensitiveDirectories {
			if part == dir {
				return dir + "/ directory"
			}
		}
	}

	// Check basename against sensitive files
	basename := filepath.Base(filePath)
	if reason, ok := sensitiveFiles[basename]; ok {
		return basename + " (" + reason + ")"
	}

	// Check two-level paths like ".docker/config.json"
	if len(parts) >= 2 {
		twoLevel := parts[len(parts)-2] + "/" + basename
		if reason, ok := sensitiveFiles[twoLevel]; ok {
			return twoLevel + " (" + reason + ")"
		}
	}

	return ""
}

// ---------------------------------------------------------------------------
// Enhanced bash security checks
// Inspired by Claude Code's bashSecurity.ts — detects obfuscation, injection,
// and other shell security issues beyond simple destructive patterns.
// ---------------------------------------------------------------------------

// zshDangerousCommands are Zsh-specific builtins that can bypass restrictions
// or access system resources directly.
var zshDangerousCommands = []string{
	"zmodload", // Load kernel modules
	"emulate",  // Change shell emulation mode
	"sysopen",  // Direct file descriptor access
	"sysread",  // Direct system read
	"syswrite", // Direct system write
	"sysseek",  // Direct seek
	"zpty",     // Pseudo-terminal control
	"ztcp",     // Raw TCP connections
	"zsocket",  // Unix socket access
	"zf_rm",    // Bypass safe rm
	"zf_mv",    // Bypass safe mv
	"zf_ln",    // Bypass safe ln
	"zf_chmod", // Direct chmod
	"zf_chown", // Direct chown
}

// bashSecurityPatterns defines patterns that indicate potential shell injection
// or obfuscation attempts.
var bashSecurityPatterns = []struct {
	check  func(string) bool
	reason string
}{
	{hasCommandSubstitution, "command substitution detected"},
	{hasObfuscatedFlags, "obfuscated flags detected"},
	{hasControlCharacters, "control characters detected"},
	{hasIFSInjection, "IFS injection detected"},
	{hasZshDangerousCommand, "zsh dangerous command"},
	{hasProcEnvironAccess, "/proc/environ access"},
	{hasSuspiciousRedirection, "suspicious redirection"},
}

func checkBashSecurity(cmd string) string {
	// AST-based checks first (more accurate, structural analysis)
	if file := parseBashAST(cmd); file != nil {
		if reason := checkASTSecurity(file); reason != "" {
			return reason
		}
	}

	// Regex-based checks as fallback / catch-all
	for _, p := range bashSecurityPatterns {
		if p.check(cmd) {
			return p.reason
		}
	}
	return ""
}

func hasCommandSubstitution(cmd string) bool {
	// Detect $() and backtick substitution in dangerous contexts
	// Allow simple $(cmd) but flag nested/complex patterns
	depth := 0
	for i := 0; i < len(cmd)-1; i++ {
		if cmd[i] == '$' && cmd[i+1] == '(' {
			depth++
			if depth > 1 {
				return true // Nested command substitution
			}
		}
		if cmd[i] == ')' && depth > 0 {
			depth--
		}
	}
	// Backtick substitution inside variable assignments
	if strings.Contains(cmd, "eval ") && (strings.Contains(cmd, "$(") || strings.Contains(cmd, "`")) {
		return true
	}
	return false
}

func hasObfuscatedFlags(cmd string) bool {
	// Detect backslash-escaped whitespace between flag characters
	// e.g., "r\m -r\f" to bypass pattern matching
	for i := 0; i < len(cmd)-1; i++ {
		if cmd[i] == '\\' {
			next := cmd[i+1]
			// Backslash followed by a letter mid-word (obfuscation attempt)
			if next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' {
				// Check if this is within a flag-like context (after -)
				before := strings.TrimRight(cmd[:i], " \t")
				if len(before) > 0 && before[len(before)-1] == '-' {
					return true
				}
			}
		}
	}
	return false
}

func hasControlCharacters(cmd string) bool {
	for _, r := range cmd {
		// ASCII control chars except common ones (tab, newline, carriage return)
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return true
		}
		// Unicode zero-width characters used for obfuscation
		if r == 0x200B || r == 0x200C || r == 0x200D || r == 0xFEFF {
			return true
		}
	}
	return false
}

func hasIFSInjection(cmd string) bool {
	return strings.Contains(cmd, "IFS=") || strings.Contains(cmd, "IFS =")
}

func hasZshDangerousCommand(cmd string) bool {
	// Split on &&, ;, then split each result on | for pipe segments
	segments := extractBashCommands(cmd)
	var expanded []string
	for _, seg := range segments {
		for pipePart := range strings.SplitSeq(seg, "|") {
			if s := strings.TrimSpace(pipePart); s != "" {
				expanded = append(expanded, s)
			}
		}
	}

	for _, c := range expanded {
		parts := strings.Fields(c)
		if len(parts) == 0 {
			continue
		}
		if slices.Contains(zshDangerousCommands, filepath.Base(parts[0])) {
			return true
		}
	}
	return false
}

func hasProcEnvironAccess(cmd string) bool {
	return strings.Contains(cmd, "/proc/") && strings.Contains(cmd, "environ")
}

func hasSuspiciousRedirection(cmd string) bool {
	// Detect output redirection to sensitive system paths
	suspiciousPaths := []string{
		"> /etc/", ">> /etc/",
		"> /dev/sd", ">> /dev/sd",
		"> /dev/nvme", ">> /dev/nvme",
		"> ~/.ssh/", ">> ~/.ssh/",
		"> ~/.bashrc", ">> ~/.bashrc",
		"> ~/.zshrc", ">> ~/.zshrc",
		"> ~/.profile", ">> ~/.profile",
	}
	lower := strings.ToLower(cmd)
	for _, p := range suspiciousPaths {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}
