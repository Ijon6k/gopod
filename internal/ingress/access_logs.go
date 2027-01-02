package ingress

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (r *Reconciler) ReadAccessLogs(limit int) []AccessLogItem {
	if limit <= 0 {
		limit = 50
	}

	candidates := []string{
		r.logFilePath,
		"./caddy/logs/access.log",
		"../caddy/logs/access.log",
		"/var/log/caddy/access.log",
	}
	if home, errHome := os.UserHomeDir(); errHome == nil {
		candidates = append(candidates, filepath.Join(home, ".local", "share", "gopod", "logs", "access.log"))
	}

	var file *os.File
	for _, p := range candidates {
		if p == "" {
			continue
		}
		if f, err := os.Open(p); err == nil {
			file = f
			break
		}
	}

	if file == nil {
		return []AccessLogItem{}
	}
	defer file.Close()

	// Bound disk I/O: seek to end of file if larger than tail buffer
	if fi, err := file.Stat(); err == nil {
		const bytesPerLineEstimate = 1024
		tailBytes := int64(limit * bytesPerLineEstimate * 2)
		if tailBytes < 64*1024 {
			tailBytes = 64 * 1024
		}
		if fi.Size() > tailBytes {
			_, _ = file.Seek(fi.Size()-tailBytes, io.SeekStart)
			// Discard first partial line after seek
			br := bufio.NewReader(file)
			_, _ = br.ReadString('\n')
		}
	}

	// Maintain circular buffer of the most recent lines
	lines := make([]string, 0, limit)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		text := scanner.Text()
		if len(text) == 0 {
			continue
		}
		if len(lines) < limit {
			lines = append(lines, text)
		} else {
			lines = append(lines[1:], text)
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("[WARN] Error reading access logs: %v", err)
	}

	// Parse in reverse chronological order (newest first)
	logs := make([]AccessLogItem, 0, len(lines))
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		var raw map[string]interface{}
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}

		req, _ := raw["request"].(map[string]interface{})
		if req == nil {
			continue
		}
		uri, _ := req["uri"].(string)
		if uri == "" {
			continue
		}

		host, _ := req["host"].(string)
		method, _ := req["method"].(string)
		clientIP := extractAccessLogClientIP(req)
		status, _ := raw["status"].(float64)
		duration, _ := raw["duration"].(float64)
		ts, _ := raw["ts"].(float64)

		sec := int64(ts)
		nsec := int64((ts - float64(sec)) * 1e9)
		logTime := time.Unix(sec, nsec)

		bytesSent := "—"
		if sizeVal, ok := raw["size"].(float64); ok && sizeVal > 0 {
			if sizeVal < 1024 {
				bytesSent = fmt.Sprintf("%d B", int64(sizeVal))
			} else if sizeVal < 1024*1024 {
				bytesSent = fmt.Sprintf("%.1f KB", sizeVal/1024.0)
			} else {
				bytesSent = fmt.Sprintf("%.1f MB", sizeVal/(1024.0*1024.0))
			}
		} else if bytesVal, ok := raw["bytes_read"].(float64); ok && bytesVal > 0 {
			bytesSent = fmt.Sprintf("%.1f KB", bytesVal/1024.0)
		}

		upstream := "—"
		if u, ok := raw["upstream"].(string); ok && u != "" {
			upstream = u
		} else if u, ok := raw["upstream_addr"].(string); ok && u != "" {
			upstream = u
		} else if u, ok := raw["dial"].(string); ok && u != "" {
			upstream = u
		} else if host != "" {
			upstream = host
		}

		r.mu.RLock()
		hdMap := r.hostDomainMap
		r.mu.RUnlock()

		cleanHostKey := strings.ToLower(host)
		if idx := strings.Index(cleanHostKey, ":"); idx != -1 {
			cleanHostKey = cleanHostKey[:idx]
		}

		var serviceID, projectID, serviceName string
		if d, ok := hdMap[cleanHostKey]; ok {
			serviceID = d.ServiceID
			projectID = d.ProjectID
			if d.TargetContainer != "" {
				serviceName = d.TargetContainer
			} else if d.ServiceID != "" {
				serviceName = d.ServiceID
			}
		}

		logs = append(logs, AccessLogItem{
			ID:          fmt.Sprintf("log-%d", len(logs)+1),
			Timestamp:   logTime.Format(time.RFC3339),
			TimeAgo:     timeAgo(logTime),
			ClientIP:    clientIP,
			Method:      method,
			Host:        host,
			URI:         uri,
			Status:      int(status),
			DurationMs:  duration * 1000,
			BytesSent:   bytesSent,
			Upstream:    upstream,
			ServiceID:   serviceID,
			ProjectID:   projectID,
			ServiceName: serviceName,
		})
	}

	return logs
}

func isPrivateOrLoopbackIP(raw string) bool {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(raw), "[]"))
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

func headerValueCaseInsensitive(headers map[string]interface{}, target string) string {
	for k, v := range headers {
		if !strings.EqualFold(k, target) {
			continue
		}
		switch val := v.(type) {
		case []interface{}:
			if len(val) > 0 {
				if s, ok := val[0].(string); ok {
					return strings.TrimSpace(s)
				}
			}
		case string:
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// extractAccessLogClientIP resolves the visitor IP from a Caddy JSON access log
// request object, preferring Cloudflare/Caddy forwarded headers over the
// container bridge remote_ip when behind a proxy or tunnel.
func extractAccessLogClientIP(req map[string]interface{}) string {
	headers, _ := req["headers"].(map[string]interface{})
	remoteIP, _ := req["remote_ip"].(string)
	clientIP, _ := req["client_ip"].(string)
	remoteIP = strings.TrimSpace(remoteIP)
	clientIP = strings.TrimSpace(clientIP)

	if headers != nil {
		if cf := headerValueCaseInsensitive(headers, "Cf-Connecting-Ip"); cf != "" {
			if ip := net.ParseIP(strings.Trim(cf, "[]")); ip != nil && !isPrivateOrLoopbackIP(ip.String()) {
				return ip.String()
			}
		}
	}

	if clientIP != "" && !isPrivateOrLoopbackIP(clientIP) {
		return clientIP
	}

	if headers != nil {
		if xff := headerValueCaseInsensitive(headers, "X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.Trim(strings.TrimSpace(parts[i]), "[]")
				if ip := net.ParseIP(candidate); ip != nil && !isPrivateOrLoopbackIP(ip.String()) {
					return ip.String()
				}
			}
		}
	}

	if clientIP != "" {
		return clientIP
	}
	return remoteIP
}

func timeAgo(t time.Time) string {
	diff := time.Since(t)
	if diff < time.Minute {
		return fmt.Sprintf("%ds ago", int(diff.Seconds()))
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm ago", int(diff.Minutes()))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(diff.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(diff.Hours()/24))
}

// ReadCurrentCaddyfile returns the active raw Caddyfile from disk.
