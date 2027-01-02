package podman

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeTimeRefRejectsNegativeAndZeroUnix(t *testing.T) {
	for _, raw := range []string{"", "0", "-62135596800", "0001-01-01T00:00:00Z"} {
		if got := normalizeTimeRef(raw); got != "" {
			t.Fatalf("normalizeTimeRef(%q) = %q, want empty", raw, got)
		}
	}
	if got := normalizeTimeRef("1700000000"); got != "2023-11-14T22:13:20Z" {
		t.Fatalf("normalizeTimeRef(1700000000) = %q, want 2023-11-14T22:13:20Z", got)
	}
}

func TestInspectContainerStateParsesOOMAndRestartPolicy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"State": { "Status": "exited", "Running": false, "ExitCode": 137, "OOMKilled": true },
			"HostConfig": { "RestartPolicy": { "Name": "no" } },
			"Config": { "Labels": { "io.gopod.service": "svc-1" } }
		}`))
	}))
	defer srv.Close()

	client := &Client{httpClient: srv.Client()}
	// Route libpod http://d/... requests to the local httptest server.
	client.httpClient.Transport = rewriteHostTransport{base: srv.URL, rt: srv.Client().Transport}

	st, err := client.InspectContainerState(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("InspectContainerState: %v", err)
	}
	if !st.OOMKilled || st.ExitCode != 137 || st.RestartPolicy != "no" {
		t.Fatalf("unexpected inspect state: %+v", st)
	}
}

type rewriteHostTransport struct {
	base string
	rt   http.RoundTripper
}

func (t rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = t.base[len("http://"):]
	rt := t.rt
	if rt == nil {
		rt = http.DefaultTransport
	}
	return rt.RoundTrip(clone)
}
