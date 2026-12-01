// Package logging provides the structured JSON logger used by every backend component.
//
// Each event is exactly one JSON line with the keys "timestamp" (ISO 8601, UTC), "severity",
// "message", "event" (the event type) and, when the context carries one, "request_id".
// Callers must never pass secrets, tokens, PII or request bodies as attributes (security.md).
package logging

import (
	"context"
	"io"
	"log/slog"
)

const (
	keyTimestamp = "timestamp"
	keySeverity  = "severity"
	keyMessage   = "message"
	keyEvent     = "event"
	keyRequestID = "request_id"
)

// requestIDKey is the private context key under which the correlation ID is stored.
type requestIDKey struct{}

// Logger writes structured events. Create one with New; the zero value is not usable.
type Logger struct {
	inner *slog.Logger
}

// New returns a Logger that writes one JSON object per event to w and drops events below level.
func New(w io.Writer, level slog.Level) *Logger {
	options := &slog.HandlerOptions{Level: level, ReplaceAttr: renameBuiltinKeys}
	return &Logger{inner: slog.New(slog.NewJSONHandler(w, options))}
}

// renameBuiltinKeys maps slog's default keys to the names the logging rules require and
// normalises the timestamp to UTC.
func renameBuiltinKeys(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return attr
	}
	switch attr.Key {
	case slog.TimeKey:
		attr.Key = keyTimestamp
		attr.Value = slog.TimeValue(attr.Value.Time().UTC())
	case slog.LevelKey:
		attr.Key = keySeverity
	case slog.MessageKey:
		attr.Key = keyMessage
	}
	return attr
}

// ContextWithRequestID returns a copy of ctx that carries the correlation ID of the request.
func ContextWithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

// RequestIDFromContext returns the correlation ID stored in ctx, or "" when there is none.
func RequestIDFromContext(ctx context.Context) string {
	requestID, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}
	return requestID
}

// Debug logs a diagnostic event of the given event type.
func (l *Logger) Debug(ctx context.Context, event, message string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelDebug, event, message, attrs)
}

// Info logs a normal operational event of the given event type.
func (l *Logger) Info(ctx context.Context, event, message string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelInfo, event, message, attrs)
}

// Warn logs an event that needs attention but did not fail the operation.
func (l *Logger) Warn(ctx context.Context, event, message string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelWarn, event, message, attrs)
}

// Error logs a failed operation of the given event type.
func (l *Logger) Error(ctx context.Context, event, message string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelError, event, message, attrs)
}

// log attaches the event type and the request's correlation ID before emitting the record.
func (l *Logger) log(ctx context.Context, level slog.Level, event, message string, attrs []slog.Attr) {
	all := make([]slog.Attr, 0, len(attrs)+2)
	all = append(all, slog.String(keyEvent, event))
	if requestID := RequestIDFromContext(ctx); requestID != "" {
		all = append(all, slog.String(keyRequestID, requestID))
	}
	all = append(all, attrs...)
	l.inner.LogAttrs(ctx, level, message, all...)
}
