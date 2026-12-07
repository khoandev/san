package task

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/genai-io/san/internal/resource"
)

// fakeTask is the BackgroundTask surface proc:// reads: identity, status, and
// output. Lifecycle methods are inert.
type fakeTask struct {
	info    TaskInfo
	running bool
}

func (f *fakeTask) GetID() string                        { return f.info.ID }
func (f *fakeTask) GetType() TaskType                    { return f.info.Type }
func (f *fakeTask) GetDescription() string               { return f.info.Description }
func (f *fakeTask) GetStatus() TaskInfo                  { return f.info }
func (f *fakeTask) IsRunning() bool                      { return f.running }
func (f *fakeTask) WaitForCompletion(time.Duration) bool { return true }
func (f *fakeTask) Stop() error                          { return nil }
func (f *fakeTask) Kill() error                          { return nil }
func (f *fakeTask) AppendOutput([]byte)                  {}
func (f *fakeTask) GetOutput() string                    { return f.info.Output }

func TestProcResourceListAndRead(t *testing.T) {
	runs := NewRunSet()
	runs.RegisterTask(&fakeTask{info: TaskInfo{
		ID: "b2", Type: TaskTypeBash, Lifetime: LifetimeJob, Status: StatusRunning,
		Description: "run tests", Output: "line one\nline two\n",
	}})
	runs.RegisterTask(&fakeTask{info: TaskInfo{
		ID: "a1", Type: TaskTypeAgent, Status: StatusCompleted,
		Description: "summarize repo\n more", Result: "done",
	}})
	ctx := WithRunSet(context.Background(), runs)
	handler := &ResourceHandler{}

	list, err := handler.Read(ctx, resource.Target{}, resource.ReadOptions{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	rows := strings.Split(list.Text, "\n")
	if len(rows) != 2 || !strings.HasPrefix(rows[0], "a1\t") || !strings.HasPrefix(rows[1], "b2\t") {
		t.Fatalf("list = %q, want two rows sorted by ID", list.Text)
	}
	if !strings.Contains(rows[0], "agent\tjob\tcompleted\tsummarize repo more") {
		t.Errorf("agent row = %q", rows[0])
	}
	if !strings.Contains(rows[1], "bash\tjob\trunning\trun tests") {
		t.Errorf("bash row = %q", rows[1])
	}

	doc, err := handler.Read(ctx, resource.Target{Path: "b2"}, resource.ReadOptions{})
	if err != nil {
		t.Fatalf("read b2: %v", err)
	}
	for _, want := range []string{"id: b2", "type: bash", "status: running", "output:\nline one\nline two"} {
		if !strings.Contains(doc.Text, want) {
			t.Errorf("detail = %q, want %q", doc.Text, want)
		}
	}

	agent, err := handler.Read(ctx, resource.Target{Path: "a1"}, resource.ReadOptions{})
	if err != nil {
		t.Fatalf("read a1: %v", err)
	}
	if !strings.Contains(agent.Text, "result:\ndone") {
		t.Errorf("agent detail = %q, want the result", agent.Text)
	}

	if _, err := handler.Read(ctx, resource.Target{Path: "missing"}, resource.ReadOptions{}); err == nil {
		t.Error("Read(proc://missing) succeeded, want an error")
	}

	// The handler registers itself, so the router resolves proc:// in the app.
	routed, err := resource.Default().Read(ctx, "proc://", resource.ReadOptions{})
	if err != nil {
		t.Fatalf("router Read(proc://): %v", err)
	}
	if !strings.Contains(routed.Text, "a1") || !strings.Contains(routed.Text, "b2") {
		t.Errorf("router listing = %q, want both tasks", routed.Text)
	}
}
