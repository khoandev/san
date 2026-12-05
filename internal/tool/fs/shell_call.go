package fs

import (
	"fmt"
	"strings"
)

const (
	maxShellSteps    = 10
	maxShellCommands = 20
)

// parseShellCommandGroups reads the two call shapes: one command, or steps of
// independent commands. A step is a dependency group: later steps wait for
// every earlier step to finish. The two shapes are exclusive.
func parseShellCommandGroups(params map[string]any) ([][]string, error) {
	rawCommand := params["command"]
	rawSteps := params["steps"]
	if rawCommand == nil && rawSteps == nil {
		return nil, fmt.Errorf("command is required")
	}
	if rawCommand != nil && rawSteps != nil {
		return nil, fmt.Errorf("command and steps cannot be combined")
	}
	if rawSteps != nil {
		if !macroCommandsEnabled() {
			return nil, fmt.Errorf("macro commands are disabled in settings; send command instead")
		}
		return parseShellSteps(rawSteps)
	}
	command, ok := rawCommand.(string)
	if !ok {
		return nil, fmt.Errorf("command must be a string")
	}
	if strings.TrimSpace(command) == "" {
		return nil, fmt.Errorf("command is required")
	}
	return [][]string{{command}}, nil
}

func parseShellSteps(raw any) ([][]string, error) {
	groups, err := shellStepStrings(raw)
	if err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("steps must contain at least one command")
	}
	if len(groups) > maxShellSteps {
		return nil, fmt.Errorf("steps must contain at most %d groups", maxShellSteps)
	}
	total := 0
	for i, group := range groups {
		if len(group) == 0 {
			return nil, fmt.Errorf("steps[%d] must contain at least one command", i)
		}
		total += len(group)
	}
	if total > maxShellCommands {
		return nil, fmt.Errorf("steps must contain at most %d commands", maxShellCommands)
	}
	return groups, nil
}

func shellStepStrings(raw any) ([][]string, error) {
	switch value := raw.(type) {
	case [][]string:
		groups := make([][]string, 0, len(value))
		for i, group := range value {
			clean, err := cleanShellGroup(group, i)
			if err != nil {
				return nil, err
			}
			groups = append(groups, clean)
		}
		return groups, nil
	case []any:
		groups := make([][]string, 0, len(value))
		for i, item := range value {
			group, ok := item.([]any)
			if !ok {
				if values, ok := item.([]string); ok {
					clean, err := cleanShellGroup(values, i)
					if err != nil {
						return nil, err
					}
					groups = append(groups, clean)
					continue
				}
				return nil, fmt.Errorf("steps[%d] must be an array of commands", i)
			}
			commands := make([]string, 0, len(group))
			for j, command := range group {
				text, ok := command.(string)
				if !ok {
					return nil, fmt.Errorf("steps[%d][%d] must be a string", i, j)
				}
				commands = append(commands, text)
			}
			clean, err := cleanShellGroup(commands, i)
			if err != nil {
				return nil, err
			}
			groups = append(groups, clean)
		}
		return groups, nil
	default:
		return nil, fmt.Errorf("steps must be an array of command arrays")
	}
}

func cleanShellGroup(group []string, index int) ([]string, error) {
	clean := make([]string, 0, len(group))
	for i, command := range group {
		if strings.TrimSpace(command) == "" {
			return nil, fmt.Errorf("steps[%d][%d] must not be empty", index, i)
		}
		clean = append(clean, command)
	}
	return clean, nil
}

func flattenShellSteps(groups [][]string) []string {
	total := 0
	for _, group := range groups {
		total += len(group)
	}
	commands := make([]string, 0, total)
	for _, group := range groups {
		commands = append(commands, group...)
	}
	return commands
}

// formatShellStepsForDisplay names each dependency group in the permission
// preview without changing what will run.
func formatShellStepsForDisplay(groups [][]string) string {
	if len(groups) == 1 && len(groups[0]) == 1 {
		return groups[0][0]
	}
	var out strings.Builder
	for i, group := range groups {
		if len(groups) > 1 {
			if i > 0 {
				out.WriteByte('\n')
			}
			fmt.Fprintf(&out, "# step %d", i+1)
			out.WriteByte('\n')
		}
		for j, command := range group {
			if j > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(command)
		}
	}
	return out.String()
}
