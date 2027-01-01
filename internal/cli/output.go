package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
)

// printJSON writes v as indented JSON.
func printJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// listKeys are the response keys that hold a list of rows.
var listKeys = []string{"projects", "services", "deployments", "domains", "snapshots", "items", "entries", "envVars", "tokens", "actions", "destinations", "schedules", "channels", "apps", "repositories", "branches", "composeFiles", "sshKeys", "gitTokens", "registries", "secrets", "githubApps", "templates"}

// tableColumns are preferred columns per row shape, in order.
var tableColumns = []string{"id", "name", "key", "label", "hostname", "projectId", "serviceId", "type", "status", "value", "secret", "image", "number", "trigger", "action", "actor", "volumeName", "cron", "destinationId", "enabled", "size", "createdAt", "startedAt"}

// listEnvelopeMeta are the non-row keys a list envelope may carry beside its rows.
var listEnvelopeMeta = map[string]bool{"kind": true, "hasMore": true, "nextCursor": true, "limit": true, "offset": true, "total": true, "source": true, "serviceId": true}

// printHuman renders an action result as a table when it is list-shaped, otherwise key/value or JSON.
func printHuman(w io.Writer, v any) {
	switch val := v.(type) {
	case map[string]any:
		if logs, ok := val["logs"].(string); ok {
			fmt.Fprintln(w, strings.TrimRight(logs, "\n"))
			return
		}
		if rows, ok := listEnvelope(val); ok {
			printRows(w, rows)
			return
		}
		printKV(w, val)
	case []any:
		printRows(w, val)
	case nil:
		fmt.Fprintln(w, "OK")
	default:
		printJSON(w, v)
	}
}

func listEnvelope(m map[string]any) ([]any, bool) {
	for _, k := range listKeys {
		rows, ok := m[k].([]any)
		if !ok {
			continue
		}
		envelope := true
		for key := range m {
			if key != k && !listEnvelopeMeta[key] {
				envelope = false
				break
			}
		}
		if envelope {
			return rows, true
		}
	}
	return nil, false
}

func printRows(w io.Writer, rows []any) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "(none)")
		return
	}
	first, ok := rows[0].(map[string]any)
	if !ok {
		for _, r := range rows {
			fmt.Fprintln(w, scalar(r))
		}
		return
	}
	var cols []string
	for _, c := range tableColumns {
		if _, exists := first[c]; exists {
			cols = append(cols, c)
		}
		if len(cols) >= 6 {
			break
		}
	}
	if len(cols) == 0 {
		for k := range first {
			cols = append(cols, k)
		}
		sort.Strings(cols)
		if len(cols) > 6 {
			cols = cols[:6]
		}
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = strings.ToUpper(c)
	}
	fmt.Fprintln(tw, strings.Join(header, "\t"))
	for _, r := range rows {
		m, _ := r.(map[string]any)
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = truncate(scalar(m[c]), 48)
		}
		fmt.Fprintln(tw, strings.Join(vals, "\t"))
	}
	_ = tw.Flush()
}

func printKV(w io.Writer, m map[string]any) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, k := range keys {
		v := m[k]
		switch v.(type) {
		case map[string]any:
			b, _ := json.MarshalIndent(v, "", "  ")
			fmt.Fprintf(tw, "%s\t%s\n", k, string(b))
		case []any:
			b, _ := json.Marshal(v)
			fmt.Fprintf(tw, "%s\t%s\n", k, truncate(string(b), 100))
		default:
			fmt.Fprintf(tw, "%s\t%s\n", k, scalar(v))
		}
	}
	_ = tw.Flush()
}

func scalar(v any) string {
	switch val := v.(type) {
	case nil:
		return "-"
	case string:
		if val == "" {
			return "-"
		}
		return val
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%.2f", val)
	case bool:
		if val {
			return "yes"
		}
		return "no"
	default:
		b, _ := json.Marshal(val)
		return string(b)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
