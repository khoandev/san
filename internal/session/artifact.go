package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// artifactScheme is the model-facing address of a persisted tool result.
const artifactScheme = "artifact://"

// ArtifactRef renders the marker a previewed tool result carries.
func ArtifactRef(callID string) string {
	return "[Full output persisted: " + artifactScheme + callID + "]"
}

// ParseArtifactRef returns the call ID a preview text points at. It accepts the
// current marker and the legacy blobs/tool-result/<session>/<id> marker; the
// caller always resolves the ID inside its own session directory.
func ParseArtifactRef(text string) (string, bool) {
	const legacyPrefix = "blobs/tool-result/"
	if index := strings.Index(text, artifactScheme); index >= 0 {
		rest := text[index+len(artifactScheme):]
		id, _, ok := strings.Cut(rest, "]")
		if !ok || id == "" {
			return "", false
		}
		return id, true
	}
	if index := strings.LastIndex(text, legacyPrefix); index >= 0 {
		rest := text[index+len(legacyPrefix):]
		_, after, ok := strings.Cut(rest, "/")
		if !ok {
			return "", false
		}
		id, _, ok := strings.Cut(after, "]")
		if !ok || id == "" {
			return "", false
		}
		return id, true
	}
	return "", false
}

// ToolResultPath is the blob a persisted tool result occupies.
func (s *Store) ToolResultPath(sessionID, callID string) (string, error) {
	if err := s.checkID(context.Background(), sessionID); err != nil {
		return "", err
	}
	if err := ValidateStorageID(callID); err != nil {
		return "", err
	}
	return filepath.Join(s.toolResultsDir(sessionID), callID), nil
}

// ReadToolResult returns the complete persisted body for a call.
func (s *Store) ReadToolResult(sessionID, callID string) ([]byte, error) {
	path, err := s.ToolResultPath(sessionID, callID)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// ListToolResults returns the persisted call IDs for a session, sorted.
func (s *Store) ListToolResults(sessionID string) ([]string, error) {
	if err := s.checkID(context.Background(), sessionID); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.toolResultsDir(sessionID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	slices.Sort(ids)
	return ids, nil
}
