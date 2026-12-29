package runtime

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestServiceIDFromContainerLabelsComposeFallback(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{
			name: "gopod explicit label takes precedence",
			labels: map[string]string{
				"io.gopod.service":           "svc-primary",
				"com.docker.compose.project": "compose-fallback",
			},
			want: "svc-primary",
		},
		{
			name: "docker compose project fallback",
			labels: map[string]string{
				"com.docker.compose.project": "svc-compose-1",
			},
			want: "svc-compose-1",
		},
		{
			name: "podman compose project fallback",
			labels: map[string]string{
				"io.podman.compose.project": "svc-podman-compose",
			},
			want: "svc-podman-compose",
		},
		{
			name:   "nil labels returns empty",
			labels: nil,
			want:   "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := serviceIDFromContainerLabels(tc.labels); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHandleStreamEnforcesConcurrencyCap(t *testing.T) {
	h := NewHandler(nil, nil)
	h.activeStreams.Store(maxActiveStatsStreams)

	req := httptest.NewRequest(http.MethodGet, "/api/stats/stream", nil)
	rec := httptest.NewRecorder()
	h.handleStream(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests when stream cap is reached, got %d", rec.Code)
	}
	if got := h.activeStreams.Load(); got != maxActiveStatsStreams {
		t.Fatalf("activeStreams count leaked on rejection: got %d want %d", got, maxActiveStatsStreams)
	}
}

func TestDBPragmasConfigured(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "pragmas.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var journalMode string
	if err := database.DB.QueryRow(`PRAGMA journal_mode;`).Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected wal journal_mode, got %q", journalMode)
	}

	var syncMode int
	if err := database.DB.QueryRow(`PRAGMA synchronous;`).Scan(&syncMode); err != nil {
		t.Fatalf("query synchronous: %v", err)
	}
	if syncMode != 1 {
		t.Fatalf("expected synchronous=NORMAL (1), got %d", syncMode)
	}
}
