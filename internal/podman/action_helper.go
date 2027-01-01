package podman

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// postLibpodAction performs a lifecycle POST against a libpod resource and
// centralizes success-status handling and error formatting. handled=false
// tells the caller to use the CLI fallback.
func (c *Client) postLibpodAction(ctx context.Context, resource, id, action, errLabel string, acceptStatuses ...int) (bool, error) {
	if c.httpClient == nil {
		return false, nil
	}
	reqURL := fmt.Sprintf("http://d/%s/libpod/%s/%s/%s", c.libpodVersion(), resource, url.PathEscape(id), action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, nil)
	if err != nil {
		return true, err
	}
	resp, cancel, err := c.do(ctx, writeTimeout, req)
	if err != nil {
		return true, fmt.Errorf("%s failed: %w", errLabel, err)
	}
	defer cancel()
	defer resp.Body.Close()
	for _, status := range acceptStatuses {
		if resp.StatusCode == status {
			return true, nil
		}
	}
	body, _ := io.ReadAll(resp.Body)
	return true, fmt.Errorf("%s failed (HTTP %d): %s", errLabel, resp.StatusCode, strings.TrimSpace(string(body)))
}
