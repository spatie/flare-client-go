package flare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// logExporter sends log records to Flare as OTLP JSON. OpenTelemetry's own
// OTLP log exporter only sends protobuf, which Flare does not accept.
type logExporter struct {
	client *Client
}

func (e logExporter) Export(ctx context.Context, records []sdklog.Record) error {
	if len(records) == 0 {
		return nil
	}

	body, err := json.Marshal(newLogsPayload(records))
	if err != nil {
		e.client.cfg.onError(fmt.Errorf("flare: encoding logs: %w", err))

		return nil
	}
	if err := e.client.post(ctx, "/v1/logs", body); err != nil {
		e.client.cfg.onError(err)
	}

	return nil
}

func (logExporter) Shutdown(context.Context) error { return nil }

func (logExporter) ForceFlush(context.Context) error { return nil }

// The types below follow the OTLP JSON encoding of a logs export request.

type logsPayload struct {
	ResourceLogs []resourceLogs `json:"resourceLogs"`
}

type resourceLogs struct {
	Resource  otlpResource `json:"resource"`
	ScopeLogs []*scopeLogs `json:"scopeLogs"`
}

type otlpResource struct {
	Attributes []keyValue `json:"attributes"`
}

type scopeLogs struct {
	Scope      otlpScope   `json:"scope"`
	LogRecords []logRecord `json:"logRecords"`
}

type otlpScope struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type logRecord struct {
	TimeUnixNano           string     `json:"timeUnixNano,omitempty"`
	ObservedTimeUnixNano   string     `json:"observedTimeUnixNano,omitempty"`
	SeverityNumber         int        `json:"severityNumber,omitempty"`
	SeverityText           string     `json:"severityText,omitempty"`
	Body                   anyValue   `json:"body"`
	Attributes             []keyValue `json:"attributes,omitempty"`
	DroppedAttributesCount int        `json:"droppedAttributesCount,omitempty"`
	Flags                  uint32     `json:"flags,omitempty"`
	TraceID                string     `json:"traceId,omitempty"`
	SpanID                 string     `json:"spanId,omitempty"`
	EventName              string     `json:"eventName,omitempty"`
}

type keyValue struct {
	Key   string   `json:"key"`
	Value anyValue `json:"value"`
}

// anyValue holds exactly one field. OTLP JSON writes 64-bit integers as
// decimal strings and bytes as base64.
type anyValue struct {
	StringValue *string     `json:"stringValue,omitempty"`
	BoolValue   *bool       `json:"boolValue,omitempty"`
	IntValue    *string     `json:"intValue,omitempty"`
	DoubleValue *float64    `json:"doubleValue,omitempty"`
	BytesValue  *string     `json:"bytesValue,omitempty"`
	ArrayValue  *arrayValue `json:"arrayValue,omitempty"`
	KvlistValue *kvlist     `json:"kvlistValue,omitempty"`
}

type arrayValue struct {
	Values []anyValue `json:"values"`
}

type kvlist struct {
	Values []keyValue `json:"values"`
}

// newLogsPayload groups the records by instrumentation scope. All records
// come from one logger provider, so they share one resource.
func newLogsPayload(records []sdklog.Record) logsPayload {
	var scopes []*scopeLogs
	byScope := map[instrumentation.Scope]*scopeLogs{}

	for i := range records {
		r := &records[i]

		scope := r.InstrumentationScope()
		group, ok := byScope[scope]
		if !ok {
			group = &scopeLogs{Scope: otlpScope{Name: scope.Name, Version: scope.Version}}
			byScope[scope] = group
			scopes = append(scopes, group)
		}
		group.LogRecords = append(group.LogRecords, newLogRecord(r))
	}

	return logsPayload{ResourceLogs: []resourceLogs{{
		Resource:  otlpResource{Attributes: toKeyValues(records[0].Resource().Attributes())},
		ScopeLogs: scopes,
	}}}
}

func newLogRecord(r *sdklog.Record) logRecord {
	record := logRecord{
		SeverityNumber:         int(r.Severity()),
		SeverityText:           r.SeverityText(),
		Body:                   toAnyValue(r.Body()),
		Attributes:             make([]keyValue, 0, r.AttributesLen()),
		DroppedAttributesCount: r.DroppedAttributes(),
		Flags:                  uint32(r.TraceFlags()),
		EventName:              r.EventName(),
	}
	if t := r.Timestamp(); !t.IsZero() {
		record.TimeUnixNano = strconv.FormatInt(t.UnixNano(), 10)
	}
	if t := r.ObservedTimestamp(); !t.IsZero() {
		record.ObservedTimeUnixNano = strconv.FormatInt(t.UnixNano(), 10)
	}
	if id := r.TraceID(); id.IsValid() {
		record.TraceID = id.String()
	}
	if id := r.SpanID(); id.IsValid() {
		record.SpanID = id.String()
	}
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		record.Attributes = append(record.Attributes, toKeyValue(kv))

		return true
	})

	return record
}

func toKeyValues(attrs []attribute.KeyValue) []keyValue {
	out := make([]keyValue, len(attrs))
	for i, kv := range attrs {
		out[i] = toKeyValue(kv)
	}

	return out
}

func toKeyValue(kv attribute.KeyValue) keyValue {
	return keyValue{Key: string(kv.Key), Value: toAnyValue(kv.Value)}
}

func toAnyValue(v attribute.Value) anyValue {
	switch v.Type() {
	case attribute.BOOL:
		b := v.AsBool()

		return anyValue{BoolValue: &b}
	case attribute.INT64:
		s := strconv.FormatInt(v.AsInt64(), 10)

		return anyValue{IntValue: &s}
	case attribute.FLOAT64:
		f := v.AsFloat64()
		// JSON has no NaN or infinity.
		if math.IsNaN(f) || math.IsInf(f, 0) {
			s := strconv.FormatFloat(f, 'g', -1, 64)

			return anyValue{StringValue: &s}
		}

		return anyValue{DoubleValue: &f}
	case attribute.STRING:
		s := v.AsString()

		return anyValue{StringValue: &s}
	case attribute.BYTESLICE:
		s := base64.StdEncoding.EncodeToString(v.AsByteSlice())

		return anyValue{BytesValue: &s}
	case attribute.BOOLSLICE:
		return toArray(v.AsBoolSlice(), attribute.BoolValue)
	case attribute.INT64SLICE:
		return toArray(v.AsInt64Slice(), attribute.Int64Value)
	case attribute.FLOAT64SLICE:
		return toArray(v.AsFloat64Slice(), attribute.Float64Value)
	case attribute.STRINGSLICE:
		return toArray(v.AsStringSlice(), attribute.StringValue)
	case attribute.SLICE:
		return toArray(v.AsSlice(), func(item attribute.Value) attribute.Value { return item })
	case attribute.MAP:
		return anyValue{KvlistValue: &kvlist{Values: toKeyValues(v.AsMap())}}
	default:
		return anyValue{}
	}
}

func toArray[T any](items []T, toValue func(T) attribute.Value) anyValue {
	values := make([]anyValue, len(items))
	for i, item := range items {
		values[i] = toAnyValue(toValue(item))
	}

	return anyValue{ArrayValue: &arrayValue{Values: values}}
}
