package session

import (
	"context"

	"github.com/genai-io/san/internal/localfs"
	"github.com/genai-io/san/internal/planfs"
)

// PlansDir publishes the current session if needed and returns its plans
// directory, the only location plan mode may write to.
func (s *Session) PlansDir(ctx context.Context) (string, error) {
	if err := s.Save(ctx); err != nil {
		return "", err
	}
	return s.store.PlansDir(s.ID()), nil
}

// PlansDir holds the session-local plan artifacts alongside the session's
// other assets. Invalid identifiers return no path.
func (s *Store) PlansDir(id string) string {
	if ValidateStorageID(id) != nil {
		return ""
	}
	return planfs.Dir(s.sessionDir(id))
}

// LocalDir holds the session scratch space alongside the session's other
// assets. Invalid identifiers return no path.
func (s *Store) LocalDir(id string) string {
	if ValidateStorageID(id) != nil {
		return ""
	}
	return localfs.Dir(s.sessionDir(id))
}
