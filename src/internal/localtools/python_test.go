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

func TestPythonMemoryConfiguration(t *testing.T) {
	for _, value := range []string{"64", "128", "256"} {
		t.Setenv("CHATMARK_PYTHON_MEMORY_MIB", value)
		pages, err := pythonMemoryPages()
		if err != nil || pages < 1024 || pages > 4096 {
			t.Fatalf("Memory limit %s: %d %v", value, pages, err)
		}
	}
	for _, value := range []string{"", "0", "32", "257", "invalid"} {
		t.Setenv("CHATMARK_PYTHON_MEMORY_MIB", value)
		if _, err := pythonMemoryPages(); err == nil {
			t.Fatalf("Accepted invalid limit %q", value)
		}
	}
}

func TestBundledPythonRejectsLargeAllocationAndCanRunAgain(t *testing.T) {
	result, err := runPython(context.Background(), "try:\n x = bytearray(300 * 1024 * 1024)\n print('unexpected')\nexcept MemoryError:\n print('limited')")
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["stdout"] != "limited\n" {
		t.Fatalf("Allocation was not limited: %#v", result)
	}
	result, err = runPython(context.Background(), "import json, statistics, decimal; print(statistics.mean([1, 2, 3]))")
	if err != nil || result.(map[string]any)["stdout"] != "2\n" {
		t.Fatalf("Python did not recover: %#v %v", result, err)
	}
}
