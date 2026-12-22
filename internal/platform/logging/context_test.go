package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestRequestID(t *testing.T) {
	ctx := context.Background()

	if RequestID(ctx) != uuid.Nil {
		t.Error("expected empty request ID")
	}

	id := uuid.New()

	requestCtx := WithRequestID(ctx, id)

	if RequestID(requestCtx) != id {
		t.Error("unexpected request ID")
	}

	if RequestID(ctx) != uuid.Nil {
		t.Error("original context was modified")
	}
}

func TestContextHandler(t *testing.T) {
	var output bytes.Buffer

	logger, err := New(&output, Options{
		Level:  "debug",
		Format: "json",
	})
	if err != nil {
		t.Fatal(err)
	}

	logger = logger.With(
		"service", "swellfin",
	)

	id := uuid.New()

	ctx := WithRequestID(
		context.Background(),
		id,
	)

	logger.InfoContext(ctx, "test message")

	var result struct {
		RequestID string `json:"request_id"`
		Service   string `json:"service"`
	}

	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	if result.RequestID != id.String() {
		t.Errorf(
			"expected request ID %s, got %s",
			id,
			result.RequestID,
		)
	}

	if result.Service != "swellfin" {
		t.Error("existing logger attribute is missing")
	}
}
