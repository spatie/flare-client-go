// Package flare sends errors, logs, and traces to Flare (https://flareapp.io).
//
// Errors go to Flare's own ingestion API. Logs and traces use OpenTelemetry
// and are exported as OTLP JSON.
package flare

// Version is the version of this client, sent as telemetry.sdk.version.
const Version = "0.1.0"

// sdkName is sent as telemetry.sdk.name.
const sdkName = "spatie/flare-client-go"
