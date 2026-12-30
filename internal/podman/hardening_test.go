package podman

import (
	"math"
	"runtime"
	"strings"
	"testing"
)

func TestSanitizeDiskUsageClampsNegativeAndScientific(t *testing.T) {
	raw := []SystemDiskUsage{
		{
			Type:           "Images",
			Total:          3,
			Active:         2,
			Size:           "1.6 GB",
			RawSize:        1600000000,
			Reclaimable:    "-1.794e+08B (-11%)",
			RawReclaimable: -179400000,
		},
		{
			Type:           "Containers",
			Total:          2,
			Active:         1,
			Size:           "100 MB",
			RawSize:        100 * 1024 * 1024,
			Reclaimable:    "200 MB (200%)",
			RawReclaimable: 200 * 1024 * 1024,
		},
		{
			Type:           "Local Volumes",
			Total:          1,
			Active:         1,
			Size:           "-50B",
			RawSize:        -50,
			Reclaimable:    "-10B",
			RawReclaimable: -10,
		},
		{
			Type:           "Build Cache",
			Total:          0,
			Active:         0,
			Size:           "0 B",
			RawSize:        0,
			Reclaimable:    "500 B",
			RawReclaimable: 500,
		},
	}

	got := sanitizeDiskUsage(raw)
	if got[0].RawReclaimable != 0 || got[0].Reclaimable != "0 B" {
		t.Fatalf("expected negative image reclaimable clamped to 0 B, got raw=%d str=%q", got[0].RawReclaimable, got[0].Reclaimable)
	}
	if strings.Contains(got[0].Reclaimable, "e+") || strings.Contains(got[0].Reclaimable, "-") {
		t.Fatalf("scientific/negative string leaked: %q", got[0].Reclaimable)
	}
	if got[1].RawReclaimable != got[1].RawSize {
		t.Fatalf("expected reclaimable clamped to rawSize (%d), got %d", got[1].RawSize, got[1].RawReclaimable)
	}
	if !strings.Contains(got[1].Reclaimable, "(100%)") {
		t.Fatalf("expected 100%% capped reclaimable string, got %q", got[1].Reclaimable)
	}
	if got[2].RawSize != 0 || got[2].Size != "0 B" {
		t.Fatalf("expected negative rawSize clamped to 0 B, got raw=%d str=%q", got[2].RawSize, got[2].Size)
	}
	if got[3].RawReclaimable != 0 || got[3].Reclaimable != "0 B" {
		t.Fatalf("expected reclaimable clamped to 0 B when rawSize is 0, got raw=%d str=%q", got[3].RawReclaimable, got[3].Reclaimable)
	}
}

func TestSanitizeCPUPercentAndRunningState(t *testing.T) {
	maxCPU := float64(max(1, runtime.NumCPU())) * 100.0

	if v := sanitizeCPUPercent(math.NaN()); v != 0 {
		t.Fatalf("NaN should sanitize to 0, got %v", v)
	}
	if v := sanitizeCPUPercent(math.Inf(1)); v != 0 {
		t.Fatalf("+Inf should sanitize to 0, got %v", v)
	}
	if v := sanitizeCPUPercent(-12.5); v != 0 {
		t.Fatalf("negative CPU should sanitize to 0, got %v", v)
	}
	if v := sanitizeCPUPercent(maxCPU + 500); v != maxCPU {
		t.Fatalf("excessive CPU should clamp to %v, got %v", maxCPU, v)
	}
	if v := sanitizeCPUPercent(42.34); v != 42.3 {
		t.Fatalf("expected 42.3, got %v", v)
	}

	if !isContainerRunningState("running", "Up 2 hours") {
		t.Fatal("expected running container to be running")
	}
	if isContainerRunningState("exited", "Exited (0) 3 minutes ago") {
		t.Fatal("expected exited container not to be running")
	}
	if isContainerRunningState("stopped", "Stopped") {
		t.Fatal("expected stopped container not to be running")
	}
}
