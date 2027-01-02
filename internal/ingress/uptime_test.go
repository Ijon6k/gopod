package ingress

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

type recordedAlert struct {
	event   string
	title   string
	message string
	fields  map[string]string
}

type fakeNotifier struct {
	mu     sync.Mutex
	alerts []recordedAlert
}

func (f *fakeNotifier) NotifyAsync(event, title, message string, fields map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alerts = append(f.alerts, recordedAlert{event: event, title: title, message: message, fields: fields})
}

func (f *fakeNotifier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.alerts)
}

func (f *fakeNotifier) last() recordedAlert {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alerts[len(f.alerts)-1]
}

func TestUptimeProberTransitionsAndMaintenanceSkip(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "uptime.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var statusCodeMu sync.Mutex
	statusCode := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		statusCodeMu.Lock()
		code := statusCode
		statusCodeMu.Unlock()
		w.WriteHeader(code)
	}))
	defer srv.Close()

	repo := NewSQLiteRepository(database.DB)
	svc := NewService(repo, nil)
	svc.SetSettingsDB(database.DB)
	notifier := &fakeNotifier{}
	svc.SetNotifier(notifier)
	svc.allowLoopbackUptime = true
	svc.uptimeURLOverride = func(d Domain) string { return srv.URL }

	ctx := context.Background()
	if _, err := database.DB.Exec(`
		INSERT INTO projects (id, name) VALUES ('proj-1', 'Alpha');
		INSERT INTO services (id, project_id, name, type) VALUES ('svc-1', 'proj-1', 'web', 'application');
	`); err != nil {
		t.Fatalf("seed db: %v", err)
	}
	dom := Domain{
		ID:            "dom-up-1",
		ProjectID:     "proj-1",
		ServiceID:     "svc-1",
		Hostname:      "app.example.com",
		ContainerPort: 8080,
		PathPrefix:    "/",
		DNSStatus:     "valid",
	}
	maintDom := Domain{
		ID:                 "dom-maint-1",
		ProjectID:          "proj-1",
		ServiceID:          "svc-1",
		Hostname:           "maint.example.com",
		ContainerPort:      8080,
		PathPrefix:         "/",
		MaintenanceEnabled: true,
		DNSStatus:          "valid",
	}
	if err := repo.Create(ctx, dom); err != nil {
		t.Fatalf("create dom: %v", err)
	}
	if err := repo.Create(ctx, maintDom); err != nil {
		t.Fatalf("create maintDom: %v", err)
	}

	// Cycle 1: healthy
	svc.RunUptimeProbeCycle(ctx)
	states, err := svc.ListDomainUptime(ctx)
	if err != nil {
		t.Fatalf("ListDomainUptime: %v", err)
	}
	if states[dom.ID].Status != "up" {
		t.Fatalf("expected up, got %+v", states[dom.ID])
	}
	if _, probed := states[maintDom.ID]; probed {
		t.Fatalf("maintenance domain must not be probed")
	}
	if notifier.count() != 0 {
		t.Fatalf("expected no alert on initial up, got %d", notifier.count())
	}

	// Cycle 2: first failure (below threshold of 2) -> still up, no alert
	statusCodeMu.Lock()
	statusCode = http.StatusBadGateway
	statusCodeMu.Unlock()
	svc.RunUptimeProbeCycle(ctx)
	states, _ = svc.ListDomainUptime(ctx)
	if states[dom.ID].ConsecutiveFailures != 1 || states[dom.ID].Status != "up" {
		t.Fatalf("expected 1 failure while staying up, got %+v", states[dom.ID])
	}
	if notifier.count() != 0 {
		t.Fatalf("expected no alert after 1 failure, got %d", notifier.count())
	}

	// Cycle 3: second failure -> transition to down + incident + alert
	svc.RunUptimeProbeCycle(ctx)
	states, _ = svc.ListDomainUptime(ctx)
	if states[dom.ID].Status != "down" {
		t.Fatalf("expected down after 2 failures, got %+v", states[dom.ID])
	}
	if notifier.count() != 1 || notifier.last().event != eventUptimeDown {
		t.Fatalf("expected uptime.down alert, got count=%d last=%+v", notifier.count(), notifier.last())
	}

	// Cycle 4: third failure -> stays down, no duplicate alert
	svc.RunUptimeProbeCycle(ctx)
	if notifier.count() != 1 {
		t.Fatalf("expected no duplicate alert while staying down, got %d", notifier.count())
	}

	// Cycle 5: recovers -> up + incident resolved + uptime.recovered alert
	statusCodeMu.Lock()
	statusCode = http.StatusOK
	statusCodeMu.Unlock()
	svc.RunUptimeProbeCycle(ctx)
	states, _ = svc.ListDomainUptime(ctx)
	if states[dom.ID].Status != "up" || states[dom.ID].ConsecutiveFailures != 0 {
		t.Fatalf("expected recovered up state, got %+v", states[dom.ID])
	}
	if notifier.count() != 2 || notifier.last().event != eventUptimeRecovered {
		t.Fatalf("expected uptime.recovered alert, got count=%d last=%+v", notifier.count(), notifier.last())
	}

	incidents, err := svc.ListDomainUptimeIncidents(ctx, dom.ID, 10)
	if err != nil || len(incidents) != 1 || incidents[0].ResolvedAt == nil {
		t.Fatalf("expected 1 resolved incident, got %+v (err=%v)", incidents, err)
	}

	// ListDomains attaches uptime state & maintenance status cleanly.
	listed, err := svc.ListDomains(ctx, "")
	if err != nil {
		t.Fatalf("ListDomains: %v", err)
	}
	foundMaint := false
	for _, d := range listed {
		if d.ID == maintDom.ID && d.Uptime != nil && d.Uptime.Status == "maintenance" {
			foundMaint = true
		}
	}
	if !foundMaint {
		t.Fatalf("expected maintenance uptime status on maint domain, got %+v", listed)
	}
}
