package flare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func (c *Client) send(ctx context.Context, r report) error {
	body, err := json.Marshal(r)
	if err == nil && len(body) > maxReportSize {
		for i := range r.Stacktrace {
			r.Stacktrace[i].CodeSnippet = nil
		}
		body, err = json.Marshal(r)
	}
	if err != nil {
		return fmt.Errorf("flare: encoding report: %w", err)
	}
	if len(body) > maxReportSize {
		return fmt.Errorf("flare: report of %d bytes is too large to send", len(body))
	}

	return c.post(ctx, "/v1/errors", body)
}

// post sends a JSON body to the Flare ingestion API.
func (c *Client) post(ctx context.Context, path string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	url := strings.TrimRight(c.cfg.endpoint, "/") + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("flare: creating request: %w", err)
	}
	req.Header.Set("x-api-token", c.cfg.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", sdkName+"/"+Version)

	res, err := c.cfg.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("flare: sending to %s: %w", path, err)
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 512))

		return &HTTPError{Path: path, StatusCode: res.StatusCode, Body: string(bytes.TrimSpace(detail))}
	}
	_, _ = io.Copy(io.Discard, res.Body)

	return nil
}
