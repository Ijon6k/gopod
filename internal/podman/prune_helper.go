package podman

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// pruneLibpodResource performs the shared libpod POST prune call. It returns
// handled=false for CLI-only clients so callers can run the podman CLI fallback.
func (c *Client) pruneLibpodResource(ctx context.Context, endpoint, errLabel string) (bool, error) {
	if c.httpClient == nil {
		return false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return true, err
	}
	resp, cancel, err := c.do(ctx, pruneTimeout, req)
	if err != nil {
		return true, fmt.Errorf("%s failed: %w", errLabel, err)
	}
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
		return true, nil
	}
	body, _ := io.ReadAll(resp.Body)
	return true, fmt.Errorf("%s failed (HTTP %d): %s", errLabel, resp.StatusCode, strings.TrimSpace(string(body)))
}
