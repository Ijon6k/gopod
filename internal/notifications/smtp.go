package notifications

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

func sanitizeHeaderValue(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func parseRecipientList(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		clean := sanitizeHeaderValue(p)
		if clean == "" {
			continue
		}
		addr, err := mail.ParseAddress(clean)
		if err != nil {
			return nil, fmt.Errorf("invalid recipient email %q", clean)
		}
		out = append(out, addr.Address)
	}
	if len(out) == 0 {
		return nil, errors.New("at least one valid smtpTo recipient email is required")
	}
	return out, nil
}

func validateSMTPConfig(cfg ChannelConfig, allowLoopback bool) error {
	host := strings.ToLower(strings.TrimSpace(cfg.SMTPHost))
	if host == "" || strings.ContainsAny(host, " \t\r\n/:") {
		return errors.New("valid smtpHost is required")
	}
	if !allowLoopback {
		if host == "localhost" || host == "metadata.google.internal" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return fmt.Errorf("smtp host %q is not permitted", host)
		}
		if ip := net.ParseIP(host); ip != nil && isBlockedWebhookIP(ip) {
			return fmt.Errorf("smtp host IP %q is not permitted", host)
		}
	}
	if cfg.SMTPPort <= 0 || cfg.SMTPPort > 65535 {
		return errors.New("smtpPort must be between 1 and 65535")
	}
	from := sanitizeHeaderValue(cfg.SMTPFrom)
	if from == "" {
		return errors.New("smtpFrom email address is required")
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return fmt.Errorf("invalid smtpFrom email %q", from)
	}
	if _, err := parseRecipientList(cfg.SMTPTo); err != nil {
		return err
	}
	tlsMode := strings.ToLower(strings.TrimSpace(cfg.SMTPTLS))
	switch tlsMode {
	case "", "starttls", "tls", "none":
	default:
		return errors.New("smtpTls must be starttls, tls, or none")
	}
	return nil
}

func (s *Service) dialSMTP(ctx context.Context, cfg ChannelConfig) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	host := strings.TrimSpace(cfg.SMTPHost)
	port := fmt.Sprintf("%d", cfg.SMTPPort)
	addr := net.JoinHostPort(host, port)

	if s.allowTestLoopback {
		return dialer.DialContext(ctx, "tcp", addr)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedWebhookIP(ip) {
			return nil, fmt.Errorf("smtp IP %q is not permitted", host)
		}
		return dialer.DialContext(ctx, "tcp", addr)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("resolve smtp host %q: %w", host, err)
	}
	for _, ipAddr := range ips {
		if isBlockedWebhookIP(ipAddr.IP) {
			return nil, fmt.Errorf("smtp host %q resolved to blocked IP %s", host, ipAddr.IP.String())
		}
	}
	var lastErr error
	for _, ipAddr := range ips {
		conn, dialErr := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ipAddr.IP.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, fmt.Errorf("dial smtp host %q: %w", host, lastErr)
}

func (s *Service) sendSMTP(ctx context.Context, cfg ChannelConfig, event, title, message string, fields map[string]string) error {
	if s.smtpSender != nil {
		return s.smtpSender(ctx, cfg, event, title, message, fields)
	}
	if err := validateSMTPConfig(cfg, s.allowTestLoopback); err != nil {
		return err
	}
	recipients, err := parseRecipientList(cfg.SMTPTo)
	if err != nil {
		return err
	}
	fromAddr, err := mail.ParseAddress(sanitizeHeaderValue(cfg.SMTPFrom))
	if err != nil {
		return err
	}

	host := strings.TrimSpace(cfg.SMTPHost)
	tlsMode := strings.ToLower(strings.TrimSpace(cfg.SMTPTLS))
	if tlsMode == "" {
		if cfg.SMTPPort == 465 {
			tlsMode = "tls"
		} else {
			tlsMode = "starttls"
		}
	}

	conn, err := s.dialSMTP(ctx, cfg)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	if tlsMode == "tls" {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return fmt.Errorf("smtp TLS handshake: %w", err)
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client init: %w", err)
	}
	defer func() { _ = client.Close() }()

	if tlsMode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("smtp STARTTLS: %w", err)
			}
		} else if !s.allowTestLoopback {
			return errors.New("smtp server does not advertise STARTTLS")
		}
	}

	if user := strings.TrimSpace(cfg.SMTPUser); user != "" && cfg.SMTPPass != "" {
		auth := smtp.PlainAuth("", user, cfg.SMTPPass, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(fromAddr.Address); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp RCPT TO %s: %w", rcpt, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}

	subject := sanitizeHeaderValue("[GoPod] " + title)
	var body strings.Builder
	fmt.Fprintf(&body, "From: %s\r\n", fromAddr.String())
	fmt.Fprintf(&body, "To: %s\r\n", strings.Join(recipients, ", "))
	fmt.Fprintf(&body, "Subject: %s\r\n", subject)
	fmt.Fprintf(&body, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&body, "Content-Type: text/plain; charset=UTF-8\r\n")
	fmt.Fprintf(&body, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&body, "\r\n%s\r\n", message)
	if event != "" {
		fmt.Fprintf(&body, "\r\nEvent: %s\r\n", sanitizeHeaderValue(event))
	}
	for k, v := range fields {
		if strings.TrimSpace(v) != "" {
			fmt.Fprintf(&body, "%s: %s\r\n", sanitizeHeaderValue(k), sanitizeHeaderValue(v))
		}
	}

	if _, err := w.Write([]byte(body.String())); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}
	_ = client.Quit()
	return nil
}
