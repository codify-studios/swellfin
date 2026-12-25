package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/centrifugal/centrifuge"
)

const maxRPCRequestBytes = 8 * 1024

func decodeRequest[T any](data []byte) (T, error) {
	return decodeRequestWithLimit[T](
		data,
		maxRPCRequestBytes,
	)
}

func decodeRequestWithLimit[T any](
	data []byte,
	limit int,
) (T, error) {
	var zero T

	if len(data) == 0 ||
		len(data) > limit ||
		!utf8.Valid(data) {
		return zero, centrifuge.ErrorBadRequest
	}

	decoder := json.NewDecoder(
		bytes.NewReader(data),
	)

	decoder.DisallowUnknownFields()

	var input *T

	if err := decoder.Decode(&input); err != nil {
		return zero, centrifuge.ErrorBadRequest
	}

	if input == nil {
		return zero, centrifuge.ErrorBadRequest
	}

	var extra any

	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return zero, centrifuge.ErrorBadRequest
	}

	return *input, nil
}
