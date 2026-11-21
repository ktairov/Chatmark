package localtools

import (
	"context"
	"testing"
	"time"
)

func TestBundledPythonIsIsolatedAndCancellable(t *testing.T) {
	result, err := runPython(context.Background(), "import json, os; print(json.dumps([2+3, os.environ.get('HOME'), os.path.exists('/etc/passwd')]))")
	if err != nil {
		t.Fatal(err)
	}
	got := result.(map[string]any)
	if got["stdout"] != "[5, null, false]\n" || got["exit_code"] != uint32(0) {
		t.Fatalf("Unexpected guest: %#v", got)
	}
	result, err = runPython(context.Background(), "open('/host-write-test', 'w')")
	if err != nil || result.(map[string]any)["exit_code"] == uint32(0) {
		t.Fatalf("Guest write was not rejected: %#v, %v", result, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err = runPython(ctx, "while True: pass"); err == nil {
		t.Fatal("Guest ignored cancellation")
	}
}
