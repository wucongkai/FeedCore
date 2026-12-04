package infrainteraction

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestIsRetryableTxError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain error", errors.New("boom"), false},
		{"deadlock", &mysql.MySQLError{Number: 1213, Message: "Deadlock found"}, true},
		{"lock wait timeout", &mysql.MySQLError{Number: 1205, Message: "Lock wait timeout exceeded"}, true},
		{"wrapped deadlock", fmt.Errorf("tx: %w", &mysql.MySQLError{Number: 1213}), true},
		{"duplicate key", &mysql.MySQLError{Number: 1062}, false},
		{"action row missing", errActionRowMissing, false},
	}
	for _, c := range cases {
		if got := isRetryableTxError(c.err); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWithTxRetryRetriesDeadlockUntilSuccess(t *testing.T) {
	calls := 0
	err := withTxRetry(context.Background(), 3, func() error {
		calls++
		if calls < 3 {
			return &mysql.MySQLError{Number: 1213}
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("got err=%v calls=%d, want nil after 3 calls", err, calls)
	}
}

func TestWithTxRetryGivesUpAfterMaxAttempts(t *testing.T) {
	calls := 0
	err := withTxRetry(context.Background(), 3, func() error {
		calls++
		return &mysql.MySQLError{Number: 1205}
	})
	if !isRetryableTxError(err) || calls != 3 {
		t.Fatalf("got err=%v calls=%d, want lock wait timeout after 3 calls", err, calls)
	}
}

func TestWithTxRetryDoesNotRetryOtherErrors(t *testing.T) {
	calls := 0
	want := errors.New("video not found")
	err := withTxRetry(context.Background(), 3, func() error {
		calls++
		return want
	})
	if !errors.Is(err, want) || calls != 1 {
		t.Fatalf("got err=%v calls=%d, want original error after 1 call", err, calls)
	}
}

func TestWithTxRetryStopsWhenContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	start := time.Now()
	err := withTxRetry(ctx, 5, func() error {
		calls++
		return &mysql.MySQLError{Number: 1213}
	})
	if !isRetryableTxError(err) || calls != 1 {
		t.Fatalf("got err=%v calls=%d, want deadlock after 1 call", err, calls)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatalf("canceled context should not wait for backoff")
	}
}

func TestWithTxRetryTreatsNonPositiveAttemptsAsOne(t *testing.T) {
	calls := 0
	_ = withTxRetry(context.Background(), 0, func() error {
		calls++
		return &mysql.MySQLError{Number: 1213}
	})
	if calls != 1 {
		t.Fatalf("got calls=%d, want 1", calls)
	}
}
