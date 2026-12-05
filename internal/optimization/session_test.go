package optimization

import "testing"

func TestSessionCounters(t *testing.T) {
	Reset()
	AddMacroCommands(3)
	AddMacroCommands(2)
	AddContextTokensSaved(1200)
	AddContextTokensSaved(0)
	AddContextTokensSaved(-4)

	got := Snapshot()
	if got.MacroCommands != 5 || got.ContextTokensSaved != 1200 || got.RTKTokensSaved != 0 {
		t.Fatalf("Snapshot = %+v, want 5 macro, 1200 context, 0 rtk", got)
	}
	Reset()
	if got := Snapshot(); got != (Stats{}) {
		t.Fatalf("Reset left %+v", got)
	}
}

func TestRTKSessionIsTheGrowthSinceBaseline(t *testing.T) {
	Reset()
	observeRTK(10_000) // first rewrite fixes the baseline
	observeRTK(11_500)
	if got := Snapshot().RTKTokensSaved; got != 1_500 {
		t.Fatalf("RTKTokensSaved = %d, want 1500", got)
	}
	observeRTK(12_000)
	if got := Snapshot().RTKTokensSaved; got != 2_000 {
		t.Fatalf("RTKTokensSaved = %d, want 2000", got)
	}
	observeRTK(11_500) // a late query must not lower the session figure
	if got := Snapshot().RTKTokensSaved; got != 2_000 {
		t.Fatalf("RTKTokensSaved = %d after a late query, want 2000", got)
	}
	// A reset of RTK's own statistics starts a new measurement window.
	observeRTK(10)
	if got := Snapshot().RTKTokensSaved; got != 0 {
		t.Fatalf("RTKTokensSaved after RTK reset = %d, want 0", got)
	}
	observeRTK(410)
	if got := Snapshot().RTKTokensSaved; got != 400 {
		t.Fatalf("RTKTokensSaved after new baseline = %d, want 400", got)
	}
}
