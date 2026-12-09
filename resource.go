package flare

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

// resourceAttributes describes the application and where it runs. Every
// report carries these.
func resourceAttributes(cfg config) map[string]any {
	attrs := map[string]any{
		"service.name":            cfg.serviceName,
		"telemetry.sdk.language":  "go",
		"telemetry.sdk.name":      sdkName,
		"telemetry.sdk.version":   Version,
		"flare.language.name":     "go",
		"flare.language.version":  strings.TrimPrefix(runtime.Version(), "go"),
		"process.runtime.name":    "go",
		"process.runtime.version": runtime.Version(),
		"process.pid":             os.Getpid(),
		"os.type":                 runtime.GOOS,
		"host.arch":               runtime.GOARCH,
	}
	if cfg.serviceVersion != "" {
		attrs["service.version"] = cfg.serviceVersion
	}
	if cfg.stage != "" {
		attrs["service.stage"] = cfg.stage
	}
	if cfg.framework != "" {
		attrs["flare.framework.name"] = cfg.framework
		attrs["flare.framework.version"] = cfg.frameworkVer
	}
	if host, err := os.Hostname(); err == nil {
		attrs["host.name"] = host
	}

	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				attrs["git.hash"] = setting.Value
			case "vcs.modified":
				attrs["git.is_dirty"] = setting.Value == "true"
			}
		}
	}

	return attrs
}
