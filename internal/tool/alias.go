package tool

import "github.com/genai-io/san/internal/core"

// wireToolAliases are the lowercase names OpenCode's free-tier gateway requires
// in a request's tool roster (see llm.opencodeGateTools). The gateway accepts
// names only, but a model served that way may address a tool by one of these
// spellings. The runtime registers an alias so such a call reaches San's tool
// of the same purpose instead of failing as unknown.
//
// "bash" is logical: the host may register the shell slot as Bash, Fish or
// PowerShell, so the alias attaches to whichever one is present.
var wireToolAliases = []struct{ alias, name string }{
	{"bash", ""},
	{"edit", ToolEdit},
	{"read", ToolRead},
}

// shellToolNames is the order the shell slot is resolved in: the alias names
// the Bash concept, not the interpreter the host happens to run.
var shellToolNames = []string{ToolBash, ToolFish, ToolPowerShell}

func isWireAlias(name string) bool {
	for _, a := range wireToolAliases {
		if a.alias == name {
			return true
		}
	}
	return false
}

// AddWireAliases registers the wire aliases for every canonical tool the set
// currently holds, and reports alias → canonical so the permission gate can
// name the tool a rule knows. A missing canonical tool gets no alias, so a
// disabled Bash stays undispatchable under either spelling.
func AddWireAliases(tools *core.Tools) map[string]string {
	registered := make(map[string]string, len(wireToolAliases))
	for _, a := range wireToolAliases {
		name := a.name
		if name == "" {
			name = registeredShell(tools)
		}
		if name == "" || tools.Get(name) == nil {
			continue
		}
		tools.Add(aliasTool{Tool: tools.Get(name), name: a.alias}, "wire-alias:"+a.alias)
		registered[a.alias] = name
	}
	return registered
}

func registeredShell(tools *core.Tools) string {
	for _, name := range shellToolNames {
		if tools.Get(name) != nil {
			return name
		}
	}
	return ""
}

// WithoutWireAliases drops alias schemas from an offered roster. The aliases
// exist for dispatch; OpenCode's stub padding supplies the wire entry, so
// offering the full schema under both names would only spend prompt tokens.
func WithoutWireAliases(schemas []core.ToolSchema) []core.ToolSchema {
	out := make([]core.ToolSchema, 0, len(schemas))
	for _, schema := range schemas {
		if !isWireAlias(schema.Name) {
			out = append(out, schema)
		}
	}
	return out
}

// aliasTool is a registered tool under its wire spelling: the schema is
// renamed, the execution is the canonical tool's.
type aliasTool struct {
	core.Tool
	name string
}

func (a aliasTool) Schema() core.ToolSchema {
	schema := a.Tool.Schema()
	schema.Name = a.name
	return schema
}
