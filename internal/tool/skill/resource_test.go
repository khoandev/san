package skill

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genai-io/sdk-go/pkg/ai"

	"github.com/genai-io/san/internal/core"
	"github.com/genai-io/san/internal/resource"
	skillpkg "github.com/genai-io/san/internal/skill"
	"github.com/genai-io/san/internal/tool"
)

// testSkill builds a registry holding one enabled skill with a reference file.
func testSkill(t *testing.T) (context.Context, string) {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "demo")
	refs := filepath.Join(skillDir, "references")
	if err := os.MkdirAll(refs, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(skillDir, "SKILL.md")
	body := "---\nname: demo\ndescription: Demo skill\n---\n\nDemo instructions.\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refs, "guide.md"), []byte("reference body"), 0o644); err != nil {
		t.Fatal(err)
	}
	sk := &skillpkg.Skill{
		Name:        "demo",
		Description: "Demo skill",
		FilePath:    path,
		SkillDir:    skillDir,
		State:       skillpkg.StateEnable,
	}
	registry := skillpkg.NewRegistryForTest(map[string]*skillpkg.Skill{"demo": sk}, nil, nil)
	return skillpkg.WithRegistry(context.Background(), registry), skillDir
}

func resourceTarget(path string) resource.Target { return resource.Target{Path: path} }

func readOptions() resource.ReadOptions { return resource.ReadOptions{} }

func TestSkillReadMatchesToolBody(t *testing.T) {
	ctx, _ := testSkill(t)

	doc, err := (&Handler{}).Read(ctx, resourceTarget("demo"), readOptions())
	if err != nil {
		t.Fatalf("Read(skill://demo): %v", err)
	}
	toolBody := (&SkillTool{}).Execute(ctx, map[string]any{"skill": "demo"}, "").Output
	if doc.Text != toolBody {
		t.Errorf("skill:// body differs from the Skill tool body:\n%s\n---\n%s", doc.Text, toolBody)
	}
	if doc.FilePath == "" || doc.Observed {
		t.Errorf("document = %+v, want a file path and no observation", doc)
	}
}

func TestSkillReadReference(t *testing.T) {
	ctx, _ := testSkill(t)

	doc, err := (&Handler{}).Read(ctx, resourceTarget("demo/references/guide.md"), readOptions())
	if err != nil {
		t.Fatalf("Read(skill://demo/references/guide.md): %v", err)
	}
	if doc.Text != "reference body" {
		t.Errorf("Text = %q, want the reference file", doc.Text)
	}
	if doc.Size != int64(len("reference body")) {
		t.Errorf("Size = %d", doc.Size)
	}
}

func TestSkillReadRejectsTraversal(t *testing.T) {
	ctx, _ := testSkill(t)

	for _, target := range []string{
		"demo/references/../SKILL.md",
		"demo/../demo/SKILL.md",
		"demo/references/",
		"demo/secrets/note.txt",
	} {
		if _, err := (&Handler{}).Read(ctx, resourceTarget(target), readOptions()); err == nil {
			t.Errorf("Read(skill://%s) succeeded, want an error", target)
		}
	}
}

func TestSkillListAndAlreadyLoaded(t *testing.T) {
	ctx, _ := testSkill(t)

	doc, err := (&Handler{}).Read(ctx, resourceTarget(""), readOptions())
	if err != nil {
		t.Fatalf("Read(skill://): %v", err)
	}
	if !strings.Contains(doc.Text, "demo — Demo skill") {
		t.Errorf("listing = %q, want the enabled skill", doc.Text)
	}

	msgs := func() []core.Message {
		return []core.Message{{Role: ai.RoleUser, Content: ai.TextContent("<command-name>demo</command-name>")}}
	}
	inlined := tool.WithMessagesGetter(ctx, msgs)
	doc, err = (&Handler{}).Read(inlined, resourceTarget("demo"), readOptions())
	if err != nil {
		t.Fatalf("Read(already inlined): %v", err)
	}
	if !strings.HasPrefix(doc.Text, "<skill-already-loaded") {
		t.Errorf("Text = %q, want the already-loaded body", doc.Text)
	}
}

func TestSkillReadUnknown(t *testing.T) {
	ctx, _ := testSkill(t)

	if _, err := (&Handler{}).Read(ctx, resourceTarget("missing"), readOptions()); err == nil {
		t.Fatal("Read(skill://missing) succeeded, want an error")
	}
}
