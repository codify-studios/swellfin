package operations

import "errors"

var (
	ErrInvalidInput            = errors.New("invalid operation input")
	ErrNotFound                = errors.New("operation not found")
	ErrConflict                = errors.New("operation conflict")
	ErrQueueUnavailable        = errors.New("operation queue unavailable")
	ErrStaleExecution          = errors.New("stale operation execution")
	ErrOperationFailed         = errors.New("operation failed")
	ErrorCodeWorkerInterrupted = "worker_interrupted"
)

const (
	ErrorCodeExecutionFailed   = "execution_failed"
	ErrorCodeTimeout           = "timeout"
	ErrorCodeAttemptsExhausted = "attempts_exhausted"
	ErrorCodeJobMissing        = "job_missing"
	ErrorCodeUnsupportedKind   = "unsupported_kind"
)
