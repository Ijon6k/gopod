package services

import (
	"fmt"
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
