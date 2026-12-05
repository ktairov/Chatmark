package desktop

import (
	"testing"
	"time"
)

func TestBusyWorkerDiscardsStaleResultsWithoutReleasingAnotherOperation(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		a, _, queue := testApp(t)
		gate := make(chan struct{})
		applied := false
		withBusy(a, func() bool { return false }, func() (int, error) {
			<-gate
			return 42, nil
		}, func(int, error) { applied = true })
		if !a.ioBusy || applied {
			t.Fatal("Worker did not leave the UI responsive")
		}
		if replacement {
			a.ioRevision++
		}
		close(gate)
		select {
		case finish := <-queue:
			finish()
		case <-time.After(5 * time.Second):
			t.Fatal("Worker did not dispatch its result")
		}
		if applied || a.ioBusy != replacement {
			t.Fatal("Stale work changed UI state or released another operation")
		}
	}
}
