package database

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type testSQLStateError struct {
	code string
}

func (e testSQLStateError) Error() string {
	return "database error: " + e.code
}

func (e testSQLStateError) SQLState() string {
	return e.code
}

func TestIsConstraintError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name: "nil_error",
		},
		{
			name: "restrict_violation",
			err: testSQLStateError{
				code: "23001",
			},
			expected: true,
		},
		{
			name: "foreign_key_violation",
			err: testSQLStateError{
				code: "23503",
			},
			expected: true,
		},
		{
			name: "unique_violation",
			err: testSQLStateError{
				code: "23505",
			},
			expected: true,
		},
		{
			name: "wrapped_constraint_error",
			err: fmt.Errorf(
				"delete resource: %w",
				testSQLStateError{code: "23001"},
			),
			expected: true,
		},
		{
			name: "deadlock",
			err: testSQLStateError{
				code: "40P01",
			},
		},
		{
			name: "context_deadline",
			err:  context.DeadlineExceeded,
		},
		{
			name: "unrelated_error",
			err:  errors.New("connection failed"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := IsConstraintError(test.err)

			if result != test.expected {
				t.Fatalf(
					"expected %v, got %v",
					test.expected,
					result,
				)
			}
		})
	}
}
