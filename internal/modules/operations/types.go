package operations

import "time"

type Kind string

const (
	KindNoop Kind = "noop"
)

type Status string

const (
	StatusQueued          Status = "queued"
	StatusRunning         Status = "running"
	StatusRetrying        Status = "retrying"
	StatusCancelRequested Status = "cancel_requested"
	StatusSucceeded       Status = "succeeded"
	StatusFailed          Status = "failed"
	StatusCanceled        Status = "canceled"
)

func (s Status) IsTerminal() bool {
	switch s {
	case StatusSucceeded,
		StatusFailed,
		StatusCanceled:
		return true

	default:
		return false
	}
}

type Summary struct {
	ID                string     `json:"id"`
	WorkspaceID       string     `json:"workspaceId"`
	RequestedBy       *string    `json:"requestedBy"`
	Kind              Kind       `json:"kind"`
	Status            Status     `json:"status"`
	AttemptCount      int        `json:"attemptCount"`
	MaxAttempts       int        `json:"maxAttempts"`
	TimeoutSeconds    int        `json:"timeoutSeconds"`
	ErrorCode         string     `json:"errorCode"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	StartedAt         *time.Time `json:"startedAt"`
	FinishedAt        *time.Time `json:"finishedAt"`
	CancelRequestedAt *time.Time `json:"cancelRequestedAt"`
}

type CreateInput struct {
	Kind           Kind
	IdempotencyKey string `json:"-"`
}

type CreateResult struct {
	Operation Summary
	Created   bool
}

type CancellationResult struct {
	Operation Summary
	Changed   bool
}
