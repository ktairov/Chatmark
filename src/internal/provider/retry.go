package provider

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// HTTP retries resend an unaccepted request; stream retries may continue a
// partial answer. Their budgets stay independent even though timing is shared.
type retryPolicy struct {
	maxRetries int
	maxDelay   time.Duration
}

var httpRetryPolicy = retryPolicy{maxRetries: 2, maxDelay: 10 * time.Second}
var streamRetryPolicy = retryPolicy{maxRetries: 2}

func (p retryPolicy) wait(ctx context.Context, retryAfter string, attempt int) (bool, error) {
	if attempt >= p.maxRetries {
		return false, nil
	}
	delay := retryDelay(retryAfter, time.Now(), attempt)
	if p.maxDelay > 0 && delay > p.maxDelay {
		return false, nil
	}
	return true, waitForRetry(ctx, delay)
}

func retryDelay(value string, now time.Time, attempt int) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return time.Duration(attempt+1) * 300 * time.Millisecond
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
