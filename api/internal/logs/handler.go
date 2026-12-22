// Package logs keeps secrets out of what the API logs.
package logs

import (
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
	var value string
	switch a.Value.Kind() {
	case slog.KindString:
		value = a.Value.String()
	case slog.KindAny:
		value = fmt.Sprintf("%+v", a.Value.Any())
	default:
		return a
	}
	key := strings.Join(append(groups[:len(groups):len(groups)], a.Key), ".")
	if clean := redactAttr(key, value); clean != value {
		return slog.String(a.Key, clean)
	}
	return a
}
