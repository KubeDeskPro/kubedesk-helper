package logging

import (
	"context"
	"log/slog"
	"strings"
)

// Values that never go to the log: the log file sits in Homebrew's var/log, and a kubeconfig
// holds credentials.
var secretKeys = []string{"kubeconfig", "env", "token", "password", "secret", "credential"}

// Values logged only at debug level: commands and their output can carry secrets too
// (kubectl create secret --from-literal=..., a curl with a header). LOG_LEVEL=debug shows them.
var commandKeys = []string{"command", "args", "original", "modified", "stdout", "stderr", "output", "input"}

const (
	redacted = "[redacted]"
	hidden   = "[hidden: LOG_LEVEL=debug logs it]"
)

// RedactingHandler hides secret values in every record, and command text in records above
// debug level, before passing them on.
type RedactingHandler struct {
	next slog.Handler
}

func NewRedactingHandler(next slog.Handler) *RedactingHandler {
	return &RedactingHandler{next: next}
}

func (h *RedactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *RedactingHandler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(redact(a, r.Level))
		return true
	})
	return h.next.Handle(ctx, clean)
}

// Attributes added with Logger.With have no level; treat them as above debug.
func (h *RedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = redact(a, slog.LevelInfo)
	}
	return &RedactingHandler{next: h.next.WithAttrs(clean)}
}

func (h *RedactingHandler) WithGroup(name string) slog.Handler {
	return &RedactingHandler{next: h.next.WithGroup(name)}
}

func redact(a slog.Attr, level slog.Level) slog.Attr {
	value := a.Value.Resolve()
	if value.Kind() == slog.KindGroup {
		group := value.Group()
		clean := make([]any, len(group))
		for i, member := range group {
			clean[i] = redact(member, level)
		}
		return slog.Group(a.Key, clean...)
	}
	key := strings.ToLower(a.Key)
	if matches(key, secretKeys) {
		return slog.String(a.Key, redacted)
	}
	if level > slog.LevelDebug && matches(key, commandKeys) {
		return slog.String(a.Key, hidden)
	}
	return slog.Attr{Key: a.Key, Value: value}
}

// matches is true when the key is one of the words or ends with one: keys are camelCase, so
// "authToken" and "customKubeconfig" match too.
func matches(key string, words []string) bool {
	for _, word := range words {
		if key == word || strings.HasSuffix(key, word) || strings.HasPrefix(key, word+"_") {
			return true
		}
	}
	return false
}
