// Package optimization tracks the token savings of the /settings → Optimization
// switches for the current session. Counters live in memory, never on disk.
//
// RTK reports its own cumulative savings, so the session figure is the growth
// since the first RTK command of the session. Macro and context pruning add to
// their counters directly at the point where they save work.
package optimization

import (
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"

	"github.com/genai-io/san/internal/setting"
)

// rtkGainTimeout bounds the helper; it only reads RTK's local statistics.
const rtkGainTimeout = 2 * time.Second

// Stats is one session snapshot. Counts are zero until the corresponding
// optimization saves something.
type Stats struct {
	RTKTokensSaved     int
	MacroCommands      int
	ContextTokensSaved int
}

var session struct {
	mu sync.Mutex

	rtkBaseline    int64
	rtkBaselineSet bool
	rtkSaved       int64
	macroCommands  int64
	contextSaved   int64
}

// Snapshot returns the current session counters.
func Snapshot() Stats {
	session.mu.Lock()
	defer session.mu.Unlock()
	return Stats{
		RTKTokensSaved:     int(session.rtkSaved),
		MacroCommands:      int(session.macroCommands),
		ContextTokensSaved: int(session.contextSaved),
	}
}

// Reset clears every counter and forgets the RTK baseline, so the next RTK
// command starts a fresh measurement. Called on /clear and /new.
func Reset() {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.rtkBaseline = 0
	session.rtkBaselineSet = false
	session.rtkSaved = 0
	session.macroCommands = 0
	session.contextSaved = 0
}

// AddMacroCommands records commands folded into a batched shell call.
func AddMacroCommands(n int) {
	if n <= 0 {
		return
	}
	session.mu.Lock()
	session.macroCommands += int64(n)
	session.mu.Unlock()
}

// AddContextTokensSaved records tokens a committed prune removed from requests.
func AddContextTokensSaved(n int) {
	if n <= 0 {
		return
	}
	session.mu.Lock()
	session.contextSaved += int64(n)
	session.mu.Unlock()
}

// EnsureRTKBaseline fixes the cumulative RTK total before the first rewritten
// command of the session runs, so that command's own saving is counted.
func EnsureRTKBaseline(cwd string) {
	session.mu.Lock()
	set := session.rtkBaselineSet
	session.mu.Unlock()
	if set {
		return
	}
	total, err := rtkTotalSaved(cwd)
	if err != nil {
		return
	}
	session.mu.Lock()
	if !session.rtkBaselineSet {
		session.rtkBaseline = total
		session.rtkBaselineSet = true
	}
	session.mu.Unlock()
}

// RefreshRTKSaved updates the session figure from RTK's cumulative total. A
// missing or reset total keeps the last value instead of reporting a negative.
func RefreshRTKSaved(cwd string) {
	total, err := rtkTotalSaved(cwd)
	if err != nil {
		return
	}
	observeRTK(total)
}

// observeRTK is the dependency-free half of RefreshRTKSaved.
func observeRTK(total int64) {
	session.mu.Lock()
	defer session.mu.Unlock()
	switch {
	case !session.rtkBaselineSet:
		session.rtkBaseline = total
		session.rtkBaselineSet = true
		session.rtkSaved = 0
	case total < session.rtkBaseline:
		// RTK stats were reset; measure from here on again.
		session.rtkBaseline = total
		session.rtkSaved = 0
	default:
		// Parallel commands finish in arbitrary order, so a slower query can
		// report an older total. Keep the largest saving observed.
		if saved := total - session.rtkBaseline; saved > session.rtkSaved {
			session.rtkSaved = saved
		}
	}
}

type rtkGain struct {
	Summary struct {
		TotalSaved int64 `json:"total_saved"`
	} `json:"summary"`
}

func rtkTotalSaved(cwd string) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rtkGainTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, setting.RTKBinary, "gain", "-p", "-f", "json")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	var gain rtkGain
	if err := json.Unmarshal(out, &gain); err != nil {
		return 0, err
	}
	return gain.Summary.TotalSaved, nil
}
