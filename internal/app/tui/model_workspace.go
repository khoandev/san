// Reactions to workspace changes: cwd switch (Bash `cd`), file-change
// notifications fed to hooks, project-context
// reload when cwd changes, persona reload when the user edits a persona file,
// and FileWatcher setup off the SessionStart hook outcome.
package tui

import (
	"context"

	"github.com/genai-io/san/internal/app/tui/chat"
	"github.com/genai-io/san/internal/core/system"
	"github.com/genai-io/san/internal/hook"
	"github.com/genai-io/san/internal/infra/proc"
	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/persona"
	"github.com/genai-io/san/internal/planfs"
	"github.com/genai-io/san/internal/resource"
)

// installLinkResolver points Markdown link resolution at one workspace and
// session. The session directories let plan:// and local:// links locate their
// backing files; an empty directory simply leaves those targets unchanged.
func installLinkResolver(cwd, plansDir, localDir string) {
	ctx := resource.WithCWD(context.Background(), cwd)
	if plansDir != "" {
		ctx = planfs.WithDir(ctx, plansDir)
	}
	if localDir != "" {
		ctx = localfs.WithDir(ctx, localDir)
	}
	chat.SetLinkResolver(func(href string) string { return chat.ResolveHref(ctx, href) })
}

// refreshLinkResolver re-points link resolution at the current workspace and
// session. Call it whenever either changes.
func (m *model) refreshLinkResolver() {
	var plansDir, localDir string
	if m.features.SessionStore != nil && m.sessionID() != "" {
		plansDir = m.features.SessionStore.PlansDir(m.sessionID())
		localDir = m.features.SessionStore.LocalDir(m.sessionID())
	}
	installLinkResolver(m.env.CWD, plansDir, localDir)
}

func (m *model) changeCwd(newCwd string) {
	if newCwd == "" || newCwd == m.env.CWD {
		return
	}
	oldCwd := m.env.CWD
	m.env.CWD = newCwd
	m.env.IsGit = m.features.Setting.IsGitRepo(newCwd)
	m.refreshLinkResolver()
	// Publish only after both facts are resolved. The running agent's tools
	// and reviewer must see the new workspace without waiting for a rebuild.
	m.refreshAutopilotSnapshot()
	if m.features.Agent != nil {
		if sys := m.features.Agent.System(); sys != nil {
			sys.Use(system.EnvironmentSection(system.Environment{Cwd: newCwd, Shell: proc.DefaultShellName()}), "cwd_changed")
		}
	}
	m.userInput.HandleCwdChange(newCwd)
	m.env.ClearCachedInstructions()
	m.refreshMemoryContext(newCwd, "cwd_changed")
	m.ReloadProjectContext(newCwd)
	m.ReconfigureAgentTool()
	m.features.Hook.SetCwd(newCwd)
	m.features.Hook.ExecuteAsync(hook.CwdChanged, hook.HookInput{OldCwd: oldCwd, NewCwd: newCwd})
}

func (m *model) fireFileChanged(filePath, source string) {
	if filePath == "" {
		return
	}
	m.features.Hook.ExecuteAsync(hook.FileChanged, hook.HookInput{FilePath: filePath, Source: source, Event: "change"})
}

func (m *model) ReloadProjectContext(cwd string) {
	// cwd changed: discover the new project's plugins, then rebuild the project
	// feature services that depend on them and re-point at them.
	m.noteUntrustedWorkspace(cwd)
	discoverPlugins(cwd)
	m.reloadProjectFeatures(cwd)
	m.env.ShowGitBar = m.features.Setting.Snapshot().ShowGitBar()
	m.syncSettingsToHookEngine()
	m.applyPersonaSkills()
	m.applyPersonaAgents()
	if m.features.Reminder != nil {
		m.features.Reminder.RequeueSystemReminders()
	}
}

func (m *model) reloadPersonasIfChanged(filePath string) {
	if !persona.IsPersonaFile(m.env.CWD, filePath) {
		return
	}
	m.features.Persona.Reload()
	m.applyPersonaSkills()
	m.applyPersonaAgents()
	m.ReconfigureAgentTool()
}

func (m *model) applyStartupHookOutcome(outcome hook.HookOutcome) {
	if outcome.InitialUserMessage != "" && m.env.InitialPrompt == "" && len(m.conv.Messages) == 0 {
		m.env.InitialPrompt = outcome.InitialUserMessage
	}
	if len(outcome.WatchPaths) == 0 {
		return
	}
	if m.fileWatcher == nil {
		m.fileWatcher = newFileWatcher(m.features.Hook, func(outcome hook.HookOutcome) {
			if outcome.InitialUserMessage != "" {
				m.asyncHookQueue.push(asyncHookRewake{Notice: "File watcher hook triggered", Context: []string{outcome.InitialUserMessage}})
			}
		})
	}
	m.fileWatcher.setPaths(outcome.WatchPaths)
}
