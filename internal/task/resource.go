package task

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/genai-io/san/internal/resource"
)

const schemeProc = "proc"

// ResourceHandler exposes the caller's background tasks as proc:// targets.
// The run set is taken from the tool context, so the handler stays stateless
// and a host without an explicit pool reads the process-wide one.
type ResourceHandler struct{}

func (h *ResourceHandler) Schemes() []string { return []string{schemeProc} }
func (h *ResourceHandler) Describe() string {
	return "background task status and output (proc://, proc://<id>)"
}
func (h *ResourceHandler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *ResourceHandler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	runs := FromContext(ctx)
	if t.Path == "" {
		return &resource.Document{Path: "proc://", Text: renderTaskList(runs.List())}, nil
	}
	task, ok := runs.Get(t.Path)
	if !ok {
		return nil, fmt.Errorf("unknown task: %s", t.Path)
	}
	return &resource.Document{Path: "proc://" + t.Path, Text: renderTaskInfo(task.GetStatus())}, nil
}

// renderTaskList orders tasks by ID so two reads of an unchanged run set are
// byte-identical.
func renderTaskList(tasks []BackgroundTask) string {
	infos := make([]TaskInfo, 0, len(tasks))
	for _, task := range tasks {
		infos = append(infos, task.GetStatus())
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].ID < infos[j].ID })

	var sb strings.Builder
	for _, info := range infos {
		fmt.Fprintf(&sb, "%s\t%s\t%s\t%s\t%s\n",
			info.ID, info.Type, lifetimeLabel(info.Lifetime), info.Status, oneLine(info.Description))
	}
	return strings.TrimSuffix(sb.String(), "\n")
}

// renderTaskInfo is the status snapshot plus the output and result the caller
// would need to decide whether the task is done.
func renderTaskInfo(info TaskInfo) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "id: %s\n", info.ID)
	fmt.Fprintf(&sb, "type: %s\n", info.Type)
	fmt.Fprintf(&sb, "lifetime: %s\n", lifetimeLabel(info.Lifetime))
	fmt.Fprintf(&sb, "status: %s\n", info.Status)
	fmt.Fprintf(&sb, "description: %s\n", oneLine(info.Description))
	if info.Command != "" {
		fmt.Fprintf(&sb, "command: %s\n", info.Command)
	}
	if info.AgentName != "" {
		fmt.Fprintf(&sb, "agent: %s\n", info.AgentName)
	}
	if !info.StartTime.IsZero() {
		fmt.Fprintf(&sb, "started: %s\n", info.StartTime.Format(time.RFC3339))
	}
	if !info.EndTime.IsZero() {
		fmt.Fprintf(&sb, "ended: %s\n", info.EndTime.Format(time.RFC3339))
	}
	if info.Error != "" {
		fmt.Fprintf(&sb, "error: %s\n", info.Error)
	}
	if info.OutputFile != "" {
		fmt.Fprintf(&sb, "output log: %s\n", info.OutputFile)
	}
	if info.OutputError != "" {
		fmt.Fprintf(&sb, "output log error: %s\n", info.OutputError)
	}
	sb.WriteString("\noutput:\n")
	if info.Output == "" {
		sb.WriteString("(none)")
	} else {
		sb.WriteString(strings.TrimSuffix(info.Output, "\n"))
	}
	if info.Result != "" {
		sb.WriteString("\n\nresult:\n")
		sb.WriteString(strings.TrimSuffix(info.Result, "\n"))
	}
	return sb.String()
}

// lifetimeLabel names an agent task's implicit lifetime rather than leaving
// the column blank.
func lifetimeLabel(lifetime Lifetime) string {
	if lifetime == "" {
		return string(LifetimeJob)
	}
	return string(lifetime)
}

// oneLine flattens a description so one task stays one row.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func init() {
	resource.Register(&ResourceHandler{})
}
