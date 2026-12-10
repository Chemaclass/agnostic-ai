package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

type fakeSignals struct {
	mu       sync.Mutex
	notified []chan<- os.Signal
	stopped  int
}

func (f *fakeSignals) notify(c chan<- os.Signal, _ ...os.Signal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notified = append(f.notified, c)
}

func (f *fakeSignals) stop(chan<- os.Signal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
}

func (f *fakeSignals) counts() (notified, stopped int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.notified), f.stopped
}

func (f *fakeSignals) send(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notified[len(f.notified)-1] <- os.Interrupt
}

func TestCancelOnSignal_DoesNothingWithoutAnArm(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if err := cancelOnSignal(ctx)(); err != nil {
		t.Fatalf("release with nothing armed = %v, want nil", err)
	}

	if ctx.Err() != nil {
		t.Fatalf("a context with nothing to arm was canceled: %v", ctx.Err())
	}
}

func TestSignalContext_ListensOnlyWhileArmed(t *testing.T) {
	var signals fakeSignals
	ctx, stop := armableContext(t.Context(), signals.notify, signals.stop)
	defer stop()

	if notified, _ := signals.counts(); notified != 0 {
		t.Fatalf("listening before any command armed: %d handlers", notified)
	}
	release := cancelOnSignal(ctx)
	if err := cancelOnSignal(ctx)(); err != nil {
		t.Fatalf("inner release with no signal = %v, want nil", err)
	}
	if notified, stopped := signals.counts(); notified != 1 || stopped != 0 {
		t.Fatalf("arming twice: %d handlers, %d stopped; want 1 listening, the inner release doing nothing", notified, stopped)
	}
	if err := release(); err != nil {
		t.Fatalf("release with no signal = %v, want nil", err)
	}
	if notified, stopped := signals.counts(); notified != 1 || stopped != 1 {
		t.Fatalf("after release: %d handlers, %d stopped; want the one handler stopped", notified, stopped)
	}
	if ctx.Err() != nil {
		t.Fatalf("release with no signal canceled the context: %v", ctx.Err())
	}

	release = cancelOnSignal(ctx)
	if notified, _ := signals.counts(); notified != 2 {
		t.Fatalf("arming after a release installed %d handlers in all, want 2", notified)
	}
	signals.send(t)
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the signal did not cancel the context")
	}
	if _, stopped := signals.counts(); stopped != 2 {
		t.Errorf("the handler still listens after the first signal, so a second one cannot end the process")
	}
	if err := release(); !errors.Is(err, context.Canceled) {
		t.Errorf("release after the signal = %v, want the cancel", err)
	}
	if err := cancelOnSignal(ctx)(); !errors.Is(err, context.Canceled) {
		t.Errorf("arming after the signal reported %v, want the cancel", err)
	}
	if notified, _ := signals.counts(); notified != 2 {
		t.Errorf("arming after the signal installed a handler")
	}
}

func TestSignalContext_ReleaseReportsASignalThatEndedTheSection(t *testing.T) {
	var signals fakeSignals
	ctx, stop := armableContext(t.Context(), signals.notify, signals.stop)
	defer stop()
	release := cancelOnSignal(ctx)

	signals.send(t)

	if err := release(); !errors.Is(err, context.Canceled) {
		t.Fatalf("release after a signal = %v, want the cancel", err)
	}
	if err := release(); !errors.Is(err, context.Canceled) {
		t.Fatalf("a second release = %v, want the cancel again", err)
	}
}

func TestExecute_KeepsAFailureThatIsNotTheCancel(t *testing.T) {
	for _, c := range []struct {
		name string
		err  func(ctx context.Context) error
		want string
	}{
		{"cancel", func(ctx context.Context) error { return fmt.Errorf("git rev-parse: %w", ctx.Err()) }, "interrupted"},
		{"write failure", func(context.Context) error { return errors.New("git config core.hooksPath: exit status 255") }, "interrupted: git config core.hooksPath: exit status 255"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			root := NewRootCmd("test")
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.AddCommand(&cobra.Command{Use: "fail-after-cancel", RunE: func(cmd *cobra.Command, _ []string) error {
				cancel()
				return c.err(cmd.Context())
			}})

			_, err := Execute(ctx, root, []string{"fail-after-cancel"})

			var interrupted interface{ ExitCode() int }
			if err == nil || err.Error() != c.want || !errors.As(err, &interrupted) || interrupted.ExitCode() != 130 {
				t.Fatalf("err = %v, want %q with exit status 130", err, c.want)
			}
		})
	}
}
