// Package register imports every tool sub-package for its init() side effect,
// so a blank import of this package registers all built-in tools. The resource
// handlers with no tool owner are imported here too, so every host that serves
// the built-in toolset serves their schemes.
package register

import (
	_ "github.com/genai-io/san/internal/resource/artifact"
	_ "github.com/genai-io/san/internal/resource/conflict"
	_ "github.com/genai-io/san/internal/resource/help"
	_ "github.com/genai-io/san/internal/resource/local"
	_ "github.com/genai-io/san/internal/tool/agent"
	_ "github.com/genai-io/san/internal/tool/ask"
	_ "github.com/genai-io/san/internal/tool/fs"
	_ "github.com/genai-io/san/internal/tool/plan"
	_ "github.com/genai-io/san/internal/tool/reviewskill"
	_ "github.com/genai-io/san/internal/tool/skill"
	_ "github.com/genai-io/san/internal/tool/todo"
	_ "github.com/genai-io/san/internal/tool/web"
)
