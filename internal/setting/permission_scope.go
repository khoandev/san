package setting

import (
	"maps"
	"path/filepath"

	"github.com/genai-io/san/internal/resource"
	"github.com/genai-io/san/internal/tool/fs/sloppy"
)

// PermissionPaths returns a copy with native file paths resolved against the
// execution directory. It never changes the arguments passed to the tool.
func PermissionPaths(name string, args map[string]any, cwd string) map[string]any {
	switch name {
	case "Read", "Write":
		path, _ := args["file_path"].(string)
		if path == "" || filepath.IsAbs(path) || cwd == "" || resource.Parse(path).Scheme != resource.FileScheme {
			return args
		}
		resolved := maps.Clone(args)
		resolved["file_path"] = filepath.Join(cwd, path)
		return resolved
	case "Edit":
		if cwd == "" {
			return args
		}
		paths := sloppy.TargetPaths(editPayloadString(args))
		if len(paths) == 0 {
			return args
		}
		resolved := make([]string, len(paths))
		changed := false
		for i, path := range paths {
			resolved[i] = path
			if !filepath.IsAbs(path) && resource.Parse(path).Scheme == resource.FileScheme {
				resolved[i] = filepath.Join(cwd, path)
				changed = true
			}
		}
		if !changed {
			return args
		}
		clone := maps.Clone(args)
		clone[editPathsKey] = resolved
		return clone
	default:
		return args
	}
}

// ScopedPermissions keeps rule matching on both the submitted and execution
// paths while safety checks see only the execution path.
type ScopedPermissions struct {
	Data *Data
	CWD  string
}

// sameRulePaths reports whether resolution left the call's targets unchanged.
func sameRulePaths(name string, submitted, resolved map[string]any) bool {
	submittedPaths := ruleFilePaths(name, submitted)
	resolvedPaths := ruleFilePaths(name, resolved)
	if len(submittedPaths) != len(resolvedPaths) {
		return false
	}
	for i := range submittedPaths {
		if submittedPaths[i] != resolvedPaths[i] {
			return false
		}
	}
	return true
}

func (s ScopedPermissions) prepare(name string, args map[string]any) (*Data, map[string]any) {
	resolved := PermissionPaths(name, args, s.CWD)
	if sameRulePaths(name, args, resolved) {
		return s.Data, resolved
	}
	data := *s.Data
	// Preserve original-path matches without changing deny/ask/allow precedence.
	extend := func(rules []string, matched bool) []string {
		if matched {
			return append(append([]string(nil), rules...), name+"(**)")
		}
		return rules
	}
	data.Permissions.Deny = extend(data.Permissions.Deny, matchAnyForm(name, args, data.Permissions.Deny) != "")
	data.Permissions.Ask = extend(data.Permissions.Ask, matchAnyForm(name, args, data.Permissions.Ask) != "")
	_, allowed := MatchAllowList(name, cleanPathArgs(name, args), data.Permissions.Allow)
	data.Permissions.Allow = extend(data.Permissions.Allow, allowed)
	return &data, resolved
}
func (s ScopedPermissions) DenyRule(name string, args map[string]any) string {
	data, resolved := s.prepare(name, args)
	return data.DenyRule(name, resolved)
}
func (s ScopedPermissions) HasPermissionToUseTool(name string, args map[string]any, session *SessionPermissions) PermissionDecision {
	data, resolved := s.prepare(name, args)
	return data.HasPermissionToUseTool(name, resolved, session)
}
func (s ScopedPermissions) CanApproveByHook(name string, args map[string]any, session *SessionPermissions) bool {
	data, resolved := s.prepare(name, args)
	return data.CanApproveByHook(name, resolved, session)
}
