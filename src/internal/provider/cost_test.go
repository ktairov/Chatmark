package provider

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestOpenRouterCostAcrossToolRounds(t *testing.T) {
	for _, tc := range []struct {
		name, kind, finalFrame string
		failed                 bool
		want                   *float64
	}{
		{name: "complete", kind: "openrouter", finalFrame: `{"usage":{"cost":0.002}}`, want: new(0.003)},
		{name: "missing", kind: "openrouter"},
		{name: "failed", kind: "openrouter", failed: true, want: new(0.001)},
		{name: "invalid", kind: "openrouter", finalFrame: `{"usage":{"cost":"0.002"}}`},
		{name: "unrelated provider", kind: "openai", finalFrame: `{"usage":{"cost":0.002}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var round atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				send := func(event string) { fmt.Fprintf(w, "data: %s\n\n", event) }
				if round.Add(1) == 1 {
					send(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_a","function":{"name":"lookup","arguments":"{\"query\":\"λ\"}"}}]},"finish_reason":"tool_calls"}]}`)
					send(`{"usage":{"cost":0.0005}}`)
					send(`{"usage":{"cost":0.001}}`)
					send(`{"usage":{"cost":-1}}`)
				} else {
					send(`{"choices":[{"delta":{"content":"Final report"}}]}`)
					if tc.finalFrame != "" {
						send(tc.finalFrame)
					}
					if tc.failed {
						send(`{"error":{"code":400}}`)
						return
					}
				}
				send("[DONE]")
			}))
			defer server.Close()
			var costs Costs
			err := StreamWithTools(context.Background(), Config{Kind: tc.kind, BaseURL: server.URL, Model: "test"}, nil, &testTools{}, nil, func(delta Delta) {
				if delta.Costs.Reported != nil {
					costs = delta.Costs
				}
			})
			got := costs.ResponseCost(nil, false, err != nil)
			if (err != nil) != tc.failed || round.Load() != 2 || !equalTestCost(got, tc.want) {
				t.Fatalf("cost %v, want %v; rounds %d; error %v", got, tc.want, round.Load(), err)
			}
		})
	}
}

func TestContinuationCostKeepsUnknownAndReportedAmountsDistinct(t *testing.T) {
	previous, charge := 0.001, 0.002
	costs := Costs{Total: &charge, Reported: &charge}
	if got := costs.ResponseCost(&previous, true, false); !equalTestCost(got, new(0.003)) {
		t.Fatal("Continue did not add both charges")
	}
	if got := costs.ResponseCost(nil, true, false); got != nil {
		t.Fatal("Continue treated an unknown prior charge as free")
	}
	if got := (Costs{}).ResponseCost(&previous, true, false); got != nil {
		t.Fatal("Continue treated an unknown new charge as free")
	}
	if got := (Costs{}).ResponseCost(&previous, true, true); !equalTestCost(got, &previous) {
		t.Fatal("A failed Continue lost the original receipt")
	}
	if got := (Costs{Reported: &charge}).ResponseCost(&previous, true, true); !equalTestCost(got, new(0.003)) {
		t.Fatal("A failed Continue lost a reported round")
	}
}

func equalTestCost(first, second *float64) bool {
	if first == nil || second == nil {
		return first == second
	}
	return math.Abs(*first-*second) < 1e-12
}
