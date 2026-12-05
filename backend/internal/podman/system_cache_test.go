package podman

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type infoCountingTransport struct {
	infoHits atomic.Int32
}

func (tr *infoCountingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/_ping") {
		resp := &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("OK")),
			Request:    req,
		}
		resp.Header.Set("Libpod-Api-Version", "5.0.0")
		return resp, nil
	}
	if strings.HasSuffix(req.URL.Path, "/info") {
		tr.infoHits.Add(1)
		body := `{"host":{"hostname":"vps-1","cpus":2,"memTotal":2147483648,"memFree":1073741824,"cpuUtilization":{"userPercent":1.5,"systemPercent":0.5},"distribution":{"distribution":"alpine","version":"3.20"},"security":{"rootless":true}},"version":{"Version":"5.0.0"},"store":{"containerStore":{"running":1,"stopped":0,"number":1}}}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(body)),
			Request:    req,
		}, nil
	}
	return &http.Response{
		StatusCode: http.StatusNotFound,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    req,
	}, nil
}

func TestGetSystemInfoTTLCache(t *testing.T) {
	tr := &infoCountingTransport{}
	c := &Client{
		httpClient: &http.Client{Transport: tr},
		sysInfoTTL: 150 * time.Millisecond,
	}

	ctx := context.Background()
	info1, err := c.GetSystemInfo(ctx)
	if err != nil {
		t.Fatalf("first GetSystemInfo: %v", err)
	}
	info2, err := c.GetSystemInfo(ctx)
	if err != nil {
		t.Fatalf("second GetSystemInfo: %v", err)
	}
	if tr.infoHits.Load() != 1 {
		t.Fatalf("expected 1 daemon /info probe inside TTL, got %d", tr.infoHits.Load())
	}

	// Returned shallow copy must protect cached copy against caller mutation
	info2.Hostname = "mutated-by-caller"
	info3, err := c.GetSystemInfo(ctx)
	if err != nil {
		t.Fatalf("third GetSystemInfo: %v", err)
	}
	if info3.Hostname != info1.Hostname {
		t.Fatalf("cache was mutated by caller: got %q want %q", info3.Hostname, info1.Hostname)
	}

	time.Sleep(180 * time.Millisecond)
	if _, err := c.GetSystemInfo(ctx); err != nil {
		t.Fatalf("expired GetSystemInfo: %v", err)
	}
	if tr.infoHits.Load() != 2 {
		t.Fatalf("expected second daemon /info probe after TTL expiry, got %d", tr.infoHits.Load())
	}
}
