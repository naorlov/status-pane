package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// BenchmarkPlanScroll times the frame a wheel step in the Plan tab draws, on a copy of a real
// session's files: PITWALL_BENCH_HOME is the $HOME whose Claude sessions it reads, and
// PITWALL_BENCH_STATE a copy of the pitwall state dir holding PITWALL_BENCH_SESSION's files.
func BenchmarkPlanScroll(b *testing.B) {
	home, stateDir, session := os.Getenv("PITWALL_BENCH_HOME"), os.Getenv("PITWALL_BENCH_STATE"), os.Getenv("PITWALL_BENCH_SESSION")
	if home == "" || stateDir == "" || session == "" {
		b.Skip("needs PITWALL_BENCH_HOME, PITWALL_BENCH_STATE and PITWALL_BENCH_SESSION")
	}
	b.Setenv("HOME", home)
	b.Setenv("XDG_STATE_HOME", filepath.Dir(stateDir))
	b.Setenv(reloadStateVariable, os.Getenv("PITWALL_BENCH_RELOAD_STATE"))
	m := New(filepath.Join(stateDir, session+".md"))
	m.width, m.height = 160, 56
	m.render()
	b.ResetTimer()
	for i := range b.N {
		button := tea.MouseWheelDown
		if i/20%2 == 1 {
			button = tea.MouseWheelUp
		}
		start := time.Now()
		m.Update(tea.MouseWheelMsg{Button: button, X: 40, Y: 20})
		m.Update(scrolledMsg{})
		m.View()
		if d := time.Since(start); d > 50*time.Millisecond {
			b.Logf("frame %d took %v", i, d)
		}
	}
}
