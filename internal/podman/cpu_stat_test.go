package podman

import "testing"

func TestCPUPercentFromSamples(t *testing.T) {
	// 1000 total ticks, 900 idle -> 10% busy.
	pct, ok := cpuPercentFromSamples(cpuSample{total: 1000, idle: 900}, cpuSample{total: 2000, idle: 1800})
	if !ok || pct < 9.9 || pct > 10.1 {
		t.Fatalf("expected ~10%%, got %v ok=%v", pct, ok)
	}
	if _, ok := cpuPercentFromSamples(cpuSample{total: 100}, cpuSample{total: 100}); ok {
		t.Fatal("expected no sample when total does not advance")
	}
	pct, ok = cpuPercentFromSamples(cpuSample{total: 100, idle: 100}, cpuSample{total: 200, idle: 300})
	if !ok || pct != 0 {
		t.Fatalf("expected clamped 0%%, got %v ok=%v", pct, ok)
	}
}
