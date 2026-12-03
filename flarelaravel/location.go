package flarelaravel

import (
	"context"
	"log/slog"
	"sync"
)

const maxLocations = 256

// locations remembers where Laravel says an error happened. Laravel logs
// that place just before it calls the report hook, but does not pass it to
// the hook. So this log handler keeps it, by the message of the error.
type locations struct {
	mu        sync.Mutex
	byMessage map[string]string
}

var _ slog.Handler = (*locations)(nil)

func (l *locations) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelError
}

func (l *locations) Handle(_ context.Context, record slog.Record) error {
	// Laravel's error line has the type of the error, and its location
	// when it knows one.
	var location string
	var isErrorLine bool
	record.Attrs(func(attr slog.Attr) bool {
		switch attr.Key {
		case "location":
			location = attr.Value.String()
		case "type":
			isErrorLine = true
		}

		return true
	})
	if !isErrorLine {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.byMessage == nil || len(l.byMessage) >= maxLocations {
		l.byMessage = map[string]string{}
	}
	// An empty location replaces an older one for the same message.
	l.byMessage[record.Message] = location

	return nil
}

func (l *locations) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *locations) WithGroup(string) slog.Handler { return l }

// take returns the location Laravel logged for the error with this
// message, such as "/app/routes/web.go:12", or "".
func (l *locations) take(message string) string {
	l.mu.Lock()
	defer l.mu.Unlock()

	location := l.byMessage[message]
	delete(l.byMessage, message)

	return location
}
