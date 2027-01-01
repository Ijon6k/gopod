package podman

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// deleteLibpodObject removes one Podman resource over the libpod API. It
// returns handled=false when the client is CLI-only so callers can fall back.
// A 404 is treated as success so teardown stays idempotent for stale IDs.
func (c *Client) deleteLibpodObject(ctx context.Context, resource, id string, force bool, errLabel string) (bool, error) {
	if c.httpClient == nil {
		return false, nil
	}
	reqURL := fmt.Sprintf("http://d/%s/libpod/%s/%s?force=%t", c.libpodVersion(), resource, url.PathEscape(id), force)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, reqURL, nil)
	if err != nil {
		return true, err
	}
	resp, cancel, err := c.do(ctx, writeTimeout, req)
	if err != nil {
		return true, fmt.Errorf("%s: %w", errLabel, err)
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return true, nil
	}
	body, _ := io.ReadAll(resp.Body)
	return true, fmt.Errorf("%s (%d): %s", errLabel, resp.StatusCode, strings.TrimSpace(string(body)))
}
