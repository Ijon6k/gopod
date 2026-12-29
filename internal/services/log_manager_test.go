package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogManagerClosedDeploymentsBounded(t *testing.T) {
	lm := NewLogManager(t.TempDir())

	// Seed expired entry (> 1 hour ago)
	lm.closedDeployments["expired-dep"] = time.Now().Add(-2 * time.Hour)

	for i := 0; i < maxClosedDeployments+50; i++ {
		lm.CloseSubscribers(fmt.Sprintf("dep-%04d", i))
	}

	lm.mu.RLock()
	defer lm.mu.RUnlock()

	if _, stillPresent := lm.closedDeployments["expired-dep"]; stillPresent {
		t.Fatalf("expected expired closedDeployments entry to be evicted")
	}
	if got := len(lm.closedDeployments); got > maxClosedDeployments {
		t.Fatalf("closedDeployments exceeded cap %d: got %d", maxClosedDeployments, got)
	}
}

func TestLogManagerRejectsPathTraversalAndCapsReadSize(t *testing.T) {
	root := t.TempDir()
	lm := NewLogManager(root)

	// Path traversal must never create files outside deployments/.
	lm.LogLine("../../escape", "should not be written")
	if _, err := os.Stat(filepath.Join(root, "escape.log")); !os.IsNotExist(err) {
		t.Fatalf("expected traversal log file not to exist")
	}
	if _, err := lm.getWriter("../../escape"); err == nil {
		t.Fatalf("expected getWriter to reject traversal deployment id")
	}

	// Oversized log (>4 MiB) must be tail-truncated cleanly.
	bigID := "dep-big-log"
	bigPath := filepath.Join(lm.baseDir, bigID+".log")
	payload := strings.Repeat("A", int(maxDeploymentLogReadBytes)+2048) + "\nTAIL_MARKER\n"
	if err := os.WriteFile(bigPath, []byte(payload), 0600); err != nil {
		t.Fatalf("write oversized log: %v", err)
	}
	got, err := lm.GetLogs(bigID)
	if err != nil {
		t.Fatalf("GetLogs failed: %v", err)
	}
	if !strings.HasPrefix(got, "... [truncated older build output] ...\n") {
		t.Fatalf("expected truncation header on oversized log")
	}
	if !strings.HasSuffix(got, "TAIL_MARKER\n") {
		t.Fatalf("expected trailing marker to be preserved")
	}
}
