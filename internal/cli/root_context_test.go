package cli

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"
)

type fakeSignals struct {
	mu       sync.Mutex
	notified []chan<- os.Signal
	stopped  []chan<- os.Signal
}

func (f *fakeSignals) notify(c chan<- os.Signal, _ ...os.Signal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notified = append(f.notified, c)
}

func (f *fakeSignals) stop(c chan<- os.Signal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, c)
}

func (f *fakeSignals) handlers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notified)
}

func TestCancelOnSignal_DoesNothingWithoutAnArm(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	cancelOnSignal(ctx)

	if ctx.Err() != nil {
		t.Fatalf("a context with nothing to arm was canceled: %v", ctx.Err())
	}
}

func TestSignalContext_ListensOnlyOnceArmed(t *testing.T) {
	var signals fakeSignals
	ctx, stop := armableContext(t.Context(), signals.notify, signals.stop)
	defer stop()

	if notified := signals.handlers(); notified != 0 {
		t.Fatalf("listening before any command armed: %d handlers", notified)
	}
	cancelOnSignal(ctx)
	cancelOnSignal(ctx)
	if notified := signals.handlers(); notified != 1 {
		t.Fatalf("arming twice installed %d handlers, want 1", notified)
	}

	signals.mu.Lock()
	signals.notified[0] <- os.Interrupt
	signals.mu.Unlock()

	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the signal did not cancel the context")
	}
	signals.mu.Lock()
	defer signals.mu.Unlock()
	if len(signals.stopped) == 0 || signals.stopped[0] != signals.notified[0] {
		t.Error("the handler still listens after the first signal, so a second one cannot end the process")
	}
}
