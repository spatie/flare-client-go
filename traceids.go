package flare

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
)

var otlpIDPattern = regexp.MustCompile(`"(traceId|spanId|parentSpanId)":\s*"[0-9A-Fa-f]+"`)

// lowercaseIDs rewrites the trace and span IDs in an OTLP JSON request to
// lowercase hex. OpenTelemetry's exporter writes them in uppercase, which
// the OTLP spec allows but Flare does not accept.
type lowercaseIDs struct {
	next http.RoundTripper
}

func (t lowercaseIDs) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body == nil {
		return t.next.RoundTrip(req)
	}

	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}

	body = otlpIDPattern.ReplaceAllFunc(body, func(match []byte) []byte {
		colon := bytes.IndexByte(match, ':')

		return append(match[:colon:colon], bytes.ToLower(match[colon:])...)
	})

	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }

	return t.next.RoundTrip(req)
}
