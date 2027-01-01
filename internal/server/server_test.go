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
	t.Cleanup(func() { _ = h.Close() })
	if h == nil {
		t.Fatal("expected non-nil handler")
	}

	keyPath := filepath.Join(tmp, "subdir", "keys", "master.key")
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("expected master key in resolved db directory %s: %v", keyPath, err)
	}
}

func TestWithMiddlewareBlocksCrossOriginMutations(t *testing.T) {
	okHandler := withMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name      string
		method    string
		path      string
		host      string
		origin    string
		fetchSite string
		wantCode  int
	}{
		{"same-origin POST allowed", http.MethodPost, "/api/projects", "panel.example.com", "https://panel.example.com", "same-origin", http.StatusOK},
		{"evil origin POST blocked", http.MethodPost, "/api/projects", "panel.example.com", "https://evil.example.com", "cross-site", http.StatusForbidden},
		{"cross-site fetch without origin blocked", http.MethodDelete, "/api/projects/p1", "panel.example.com", "", "cross-site", http.StatusForbidden},
		{"webhook foreign origin allowed", http.MethodPost, "/api/webhooks/github-app", "panel.example.com", "https://github.com", "cross-site", http.StatusOK},
		{"deploy webhook foreign origin allowed", http.MethodPost, "/api/deploy/webhook/wh_123", "panel.example.com", "https://github.com", "cross-site", http.StatusOK},
		{"non-browser POST without origin allowed", http.MethodPost, "/api/projects", "panel.example.com", "", "", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "https://"+tc.host+tc.path, nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			rec := httptest.NewRecorder()
			okHandler.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got status %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}
}
