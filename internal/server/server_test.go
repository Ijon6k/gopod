package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type deadlineRecorder struct {
	http.ResponseWriter
	deadlineCalled bool
	deadline       time.Time
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.deadlineCalled = true
	d.deadline = t
	return nil
}

func TestResponseWriterUnwrapAllowsSetWriteDeadline(t *testing.T) {
	inner := &deadlineRecorder{ResponseWriter: httptest.NewRecorder()}
	wrapped := &responseWriter{ResponseWriter: inner, statusCode: http.StatusOK}
	rc := http.NewResponseController(wrapped)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatalf("SetWriteDeadline through wrapped responseWriter failed: %v", err)
	}
	if !inner.deadlineCalled {
		t.Fatal("expected ResponseController to unwrap and invoke underlying SetWriteDeadline")
	}
	if wrapped.Unwrap() != inner {
		t.Fatal("Unwrap() did not return underlying ResponseWriter")
	}
}

func TestNewServerUsesResolvedDBDirWhenDBPathUnset(t *testing.T) {
	tmp := t.TempDir()
	dbFile := filepath.Join(tmp, "subdir", "gopod.db")
	t.Setenv("GOPOD_DB_PATH", dbFile)
	t.Setenv("GOPOD_MASTER_KEY", "")

	h, err := NewServer(Config{})
	if err != nil {
		t.Fatalf("NewServer(Config{}) failed: %v", err)
	}
	if h == nil {
		t.Fatal("expected non-nil handler")
	}

	keyPath := filepath.Join(tmp, "subdir", "keys", "master.key")
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("expected master key in resolved db directory %s: %v", keyPath, err)
	}
}
