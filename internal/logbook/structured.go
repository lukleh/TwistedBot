package logbook

import (
	"context"
	"log/slog"
	"strings"
)

// Structured is the same log for code that does not know this package.
func (l Log) Structured() *slog.Logger { return slog.New(&handler{log: l}) }

type handler struct {
	log   Log
	attrs []slog.Attr
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelInfo }

func (h *handler) Handle(_ context.Context, record slog.Record) error {
	var text strings.Builder
	text.WriteString(record.Message)
	add := func(a slog.Attr) bool {
		text.WriteString(", " + a.Key + ": " + a.Value.String())
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	record.Attrs(add)
	h.log.Msg("%s", text.String())
	return nil
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{h.log, append(h.attrs[:len(h.attrs):len(h.attrs)], attrs...)}
}

func (h *handler) WithGroup(string) slog.Handler { return h }
