package ingress

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	uptimeProbeInterval     = 60 * time.Second
	uptimeProbeTimeout      = 5 * time.Second
	uptimeMaxConcurrency    = 5
	uptimeFailureThreshold  = 2
	uptimeIncidentRetention = 90 * 24 * time.Hour
	eventUptimeDown         = "uptime.down"
	eventUptimeRecovered    = "uptime.recovered"
)

// Notifier dispatches operational alerts without coupling ingress to internal/notifications.
type Notifier interface {
	NotifyAsync(event, title, message string, fields map[string]string)
}

// DomainUptime holds the latest lightweight probe snapshot for a domain.
type DomainUptime struct {
	DomainID            string     `json:"domainId"`
	Status              string     `json:"status"` // "up" | "down" | "unknown" | "maintenance"
	HTTPCode            int        `json:"httpCode,omitempty"`
	LatencyMs           int        `json:"latencyMs,omitempty"`
	ConsecutiveFailures int        `json:"consecutiveFailures,omitempty"`
	LastError           string     `json:"lastError,omitempty"`
	LastCheckedAt       *time.Time `json:"lastCheckedAt,omitempty"`
	LastTransitionAt    *time.Time `json:"lastTransitionAt,omitempty"`
}

// DomainUptimeIncident records one state transition (down -> recovered).
type DomainUptimeIncident struct {
	ID         string     `json:"id"`
	DomainID   string     `json:"domainId"`
	Hostname   string     `json:"hostname"`
	Status     string     `json:"status"`
	HTTPCode   int        `json:"httpCode,omitempty"`
	LatencyMs  int        `json:"latencyMs,omitempty"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
}

// SetNotifier configures optional alert dispatch for uptime state transitions.
func (s *Service) SetNotifier(n Notifier) {
	s.notifier = n
}

func defaultUptimeClient() *http.Client {
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	return &http.Client{
		Timeout: uptimeProbeTimeout,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			TLSHandshakeTimeout: 4 * time.Second,
			MaxIdleConnsPerHost: 2,
			IdleConnTimeout:     30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func isLocalLoopbackHostname(raw string) bool {
	h := strings.ToLower(strings.TrimSpace(raw))
	return h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") || h == "127.0.0.1" || h == "::1"
}

func buildProbeURL(d Domain) string {
	scheme := "http"
	if d.TLS {
		scheme = "https"
	}
	prefix := strings.TrimSpace(d.PathPrefix)
	if prefix == "" || prefix == "/" {
		prefix = "/"
	} else if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return fmt.Sprintf("%s://%s%s", scheme, strings.TrimSpace(d.Hostname), prefix)
}

// StartUptimeProber runs the lightweight 60-second domain health probe loop until ctx is canceled.
func (s *Service) StartUptimeProber(ctx context.Context) {
	if s == nil || s.settingsDB == nil {
		return
	}
	go func() {
		// Small initial delay so Caddy reconciliation finishes on startup.
		initTimer := time.NewTimer(15 * time.Second)
		select {
		case <-ctx.Done():
			initTimer.Stop()
			return
		case <-initTimer.C:
		}
		s.RunUptimeProbeCycle(ctx)

		ticker := time.NewTicker(uptimeProbeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.RunUptimeProbeCycle(ctx)
			}
		}
	}()
}

// RunUptimeProbeCycle executes one bounded-concurrency probe pass over all active domains
// and prunes resolved uptime incidents older than 90 days.
func (s *Service) RunUptimeProbeCycle(ctx context.Context) {
	if s == nil || s.repo == nil || s.settingsDB == nil {
		return
	}
	domains, err := s.repo.List(ctx, "")
	if err != nil {
		return
	}
	client := s.uptimeClient
	if client == nil {
		client = defaultUptimeClient()
	}

	sem := make(chan struct{}, uptimeMaxConcurrency)
	var wg sync.WaitGroup
	for _, d := range domains {
		if d.MaintenanceEnabled || (!s.allowLoopbackUptime && isLocalLoopbackHostname(d.Hostname)) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(dom Domain) {
			defer wg.Done()
			defer func() { <-sem }()
			s.probeSingleDomain(ctx, client, dom)
		}(d)
	}
	wg.Wait()

	cutoff := time.Now().UTC().Add(-uptimeIncidentRetention)
	_, _ = s.settingsDB.ExecContext(ctx,
		`DELETE FROM domain_uptime_incidents WHERE resolved_at IS NOT NULL AND resolved_at < ?`,
		cutoff,
	)
}

func (s *Service) probeSingleDomain(ctx context.Context, client *http.Client, d Domain) {
	targetURL := buildProbeURL(d)
	if s.uptimeURLOverride != nil {
		targetURL = s.uptimeURLOverride(d)
	}
	reqCtx, cancel := context.WithTimeout(ctx, uptimeProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		s.recordProbeResult(ctx, d, 0, 0, err.Error())
		return
	}
	req.Header.Set("User-Agent", "GoPod-UptimeProbe/1.0")

	start := time.Now()
	resp, err := client.Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		msg := err.Error()
		if len(msg) > 200 {
			msg = msg[:200]
		}
		s.recordProbeResult(ctx, d, 0, latency, msg)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode >= 500 {
		s.recordProbeResult(ctx, d, resp.StatusCode, latency, fmt.Sprintf("HTTP %d", resp.StatusCode))
		return
	}
	s.recordProbeResult(ctx, d, resp.StatusCode, latency, "")
}

func (s *Service) recordProbeResult(ctx context.Context, d Domain, httpCode, latencyMs int, errMsg string) {
	if s.settingsDB == nil {
		return
	}
	now := time.Now().UTC()

	var prevStatus string
	var prevFailures int
	var prevTransition sql.NullTime
	err := s.settingsDB.QueryRowContext(ctx, `
		SELECT last_status, consecutive_failures, last_transition_at
		FROM domain_uptime_state
		WHERE domain_id = ?
	`, d.ID).Scan(&prevStatus, &prevFailures, &prevTransition)
	if errors.Is(err, sql.ErrNoRows) {
		prevStatus = "unknown"
		prevFailures = 0
	} else if err != nil {
		return
	}

	nextStatus := prevStatus
	nextFailures := prevFailures
	nextTransition := prevTransition
	isFailure := errMsg != ""

	var notifyEvent, notifyTitle, notifyMsg string
	if isFailure {
		nextFailures++
		if nextFailures >= uptimeFailureThreshold && prevStatus != "down" {
			nextStatus = "down"
			nextTransition = sql.NullTime{Time: now, Valid: true}
			idBytes := make([]byte, 6)
			_, _ = rand.Read(idBytes)
			incID := "inc-" + hex.EncodeToString(idBytes)
			_, _ = s.settingsDB.ExecContext(ctx, `
				INSERT INTO domain_uptime_incidents (id, domain_id, hostname, status, http_code, latency_ms, error, started_at)
				VALUES (?, ?, ?, 'down', ?, ?, ?, ?)
			`, incID, d.ID, d.Hostname, httpCode, latencyMs, errMsg, now)
			notifyEvent = eventUptimeDown
			notifyTitle = fmt.Sprintf("Domain down: %s", d.Hostname)
			notifyMsg = fmt.Sprintf("Health check failed %d consecutive times (%s).", nextFailures, errMsg)
		}
	} else {
		nextFailures = 0
		nextStatus = "up"
		if prevStatus == "down" {
			nextTransition = sql.NullTime{Time: now, Valid: true}
			_, _ = s.settingsDB.ExecContext(ctx, `
				UPDATE domain_uptime_incidents
				SET resolved_at = ?
				WHERE domain_id = ? AND resolved_at IS NULL
			`, now, d.ID)
			notifyEvent = eventUptimeRecovered
			notifyTitle = fmt.Sprintf("Domain recovered: %s", d.Hostname)
			notifyMsg = fmt.Sprintf("Health check succeeded (HTTP %d, %dms).", httpCode, latencyMs)
		} else if !nextTransition.Valid {
			nextTransition = sql.NullTime{Time: now, Valid: true}
		}
	}

	var transVal any
	if nextTransition.Valid {
		transVal = nextTransition.Time
	}
	_, _ = s.settingsDB.ExecContext(ctx, `
		INSERT INTO domain_uptime_state (domain_id, last_status, last_http_code, last_latency_ms, consecutive_failures, last_error, last_checked_at, last_transition_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(domain_id) DO UPDATE SET
			last_status = excluded.last_status,
			last_http_code = excluded.last_http_code,
			last_latency_ms = excluded.last_latency_ms,
			consecutive_failures = excluded.consecutive_failures,
			last_error = excluded.last_error,
			last_checked_at = excluded.last_checked_at,
			last_transition_at = excluded.last_transition_at
	`, d.ID, nextStatus, httpCode, latencyMs, nextFailures, errMsg, now, transVal)

	if notifyEvent != "" && s.notifier != nil {
		fields := map[string]string{
			"Host":      d.Hostname,
			"projectId": d.ProjectID,
			"serviceId": d.ServiceID,
			"Latency":   fmt.Sprintf("%dms", latencyMs),
		}
		if httpCode > 0 {
			fields["Status"] = fmt.Sprintf("HTTP %d", httpCode)
		}
		if errMsg != "" {
			fields["Error"] = errMsg
		}
		s.notifier.NotifyAsync(notifyEvent, notifyTitle, notifyMsg, fields)
	}
}

// ListDomainUptime returns the current uptime snapshot map keyed by domain ID.
func (s *Service) ListDomainUptime(ctx context.Context) (map[string]DomainUptime, error) {
	out := make(map[string]DomainUptime)
	if s == nil || s.settingsDB == nil {
		return out, nil
	}
	rows, err := s.settingsDB.QueryContext(ctx, `
		SELECT domain_id, last_status, last_http_code, last_latency_ms, consecutive_failures, last_error, last_checked_at, last_transition_at
		FROM domain_uptime_state
	`)
	if err != nil {
		return out, nil
	}
	defer rows.Close()

	for rows.Next() {
		var u DomainUptime
		var checkedAt, transAt sql.NullTime
		if err := rows.Scan(&u.DomainID, &u.Status, &u.HTTPCode, &u.LatencyMs, &u.ConsecutiveFailures, &u.LastError, &checkedAt, &transAt); err != nil {
			continue
		}
		if checkedAt.Valid {
			t := checkedAt.Time
			u.LastCheckedAt = &t
		}
		if transAt.Valid {
			t := transAt.Time
			u.LastTransitionAt = &t
		}
		out[u.DomainID] = u
	}
	return out, rows.Err()
}

// ListDomainUptimeIncidents returns recent state-transition incidents for a domain.
func (s *Service) ListDomainUptimeIncidents(ctx context.Context, domainID string, limit int) ([]DomainUptimeIncident, error) {
	if s == nil || s.settingsDB == nil {
		return []DomainUptimeIncident{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.settingsDB.QueryContext(ctx, `
		SELECT id, domain_id, hostname, status, http_code, latency_ms, error, started_at, resolved_at
		FROM domain_uptime_incidents
		WHERE domain_id = ?
		ORDER BY started_at DESC
		LIMIT ?
	`, domainID, limit)
	if err != nil {
		return []DomainUptimeIncident{}, err
	}
	defer rows.Close()

	out := make([]DomainUptimeIncident, 0)
	for rows.Next() {
		var inc DomainUptimeIncident
		var resolved sql.NullTime
		if err := rows.Scan(&inc.ID, &inc.DomainID, &inc.Hostname, &inc.Status, &inc.HTTPCode, &inc.LatencyMs, &inc.Error, &inc.StartedAt, &resolved); err != nil {
			return nil, err
		}
		if resolved.Valid {
			t := resolved.Time
			inc.ResolvedAt = &t
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

func (s *Service) attachUptime(ctx context.Context, domains []Domain) {
	if len(domains) == 0 || s == nil || s.settingsDB == nil {
		return
	}
	states, err := s.ListDomainUptime(ctx)
	if err != nil || len(states) == 0 {
		return
	}
	for i := range domains {
		if domains[i].MaintenanceEnabled {
			domains[i].Uptime = &DomainUptime{DomainID: domains[i].ID, Status: "maintenance"}
			continue
		}
		if st, ok := states[domains[i].ID]; ok {
			copySt := st
			domains[i].Uptime = &copySt
		}
	}
}
