package systemd

import (
	"context"
	"testing"
	"time"
)

func TestParseSignal(t *testing.T) {
	if ParseSignal("SIGKILL") != 9 || ParseSignal("KILL") != 9 || ParseSignal("9") != 9 {
		t.Errorf("SIGKILL should map to 9")
	}
	if ParseSignal("SIGTERM") != 15 {
		t.Errorf("SIGTERM should map to 15")
	}
}

func TestBusUnitStateMissingUnit(t *testing.T) {
	// Must never claim a bogus unit is loaded, with or without a bus.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	loaded, _ := BusUnitState(ctx, "gopod-definitely-missing-12345.service")
	if loaded {
		t.Errorf("missing unit reported as loaded")
	}
}
