package logging

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(
	ctx context.Context,
	record slog.Record,
) error {
	if id := RequestID(ctx); id != uuid.Nil {
		record = record.Clone()

		record.AddAttrs(
			slog.String("request_id", id.String()),
		)
	}

	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(
	attrs []slog.Attr,
) slog.Handler {
	return contextHandler{
		Handler: h.Handler.WithAttrs(attrs),
	}
}

func (h contextHandler) WithGroup(
	name string,
) slog.Handler {
	return contextHandler{
		Handler: h.Handler.WithGroup(name),
	}
}
