// Package logs keeps secrets out of what the API logs.
package logs

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// NewHandler writes JSON records to w with secrets redacted.
func NewHandler(w io.Writer) slog.Handler {
	return slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: replaceAttr})
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	var values []string
	switch a.Value.Kind() {
	case slog.KindString:
		values = []string{a.Value.String()}
	case slog.KindAny:
		// What is written as JSON and what is printed can differ, and either
		// one can show that there's a secret.
		values = []string{written(a.Value.Any()), fmt.Sprintf("%+v", a.Value.Any())}
	default:
		return a
	}
	key := strings.Join(append(groups[:len(groups):len(groups)], a.Key), ".")
	for _, value := range values {
		if clean := redactAttr(key, value); clean != value {
			return slog.String(a.Key, clean)
		}
	}
	return a
}

// written is v as the JSON handler writes it, or "" if it can't.
func written(v any) string {
	_, marshals := v.(json.Marshaler)
	if err, ok := v.(error); ok && !marshals {
		return err.Error()
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}
