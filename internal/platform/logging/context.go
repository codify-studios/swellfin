package logging

import (
	"context"

	"github.com/google/uuid"
)

type requestIDKey struct{}

func WithRequestID(
	ctx context.Context,
	requestID uuid.UUID,
) context.Context {
	return context.WithValue(
		ctx,
		requestIDKey{},
		requestID,
	)
}

func RequestID(ctx context.Context) uuid.UUID {
	requestID, _ := ctx.Value(requestIDKey{}).(uuid.UUID)

	return requestID
}
