package input

import (
	"testing"

	"github.com/genai-io/san/internal/setting"
	"github.com/genai-io/san/internal/skill"
)

func TestSkillCommandInfosRespectsSetting(t *testing.T) {
	on, off := true, false
	registry := skill.NewRegistryForTest(map[string]*skill.Skill{
		"audit": {
			Name:         "audit",
			State:        skill.StateEnable,
			Description:  "Review the current changes",
			ArgumentHint: "<path>",
		},
	}, nil, nil)

	for name, settings := range map[string]*setting.Settings{
		"nil settings": nil,
		"unset":        setting.New(&setting.Data{}),
		"explicit off": setting.New(&setting.Data{SkillCommands: &off}),
	} {
		if got := skillCommandInfos(registry, settings); got != nil {
			t.Errorf("%s: got %+v, want no skill commands", name, got)
		}
	}

	got := skillCommandInfos(registry, setting.New(&setting.Data{SkillCommands: &on}))
	if len(got) != 1 || got[0].Name != "audit" || got[0].Description != "Review the current changes <path>" {
		t.Fatalf("skill commands = %+v, want the enabled audit skill", got)
	}
}
