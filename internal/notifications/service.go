package notifications

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ijon6k/gopod/pkg/crypto"
)

var (
	telegramTokenPattern = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{20,}$`)
	telegramChatPattern  = regexp.MustCompile(`^-?\d+$`)
)

// AuditRecorder records notification configuration mutations without coupling to internal/audit.
type AuditRecorder interface {
	Record(ctx context.Context, action, actor, target, category, ip, status string) error
}

var allowedEvents = map[string]bool{
	EventDeploySucceeded:  true,
	EventDeployFailed:     true,
	EventBackupSucceeded:  true,
	EventBackupFailed:     true,
	EventContainerAlert:   true,
	EventServiceLifecycle: true,
	EventDomainChanged:    true,
	EventSecurityAlert:    true,
	EventUptimeDown:       true,
	EventUptimeRecovered:  true,
}

type auditMetaKey struct{}

// AuditMeta carries request actor and source IP into notification mutations.
type AuditMeta struct {
	Actor string
	IP    string
}

// WithAuditMeta attaches actor/IP metadata to ctx for notification audit events.
func WithAuditMeta(ctx context.Context, actor, ip string) context.Context {
	return context.WithValue(ctx, auditMetaKey{}, AuditMeta{Actor: actor, IP: ip})
}

func auditMetaFromContext(ctx context.Context) AuditMeta {
	if v, ok := ctx.Value(auditMetaKey{}).(AuditMeta); ok {
		return v
	}
	return AuditMeta{}
}

// Service manages encrypted notification channels and dispatches alerts.
type Service struct {
	db                *sql.DB
	httpClient        *http.Client
	telegramAPIBase   string
	allowTestHTTP     bool
	allowTestLoopback bool
	smtpSender        func(ctx context.Context, cfg ChannelConfig, event, title, message string, fields map[string]string) error
	audit             AuditRecorder
}

// SetAuditRecorder attaches an optional audit recorder for channel mutations and tests.
func (s *Service) SetAuditRecorder(a AuditRecorder) {
	s.audit = a
}

func (s *Service) recordAudit(ctx context.Context, action, target, status string) {
	if s.audit == nil {
		return
	}
	meta := auditMetaFromContext(ctx)
	_ = s.audit.Record(ctx, action, meta.Actor, target, "notifications", meta.IP, status)
}

// NewService constructs a notifications Service backed by SQLite.
func NewService(db *sql.DB) *Service {
	svc := &Service{
		db:              db,
		telegramAPIBase: "https://api.telegram.org",
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if svc.allowTestLoopback {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip != nil {
				if isBlockedWebhookIP(ip) {
					return nil, fmt.Errorf("webhook IP %q is not permitted", host)
				}
				return dialer.DialContext(ctx, network, addr)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("resolve webhook host %q: %w", host, err)
			}
			for _, ipAddr := range ips {
				if isBlockedWebhookIP(ipAddr.IP) {
					return nil, fmt.Errorf("webhook host %q resolved to blocked IP %s", host, ipAddr.IP.String())
				}
			}
			// Prefer IPv4 addresses ahead of IPv6 to avoid intermittent hangs/failures
			// on rootless Podman bridges without working IPv6 egress.
			ordered := make([]net.IP, 0, len(ips))
			for _, ipAddr := range ips {
				if ipAddr.IP.To4() != nil {
					ordered = append(ordered, ipAddr.IP)
				}
			}
			for _, ipAddr := range ips {
				if ipAddr.IP.To4() == nil {
					ordered = append(ordered, ipAddr.IP)
				}
			}
			var lastErr error
			for _, ip := range ordered {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, fmt.Errorf("dial webhook host %q: %w", host, lastErr)
		},
	}
	svc.httpClient = &http.Client{
		Timeout:   8 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return svc
}

var blockedWebhookCIDRs = mustParseWebhookCIDRs([]string{
	"0.0.0.0/8",
	"100.64.0.0/10", // RFC 6598 CGNAT (includes Tailscale)
	"192.0.0.0/24",
	"192.0.2.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
})

func mustParseWebhookCIDRs(cidrs []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, ipNet, err := net.ParseCIDR(c)
		if err != nil {
			panic("invalid CIDR " + c + ": " + err.Error())
		}
		out = append(out, ipNet)
	}
	return out
}

func isBlockedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, cidr := range blockedWebhookCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

func validateGenericWebhookURL(raw string, allowTestHTTP, allowLoopback bool) (string, error) {
	clean := strings.TrimSpace(raw)
	u, err := url.Parse(clean)
	if err != nil {
		return "", fmt.Errorf("invalid webhook URL: %w", err)
	}
	if u.User != nil {
		return "", errors.New("webhook URL must not contain credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (!allowTestHTTP || scheme != "http") {
		return "", errors.New("webhook URL must use https://")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", errors.New("webhook URL missing hostname")
	}
	if !allowLoopback {
		if host == "localhost" || host == "metadata.google.internal" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return "", fmt.Errorf("webhook host %q is not permitted", host)
		}
		if ip := net.ParseIP(host); ip != nil && isBlockedWebhookIP(ip) {
			return "", fmt.Errorf("webhook IP %q is not permitted", host)
		}
	}
	return clean, nil
}

func validateWebhookURL(raw string, allowTestHTTP, allowLoopback bool) (string, error) {
	clean := strings.TrimSpace(raw)
	u, err := url.Parse(clean)
	if err != nil {
		return "", fmt.Errorf("invalid webhook URL: %w", err)
	}
	if u.User != nil {
		return "", errors.New("webhook URL must not contain credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (!allowTestHTTP || scheme != "http") {
		return "", errors.New("webhook URL must use https://")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", errors.New("webhook URL missing hostname")
	}
	if !allowLoopback {
		if host == "localhost" || host == "metadata.google.internal" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return "", fmt.Errorf("webhook host %q is not permitted", host)
		}
		if ip := net.ParseIP(host); ip != nil {
			if isBlockedWebhookIP(ip) {
				return "", fmt.Errorf("webhook IP %q is not permitted", host)
			}
		}
	}
	if !allowTestHTTP {
		if host != "discord.com" && host != "discordapp.com" {
			return "", errors.New("discord webhook URL must use https://discord.com/api/webhooks/<id>/<token>")
		}
		if strings.Contains(u.Path, "\\") {
			return "", errors.New("discord webhook URL path contains invalid characters")
		}
		for _, seg := range strings.Split(u.Path, "/") {
			if seg == ".." {
				return "", errors.New("discord webhook URL path must not contain traversal segments")
			}
		}
		cleanedPath := path.Clean(u.Path)
		if !strings.HasPrefix(u.Path, "/api/webhooks/") || !strings.HasPrefix(cleanedPath, "/api/webhooks/") || cleanedPath == "/api/webhooks" {
			return "", errors.New("discord webhook URL path must start with /api/webhooks/")
		}
	}
	return clean, nil
}

func validateTelegramConfig(token, chatID string, allowTestHTTP bool) error {
	if strings.ContainsAny(token, " \t\r\n/") {
		return errors.New("invalid telegram bot token format")
	}
	if !allowTestHTTP && !telegramTokenPattern.MatchString(token) {
		return errors.New("invalid telegram bot token format (expected <digits>:<token>)")
	}
	if !telegramChatPattern.MatchString(chatID) {
		return errors.New("invalid telegram chat ID (expected numeric ID, e.g. 123456789 or -1001234567890)")
	}
	return nil
}

func normalizeEvents(events []string) []string {
	if len(events) == 0 {
		return []string{EventDeployFailed, EventBackupFailed}
	}
	seen := make(map[string]bool, len(events))
	out := make([]string, 0, len(events))
	for _, ev := range events {
		clean := strings.TrimSpace(ev)
		if allowedEvents[clean] && !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	if len(out) == 0 {
		return []string{EventDeployFailed, EventBackupFailed}
	}
	return out
}

func maskWebhookURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "Configured"
	}
	return fmt.Sprintf("%s://%s/•••", u.Scheme, u.Host)
}

func (s *Service) ListChannels(ctx context.Context) ([]Channel, error) {
	if s.db == nil {
		return []Channel{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, provider, config_enc, events_json, project_id, service_id, enabled, last_error, last_sent_at, created_at
		FROM notification_channels
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Channel, 0)
	for rows.Next() {
		var ch Channel
		var cfgEnc, eventsJSON string
		var lastSent sql.NullTime
		if err := rows.Scan(&ch.ID, &ch.Name, &ch.Provider, &cfgEnc, &eventsJSON, &ch.ProjectID, &ch.ServiceID, &ch.Enabled, &ch.LastError, &lastSent, &ch.CreatedAt); err != nil {
			return nil, err
		}
		if lastSent.Valid {
			t := lastSent.Time
			ch.LastSentAt = &t
		}
		_ = json.Unmarshal([]byte(eventsJSON), &ch.Events)
		if cfgEnc != "" {
			if dec, derr := crypto.Decrypt(cfgEnc); derr == nil {
				var cfg ChannelConfig
				if json.Unmarshal([]byte(dec), &cfg) == nil {
					if cfg.WebhookURL != "" {
						ch.WebhookHint = maskWebhookURL(cfg.WebhookURL)
						ch.HasSecret = true
					}
					if cfg.SigningSecret != "" {
						ch.HasSigningSecret = true
					}
					if cfg.ChatID != "" {
						ch.ChatID = cfg.ChatID
					}
					if cfg.BotToken != "" {
						ch.HasSecret = true
					}
					if cfg.SMTPHost != "" {
						ch.SMTPHost = cfg.SMTPHost
						ch.SMTPPort = cfg.SMTPPort
						ch.SMTPUser = cfg.SMTPUser
						ch.SMTPFrom = cfg.SMTPFrom
						ch.SMTPTo = cfg.SMTPTo
						ch.SMTPTLS = cfg.SMTPTLS
						if cfg.SMTPPass != "" {
							ch.HasSecret = true
						}
					}
				}
			}
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (s *Service) CreateChannel(ctx context.Context, req UpsertChannelRequest) (*Channel, error) {
	if s.db == nil {
		return nil, errors.New("notifications database unavailable")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("channel name is required")
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	var cfg ChannelConfig
	switch provider {
	case "discord":
		urlVal, err := validateWebhookURL(req.WebhookURL, s.allowTestHTTP, s.allowTestLoopback)
		if err != nil {
			return nil, err
		}
		cfg.WebhookURL = urlVal
	case "telegram":
		token := strings.TrimSpace(req.BotToken)
		chatID := strings.TrimSpace(req.ChatID)
		if token == "" || chatID == "" {
			return nil, errors.New("telegram botToken and chatId are required")
		}
		if err := validateTelegramConfig(token, chatID, s.allowTestHTTP); err != nil {
			return nil, err
		}
		cfg.BotToken = token
		cfg.ChatID = chatID
	case "webhook":
		urlVal, err := validateGenericWebhookURL(req.WebhookURL, s.allowTestHTTP, s.allowTestLoopback)
		if err != nil {
			return nil, err
		}
		cfg.WebhookURL = urlVal
		cfg.SigningSecret = strings.TrimSpace(req.SigningSecret)
	case "smtp":
		port := req.SMTPPort
		if port == 0 {
			port = 587
		}
		tlsMode := strings.ToLower(strings.TrimSpace(req.SMTPTLS))
		if tlsMode == "" {
			if port == 465 {
				tlsMode = "tls"
			} else {
				tlsMode = "starttls"
			}
		}
		cfg = ChannelConfig{
			SMTPHost: strings.TrimSpace(req.SMTPHost),
			SMTPPort: port,
			SMTPUser: strings.TrimSpace(req.SMTPUser),
			SMTPPass: req.SMTPPass,
			SMTPFrom: strings.TrimSpace(req.SMTPFrom),
			SMTPTo:   strings.TrimSpace(req.SMTPTo),
			SMTPTLS:  tlsMode,
		}
		if err := validateSMTPConfig(cfg, s.allowTestLoopback); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported provider %q (supported: discord, telegram, smtp, webhook)", req.Provider)
	}

	rawCfg, _ := json.Marshal(cfg)
	cfgEnc, err := crypto.Encrypt(string(rawCfg))
	if err != nil {
		return nil, fmt.Errorf("encrypt notification config: %w", err)
	}

	events := normalizeEvents(req.Events)
	eventsJSON, _ := json.Marshal(events)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	projectID := ""
	if req.ProjectID != nil {
		projectID = strings.TrimSpace(*req.ProjectID)
	}
	serviceID := ""
	if req.ServiceID != nil {
		serviceID = strings.TrimSpace(*req.ServiceID)
	}

	b := make([]byte, 4)
	_, _ = rand.Read(b)
	id := "notif-" + hex.EncodeToString(b)

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_channels (id, name, provider, config_enc, events_json, project_id, service_id, enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, id, name, provider, cfgEnc, string(eventsJSON), projectID, serviceID, enabled); err != nil {
		return nil, err
	}

	ch := &Channel{
		ID:               id,
		Name:             name,
		Provider:         provider,
		Events:           events,
		ProjectID:        projectID,
		ServiceID:        serviceID,
		Enabled:          enabled,
		ChatID:           cfg.ChatID,
		SMTPHost:         cfg.SMTPHost,
		SMTPPort:         cfg.SMTPPort,
		SMTPUser:         cfg.SMTPUser,
		SMTPFrom:         cfg.SMTPFrom,
		SMTPTo:           cfg.SMTPTo,
		SMTPTLS:          cfg.SMTPTLS,
		HasSigningSecret: cfg.SigningSecret != "",
		HasSecret:        cfg.BotToken != "" || cfg.WebhookURL != "" || cfg.SMTPPass != "",
		CreatedAt:        time.Now(),
	}
	if cfg.WebhookURL != "" {
		ch.WebhookHint = maskWebhookURL(cfg.WebhookURL)
	}
	s.recordAudit(ctx, "notification.create", fmt.Sprintf("%s (%s)", ch.Name, ch.Provider), "success")
	return ch, nil
}

func (s *Service) UpdateChannel(ctx context.Context, id string, req UpsertChannelRequest) (*Channel, error) {
	if s.db == nil {
		return nil, errors.New("notifications database unavailable")
	}
	var existingProvider, existingCfgEnc string
	var existingEnabled bool
	var existingName, existingEventsJSON, existingProjectID, existingServiceID string
	err := s.db.QueryRowContext(ctx, `
		SELECT name, provider, config_enc, events_json, project_id, service_id, enabled
		FROM notification_channels WHERE id = ?
	`, id).Scan(&existingName, &existingProvider, &existingCfgEnc, &existingEventsJSON, &existingProjectID, &existingServiceID, &existingEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("notification channel not found")
	}
	if err != nil {
		return nil, err
	}

	var cfg ChannelConfig
	if dec, derr := crypto.Decrypt(existingCfgEnc); derr == nil {
		_ = json.Unmarshal([]byte(dec), &cfg)
	}

	changed := make([]string, 0, 5)
	if req.Name != "" && strings.TrimSpace(req.Name) != existingName {
		existingName = strings.TrimSpace(req.Name)
		changed = append(changed, "name")
	}
	if existingProvider == "discord" && strings.TrimSpace(req.WebhookURL) != "" {
		urlVal, vErr := validateWebhookURL(req.WebhookURL, s.allowTestHTTP, s.allowTestLoopback)
		if vErr != nil {
			return nil, vErr
		}
		cfg.WebhookURL = urlVal
		changed = append(changed, "webhookUrl")
	}
	if existingProvider == "webhook" {
		if strings.TrimSpace(req.WebhookURL) != "" {
			urlVal, vErr := validateGenericWebhookURL(req.WebhookURL, s.allowTestHTTP, s.allowTestLoopback)
			if vErr != nil {
				return nil, vErr
			}
			cfg.WebhookURL = urlVal
			changed = append(changed, "webhookUrl")
		}
		if strings.TrimSpace(req.SigningSecret) != "" {
			cfg.SigningSecret = strings.TrimSpace(req.SigningSecret)
			changed = append(changed, "signingSecret")
		}
	}
	if existingProvider == "smtp" {
		if strings.TrimSpace(req.SMTPHost) != "" {
			cfg.SMTPHost = strings.TrimSpace(req.SMTPHost)
			changed = append(changed, "smtpHost")
		}
		if req.SMTPPort > 0 {
			cfg.SMTPPort = req.SMTPPort
			changed = append(changed, "smtpPort")
		}
		if req.SMTPUser != "" {
			cfg.SMTPUser = strings.TrimSpace(req.SMTPUser)
			changed = append(changed, "smtpUser")
		}
		if req.SMTPPass != "" {
			cfg.SMTPPass = req.SMTPPass
			changed = append(changed, "smtpPass")
		}
		if strings.TrimSpace(req.SMTPFrom) != "" {
			cfg.SMTPFrom = strings.TrimSpace(req.SMTPFrom)
			changed = append(changed, "smtpFrom")
		}
		if strings.TrimSpace(req.SMTPTo) != "" {
			cfg.SMTPTo = strings.TrimSpace(req.SMTPTo)
			changed = append(changed, "smtpTo")
		}
		if strings.TrimSpace(req.SMTPTLS) != "" {
			cfg.SMTPTLS = strings.ToLower(strings.TrimSpace(req.SMTPTLS))
			changed = append(changed, "smtpTls")
		}
		if vErr := validateSMTPConfig(cfg, s.allowTestLoopback); vErr != nil {
			return nil, vErr
		}
	}
	if existingProvider == "telegram" {
		if strings.TrimSpace(req.BotToken) != "" {
			token := strings.TrimSpace(req.BotToken)
			targetChat := cfg.ChatID
			if strings.TrimSpace(req.ChatID) != "" {
				targetChat = strings.TrimSpace(req.ChatID)
			}
			if vErr := validateTelegramConfig(token, targetChat, s.allowTestHTTP); vErr != nil {
				return nil, vErr
			}
			cfg.BotToken = token
			changed = append(changed, "botToken")
		}
		if strings.TrimSpace(req.ChatID) != "" && strings.TrimSpace(req.ChatID) != cfg.ChatID {
			chatID := strings.TrimSpace(req.ChatID)
			if !telegramChatPattern.MatchString(chatID) {
				return nil, errors.New("invalid telegram chat ID (expected numeric ID, e.g. 123456789 or -1001234567890)")
			}
			cfg.ChatID = chatID
			changed = append(changed, "chatId")
		}
	}
	if req.Events != nil {
		b, _ := json.Marshal(normalizeEvents(req.Events))
		if string(b) != existingEventsJSON {
			changed = append(changed, "events")
		}
		existingEventsJSON = string(b)
	}
	if req.ProjectID != nil {
		next := strings.TrimSpace(*req.ProjectID)
		if next != existingProjectID {
			existingProjectID = next
			changed = append(changed, "projectId")
		}
	}
	if req.ServiceID != nil {
		next := strings.TrimSpace(*req.ServiceID)
		if next != existingServiceID {
			existingServiceID = next
			changed = append(changed, "serviceId")
		}
	}
	if req.Enabled != nil {
		if *req.Enabled != existingEnabled {
			changed = append(changed, "enabled")
		}
		existingEnabled = *req.Enabled
	}

	rawCfg, _ := json.Marshal(cfg)
	cfgEnc, err := crypto.Encrypt(string(rawCfg))
	if err != nil {
		return nil, fmt.Errorf("encrypt notification config: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, `
		UPDATE notification_channels
		SET name = ?, config_enc = ?, events_json = ?, project_id = ?, service_id = ?, enabled = ?
		WHERE id = ?
	`, existingName, cfgEnc, existingEventsJSON, existingProjectID, existingServiceID, existingEnabled, id); err != nil {
		return nil, err
	}

	channels, err := s.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		if c.ID == id {
			target := fmt.Sprintf("%s (%s)", c.Name, c.Provider)
			if len(changed) > 0 {
				target = fmt.Sprintf("%s (%s; changed=%s)", c.Name, c.Provider, strings.Join(changed, ","))
			}
			s.recordAudit(ctx, "notification.update", target, "success")
			return &c, nil
		}
	}
	return nil, errors.New("updated channel not found")
}

func (s *Service) DeleteChannel(ctx context.Context, id string) error {
	if s.db == nil {
		return errors.New("notifications database unavailable")
	}
	var name, provider string
	_ = s.db.QueryRowContext(ctx, `SELECT name, provider FROM notification_channels WHERE id = ?`, id).Scan(&name, &provider)
	res, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("notification channel not found")
	}
	target := id
	if name != "" {
		target = fmt.Sprintf("%s (%s)", name, provider)
	}
	s.recordAudit(ctx, "notification.delete", target, "success")
	return nil
}

// TestChannel delivers a synchronous test alert and surfaces provider errors.
func (s *Service) TestChannel(ctx context.Context, id string) error {
	if s.db == nil {
		return errors.New("notifications database unavailable")
	}
	var name, provider, cfgEnc string
	err := s.db.QueryRowContext(ctx, `
		SELECT name, provider, config_enc FROM notification_channels WHERE id = ?
	`, id).Scan(&name, &provider, &cfgEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("notification channel not found")
	}
	if err != nil {
		return err
	}
	dec, err := crypto.Decrypt(cfgEnc)
	if err != nil {
		return fmt.Errorf("decrypt channel credentials: %w", err)
	}
	var cfg ChannelConfig
	if err := json.Unmarshal([]byte(dec), &cfg); err != nil {
		return err
	}
	err = s.sendProvider(ctx, provider, cfg, "test", "GOPOD Notification Test", fmt.Sprintf("Channel %q is connected and ready.", name), map[string]string{"Status": "OK"})
	s.recordDeliveryResult(ctx, id, err)
	status := "success"
	if err != nil {
		status = "failure"
	}
	s.recordAudit(ctx, "notification.test", fmt.Sprintf("%s (%s)", name, provider), status)
	return err
}

func (s *Service) recordDeliveryResult(ctx context.Context, id string, deliveryErr error) {
	if s.db == nil || id == "" {
		return
	}
	if deliveryErr == nil {
		_, _ = s.db.ExecContext(ctx, `
			UPDATE notification_channels
			SET last_sent_at = ?, last_error = ''
			WHERE id = ?
		`, time.Now().UTC(), id)
		return
	}
	msg := deliveryErr.Error()
	if len(msg) > 240 {
		msg = msg[:240]
	}
	_, _ = s.db.ExecContext(ctx, `
		UPDATE notification_channels
		SET last_error = ?
		WHERE id = ?
	`, msg, id)
}

func matchesScope(channelProjectID, channelServiceID string, fields map[string]string) bool {
	if channelProjectID != "" {
		val := strings.TrimSpace(fields["projectId"])
		if val == "" {
			val = strings.TrimSpace(fields["Project"])
		}
		if !strings.EqualFold(val, channelProjectID) {
			return false
		}
	}
	if channelServiceID != "" {
		val := strings.TrimSpace(fields["serviceId"])
		if val == "" {
			val = strings.TrimSpace(fields["Service"])
		}
		if !strings.EqualFold(val, channelServiceID) {
			return false
		}
	}
	return true
}

// NotifyAsync fans out matching events asynchronously with a bounded timeout.
func (s *Service) NotifyAsync(event, title, message string, fields map[string]string) {
	if s == nil || s.db == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		rows, err := s.db.QueryContext(ctx, `
			SELECT id, name, provider, config_enc, events_json, project_id, service_id
			FROM notification_channels WHERE enabled = 1
		`)
		if err != nil {
			return
		}
		defer rows.Close()

		type target struct {
			id       string
			name     string
			provider string
			cfg      ChannelConfig
		}
		var targets []target
		for rows.Next() {
			var id, name, provider, cfgEnc, evJSON, projectID, serviceID string
			if err := rows.Scan(&id, &name, &provider, &cfgEnc, &evJSON, &projectID, &serviceID); err != nil {
				continue
			}
			var subscribed []string
			_ = json.Unmarshal([]byte(evJSON), &subscribed)
			matched := false
			for _, ev := range subscribed {
				if ev == event {
					matched = true
					break
				}
			}
			if !matched || !matchesScope(projectID, serviceID, fields) {
				continue
			}
			dec, derr := crypto.Decrypt(cfgEnc)
			if derr != nil {
				continue
			}
			var cfg ChannelConfig
			if json.Unmarshal([]byte(dec), &cfg) != nil {
				continue
			}
			targets = append(targets, target{id: id, name: name, provider: provider, cfg: cfg})
		}
		if err := rows.Err(); err != nil {
			log.Printf("[notifications] channel listing failed: %v", err)
			return
		}

		for _, t := range targets {
			delivErr := s.sendProvider(ctx, t.provider, t.cfg, event, title, message, fields)
			s.recordDeliveryResult(ctx, t.id, delivErr)
			if delivErr != nil {
				log.Printf("[notifications] channel %q (%s) delivery failed: %v", t.name, t.provider, delivErr)
			}
		}
	}()
}

func (s *Service) sendProvider(ctx context.Context, provider string, cfg ChannelConfig, event, title, message string, fields map[string]string) error {
	switch provider {
	case "discord":
		color := 0x5E6AD2
		if strings.Contains(event, "failed") || strings.Contains(event, "alert") {
			color = 0xEF4444
		} else if strings.Contains(event, "succeeded") {
			color = 0x22C55E
		}
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		embedFields := make([]map[string]any, 0, len(keys))
		for _, k := range keys {
			if strings.TrimSpace(fields[k]) == "" {
				continue
			}
			embedFields = append(embedFields, map[string]any{
				"name":   k,
				"value":  fields[k],
				"inline": true,
			})
		}
		payload := map[string]any{
			"username": "GOPOD",
			"embeds": []map[string]any{
				{
					"title":       title,
					"description": message,
					"color":       color,
					"fields":      embedFields,
					"timestamp":   time.Now().UTC().Format(time.RFC3339),
				},
			},
		}
		return s.postJSON(ctx, cfg.WebhookURL, payload, "")

	case "telegram":
		var b strings.Builder
		fmt.Fprintf(&b, "<b>%s</b>\n%s", html.EscapeString(title), html.EscapeString(message))
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if strings.TrimSpace(fields[k]) != "" {
				fmt.Fprintf(&b, "\n• %s: <code>%s</code>", html.EscapeString(k), html.EscapeString(fields[k]))
			}
		}
		endpoint := fmt.Sprintf("%s/bot%s/sendMessage", strings.TrimRight(s.telegramAPIBase, "/"), cfg.BotToken)
		payload := map[string]any{
			"chat_id":    cfg.ChatID,
			"text":       b.String(),
			"parse_mode": "HTML",
		}
		return s.postJSON(ctx, endpoint, payload, "")

	case "webhook":
		payload := map[string]any{
			"event":     event,
			"title":     title,
			"message":   message,
			"fields":    fields,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"source":    "gopod",
		}
		return s.postJSON(ctx, cfg.WebhookURL, payload, cfg.SigningSecret)

	case "smtp":
		return s.sendSMTP(ctx, cfg, event, title, message, fields)

	default:
		return fmt.Errorf("unsupported provider %q", provider)
	}
}

func (s *Service) postJSON(ctx context.Context, targetURL string, payload any, signingSecret string) error {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	backoffs := []time.Duration{0, 400 * time.Millisecond, 1200 * time.Millisecond}
	var lastErr error
	for attempt, wait := range backoffs {
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
		if reqErr != nil {
			return reqErr
		}
		req.Header.Set("Content-Type", "application/json")
		if signingSecret != "" {
			mac := hmac.New(sha256.New, []byte(signingSecret))
			mac.Write(bodyBytes)
			req.Header.Set("X-GoPod-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		resp, doErr := s.httpClient.Do(req)
		if doErr != nil {
			lastErr = doErr
			if attempt < len(backoffs)-1 && ctx.Err() == nil {
				continue
			}
			return lastErr
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_ = resp.Body.Close()
			return nil
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		lastErr = fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if !retryable || attempt == len(backoffs)-1 || ctx.Err() != nil {
			return lastErr
		}
	}
	return lastErr
}
