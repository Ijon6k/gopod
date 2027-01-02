package ingress

import "testing"

func TestExtractAccessLogClientIP(t *testing.T) {
	tests := []struct {
		name string
		req  map[string]interface{}
		want string
	}{
		{
			name: "prefers public Cf-Connecting-Ip over bridge remote_ip",
			req: map[string]interface{}{
				"remote_ip": "10.90.4.2",
				"client_ip": "10.90.4.2",
				"headers": map[string]interface{}{
					"Cf-Connecting-Ip": []interface{}{"198.51.100.42"},
					"X-Forwarded-For":  []interface{}{"203.0.113.1, 10.90.4.2"},
				},
			},
			want: "198.51.100.42",
		},
		{
			name: "handles lowercase cf-connecting-ip with IPv6",
			req: map[string]interface{}{
				"remote_ip": "10.89.0.3",
				"headers": map[string]interface{}{
					"cf-connecting-ip": []interface{}{"2a09:bac1:34a0:10::23:3c6"},
				},
			},
			want: "2a09:bac1:34a0:10::23:3c6",
		},
		{
			name: "uses rightmost public X-Forwarded-For when no CF header",
			req: map[string]interface{}{
				"remote_ip": "10.90.4.2",
				"headers": map[string]interface{}{
					"X-Forwarded-For": []interface{}{"198.51.100.1, 203.0.113.77, 10.90.4.2"},
				},
			},
			want: "203.0.113.77",
		},
		{
			name: "uses Caddy client_ip when public",
			req: map[string]interface{}{
				"remote_ip": "10.90.4.2",
				"client_ip": "203.0.113.15",
			},
			want: "203.0.113.15",
		},
		{
			name: "falls back to private remote_ip for direct LAN access",
			req: map[string]interface{}{
				"remote_ip": "192.168.1.50",
			},
			want: "192.168.1.50",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractAccessLogClientIP(tc.req); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
