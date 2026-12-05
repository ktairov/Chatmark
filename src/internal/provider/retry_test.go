package provider

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryPolicyHonorsBudgetDelayAndCancellation(t *testing.T) {
	policy := retryPolicy{maxRetries: 2, maxDelay: time.Second}
	if allowed, err := policy.wait(context.Background(), "0", 2); allowed || err != nil {
		t.Fatalf("Retry budget ignored: %t %v", allowed, err)
	}
	if allowed, err := policy.wait(context.Background(), "2", 0); allowed || err != nil {
		t.Fatalf("Delay limit ignored: %t %v", allowed, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if allowed, err := policy.wait(ctx, "1", 0); !allowed || !errors.Is(err, context.Canceled) {
		t.Fatalf("Cancellation ignored: %t %v", allowed, err)
	}
	for _, status := range []int{429, 502, 503, 504, 529} {
		if !transientStatus(status) {
			t.Fatalf("Transient status %d rejected", status)
		}
	}
	for _, status := range []int{400, 401, 403, 404, 500} {
		if transientStatus(status) {
			t.Fatalf("Status %d gained automatic retries", status)
		}
	}
}
