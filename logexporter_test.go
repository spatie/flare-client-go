package flare

import (
	"encoding/json"
	"math"
	"testing"

	"go.opentelemetry.io/otel/attribute"
)

func TestToAnyValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value attribute.Value
		want  string
	}{
		{"string", attribute.StringValue("a"), `{"stringValue":"a"}`},
		{"empty string", attribute.StringValue(""), `{"stringValue":""}`},
		{"bool", attribute.BoolValue(false), `{"boolValue":false}`},
		{"int", attribute.Int64Value(42), `{"intValue":"42"}`},
		{"float", attribute.Float64Value(1.5), `{"doubleValue":1.5}`},
		{"not a number", attribute.Float64Value(math.NaN()), `{"stringValue":"NaN"}`},
		{"bytes", attribute.ByteSliceValue([]byte("hi")), `{"bytesValue":"aGk="}`},
		{
			"string slice", attribute.StringSliceValue([]string{"a", "b"}),
			`{"arrayValue":{"values":[{"stringValue":"a"},{"stringValue":"b"}]}}`,
		},
		{
			"int slice", attribute.Int64SliceValue([]int64{1}),
			`{"arrayValue":{"values":[{"intValue":"1"}]}}`,
		},
		{
			"mixed slice", attribute.SliceValue(attribute.StringValue("a"), attribute.BoolValue(true)),
			`{"arrayValue":{"values":[{"stringValue":"a"},{"boolValue":true}]}}`,
		},
		{
			"map", attribute.MapValue(attribute.Int("id", 7)),
			`{"kvlistValue":{"values":[{"key":"id","value":{"intValue":"7"}}]}}`,
		},
		{"empty", attribute.Value{}, `{}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := json.Marshal(toAnyValue(tt.value))
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
