package flare

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLowercaseIDs(t *testing.T) {
	t.Parallel()

	var got string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
	}))
	t.Cleanup(server.Close)

	sent := `{"traceId":"3E97D8C9831CEDA7EBB55C72239AAFC9","spanId": "ABCDEF0123456789",` +
		`"parentSpanId":"00F067AA0BA902B7","name":"GET /ABC","attributes":[{"key":"traceId","value":{"stringValue":"ABC"}}]}`
	want := `{"traceId":"3e97d8c9831ceda7ebb55c72239aafc9","spanId": "abcdef0123456789",` +
		`"parentSpanId":"00f067aa0ba902b7","name":"GET /ABC","attributes":[{"key":"traceId","value":{"stringValue":"ABC"}}]}`

	client := &http.Client{Transport: lowercaseIDs{http.DefaultTransport}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, strings.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()

	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
