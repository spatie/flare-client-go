package flare

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spatie/flare-client-go/internal/scope"
)

const (
	maxMessageSize   = 10_000
	maxAttributeSize = 16_000
	maxErrorChain    = 32
	// Flare rejects larger reports.
	maxReportSize = 500_000
)

// occurrence is what Report captures on the caller's goroutine. The worker
// turns it into a report, so the slow parts stay off the caller's path.
type occurrence struct {
	class        string
	message      string
	chain        []string
	previous     []previousError
	seenAt       time.Time
	trackingUUID string
	pcs          []uintptr
	stack        []byte
	skipped      []string
	panicked     bool
	grouping     Grouping
	attributes   map[string]json.RawMessage
	traceID      string
	spanID       string
	traceSampled bool
}

func newOccurrence(
	attributes map[string]any, class, message string, chain []string, previous []previousError, pcs []uintptr, panicked bool,
	opts []ReportOption,
) *occurrence {
	cfg := reportConfig{attributes: attributes}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.class != "" {
		class = cfg.class
	}

	return &occurrence{
		class:        class,
		message:      truncate(message, maxMessageSize),
		chain:        chain,
		previous:     previous,
		seenAt:       time.Now(),
		trackingUUID: newUUID(),
		pcs:          pcs,
		stack:        cfg.stack,
		skipped:      cfg.skipped,
		panicked:     panicked,
		grouping:     cfg.grouping,
		attributes:   encodeAttributes(cfg.attributes),
	}
}

// report is the JSON body of POST /v1/errors.
type report struct {
	ExceptionClass string          `json:"exceptionClass"`
	Message        string          `json:"message"`
	SeenAtUnixNano int64           `json:"seenAtUnixNano"`
	TrackingUUID   string          `json:"trackingUuid"`
	Handled        bool            `json:"handled"`
	Grouping       Grouping        `json:"overriddenGrouping,omitempty"`
	Attributes     map[string]any  `json:"attributes"`
	Events         []struct{}      `json:"events"`
	Stacktrace     []frame         `json:"stacktrace"`
	Previous       []previousError `json:"previous,omitempty"`
	TraceID        string          `json:"traceId,omitempty"`
	SpanID         string          `json:"spanId,omitempty"`
	TraceSampled   *bool           `json:"traceSampled,omitempty"`
}

func (c *Client) buildReport(o *occurrence) report {
	attributes := maps.Clone(c.resource)
	attributes["flare.entry_point.type"] = "cli"
	attributes["flare.entry_point.value"] = filepath.Base(os.Args[0])
	if len(o.chain) > 1 {
		attributes["context.exception"] = map[string]any{"error_chain": o.chain}
	}
	custom := map[string]json.RawMessage{}
	for key, value := range o.attributes {
		if name, found := strings.CutPrefix(key, contextPrefix); found {
			custom[name] = value
		} else {
			attributes[key] = value
		}
	}
	if len(custom) > 0 {
		attributes[customContext] = custom
	}

	frames := parseStack(o.stack)
	if len(frames) == 0 {
		frames = resolveFrames(o.pcs, o.panicked)
	}
	frames = skipFrames(frames, o.skipped)

	r := report{
		ExceptionClass: o.class,
		Message:        o.message,
		SeenAtUnixNano: o.seenAt.UnixNano(),
		TrackingUUID:   o.trackingUUID,
		Handled:        !o.panicked,
		Grouping:       o.grouping,
		Attributes:     attributes,
		Events:         []struct{}{},
		Stacktrace:     c.stacktrace(frames),
		Previous:       o.previous,
	}
	if o.traceID != "" {
		r.TraceID, r.SpanID, r.TraceSampled = o.traceID, o.spanID, &o.traceSampled
	}

	return r
}

// ContextWithAttributes returns a context that carries attributes, such as
// "user.id". Every error reported with that context gets them. Use it for
// the names Flare knows, and [AttachContext] for your own data.
func ContextWithAttributes(ctx context.Context, attributes map[string]any) context.Context {
	attributes = maps.Clone(attributes)

	return scope.With(ctx, func() map[string]any { return attributes })
}

// AttachContext returns a context that carries a group of custom data.
// Every error reported with that context gets it. See [WithContext].
func AttachContext(ctx context.Context, name string, values map[string]any) context.Context {
	return ContextWithAttributes(ctx, map[string]any{contextPrefix + name: maps.Clone(values)})
}

// encodeAttributes turns the values into JSON on the caller's goroutine,
// so the caller can change them after Report returns.
func encodeAttributes(attributes map[string]any) map[string]json.RawMessage {
	encoded := make(map[string]json.RawMessage, len(attributes))
	for key, value := range attributes {
		encoded[key] = encodeAttribute(value)
	}

	return encoded
}

// encodeAttribute never fails: a value that JSON cannot hold is sent as
// text, and a value that is too large is cut.
func encodeAttribute(value any) (raw json.RawMessage) {
	defer func() {
		if recover() != nil {
			raw = encodeString(fmt.Sprintf("%T", value))
		}
	}()

	raw, err := json.Marshal(value)
	if err != nil {
		raw = encodeString(truncate(fmt.Sprint(value), maxAttributeSize))
	}
	if len(raw) > maxAttributeSize {
		text, isText := value.(string)
		if !isText {
			text = string(raw)
		}
		raw = encodeString(truncate(text, maxAttributeSize))
	}

	return raw
}

func encodeString(s string) json.RawMessage {
	raw, _ := json.Marshal(s)

	return raw
}

// truncate cuts s to at most size bytes, without splitting a character.
func truncate(s string, size int) string {
	if len(s) <= size {
		return s
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}

	return s[:size] + "…"
}

// genericClass is the class of an error whose type says nothing about it.
const genericClass = "error"

// genericTypes are what errors.New, fmt.Errorf and errors.Join return.
var genericTypes = []string{"*errors.errorString", "*fmt.wrapError", "*fmt.wrapErrors", "*errors.joinError"}

// errorClass returns the first type in the chain of err that says
// something about the error, such as "*fs.PathError".
func errorClass(err error) string {
	for range maxErrorChain {
		if err == nil {
			break
		}
		if class := fmt.Sprintf("%T", err); !slices.Contains(genericTypes, class) {
			return class
		}
		err = errors.Unwrap(err)
	}

	return genericClass
}

// errorChain returns the type of err and of the errors it wraps.
func errorChain(err error) []string {
	var chain []string
	for ; err != nil && len(chain) < maxErrorChain; err = errors.Unwrap(err) {
		chain = append(chain, fmt.Sprintf("%T", err))
	}

	return chain
}

// previousError is an error that the reported error wraps. A wrapped Go
// error has no stack trace of its own, so Stacktrace is always empty.
type previousError struct {
	ExceptionClass string  `json:"exceptionClass"`
	Message        string  `json:"message"`
	Stacktrace     []frame `json:"stacktrace"`
}

// previousErrors returns the errors below the one that names the report,
// the direct cause first. A fmt.Errorf layer is left out, because its text
// is already in the message of the error above it. Errors joined with
// errors.Join or several %w verbs are not followed.
func previousErrors(err error) []previousError {
	var links []error
	for ; err != nil && len(links) < maxErrorChain; err = errors.Unwrap(err) {
		links = append(links, err)
	}

	named := max(0, slices.IndexFunc(links, func(link error) bool {
		return !slices.Contains(genericTypes, fmt.Sprintf("%T", link))
	}))

	var previous []previousError
	for _, link := range links[named+1:] {
		class := fmt.Sprintf("%T", link)
		if class == "*fmt.wrapError" {
			continue
		}
		if slices.Contains(genericTypes, class) {
			class = genericClass
		}
		previous = append(previous, previousError{
			ExceptionClass: class,
			Message:        truncate(link.Error(), maxMessageSize),
			Stacktrace:     []frame{},
		})
	}

	return previous
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
