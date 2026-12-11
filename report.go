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
	// Flare keeps no more previous exceptions than this.
	maxPreviousErrors = 5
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
	attributes map[string]any, info errorInfo, message string, pcs []uintptr, panicked bool, opts []ReportOption,
) *occurrence {
	cfg := reportConfig{attributes: attributes}
	for _, opt := range opts {
		opt(&cfg)
	}
	class := info.class
	if cfg.class != "" {
		class = cfg.class
	}

	return &occurrence{
		class:        class,
		message:      truncate(message, maxMessageSize),
		chain:        info.chain,
		previous:     info.previous,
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

func typeName(err error) string {
	return fmt.Sprintf("%T", err)
}

func isGeneric(err error) bool {
	return slices.Contains(genericTypes, typeName(err))
}

// unwrap is errors.Unwrap, but it survives an Unwrap method that panics,
// such as one on a nil pointer.
func unwrap(err error) (wrapped error) {
	defer func() { _ = recover() }()

	return errors.Unwrap(err)
}

// previousError is an error that the reported error wraps. A wrapped Go
// error has no stack trace of its own, so Stacktrace is always empty.
type previousError struct {
	ExceptionClass string  `json:"exceptionClass"`
	Message        string  `json:"message"`
	Stacktrace     []frame `json:"stacktrace"`
}

// errorInfo is what a report takes from an error and the errors it wraps.
type errorInfo struct {
	// class is the first type in the chain that says something about the
	// error, such as "*fs.PathError".
	class string
	// chain is the type of the error and of the errors it wraps.
	chain []string
	// previous holds the errors below the one that names the report, the
	// direct cause first.
	previous []previousError
}

// inspectError walks err with errors.Unwrap. Errors joined with errors.Join
// or several %w verbs are not followed.
func inspectError(err error) errorInfo {
	var links []error
	for ; err != nil && len(links) < maxErrorChain; err = unwrap(err) {
		links = append(links, err)
	}

	info := errorInfo{class: genericClass}
	for _, link := range links {
		info.chain = append(info.chain, typeName(link))
	}

	// Without a typed error, the outermost error names the report.
	named := slices.IndexFunc(links, func(link error) bool { return !isGeneric(link) })
	if named < 0 {
		named = 0
	} else {
		info.class = typeName(links[named])
	}

	for _, link := range links[min(named+1, len(links)):] {
		if len(info.previous) == maxPreviousErrors {
			break
		}
		class := genericClass
		if !isGeneric(link) {
			class = typeName(link)
		}
		info.previous = append(info.previous, previousError{
			ExceptionClass: class,
			// Unlike link.Error(), fmt survives an Error method that panics.
			Message:    truncate(fmt.Sprint(link), maxMessageSize),
			Stacktrace: []frame{},
		})
	}

	return info
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
