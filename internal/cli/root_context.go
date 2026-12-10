package cli

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

type signalArmKey struct{}

// SignalContext returns the root context of a run and the func that
// ends it. Ctrl-C and SIGTERM cancel it only while the running command
// has it armed with cancelOnSignal; otherwise they end the process as
// before, since code that does not read the context would let a caught
// signal pass unnoticed.
func SignalContext(parent context.Context) (context.Context, func()) {
	return armableContext(parent, signal.Notify, signal.Stop)
}

func armableContext(parent context.Context, notify func(chan<- os.Signal, ...os.Signal), stopNotify func(chan<- os.Signal)) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 1)
	var mu sync.Mutex
	armed, fired := false, false
	// fire runs with mu held. Listening stops first, so the next signal
	// takes the default action and ends the process.
	fire := func() {
		stopNotify(signals)
		armed, fired = false, true
		cancel()
	}
	arm := func() func() error {
		mu.Lock()
		defer mu.Unlock()
		if armed || fired {
			return ctx.Err
		}
		armed = true
		notify(signals, os.Interrupt, syscall.SIGTERM)
		released := make(chan struct{})
		exited := make(chan struct{})
		go func() {
			defer close(exited)
			select {
			case <-signals:
				mu.Lock()
				defer mu.Unlock()
				if !fired {
					fire()
				}
			case <-released:
			case <-ctx.Done():
			}
		}()
		var once sync.Once
		return func() error {
			once.Do(func() {
				mu.Lock()
				if armed {
					stopNotify(signals)
					armed = false
				}
				mu.Unlock()
				close(released)
				// Once the listener is gone, every signal that reached
				// the section has canceled the context or waits here.
				<-exited
				select {
				case <-signals:
					mu.Lock()
					if !fired {
						fire()
					}
					mu.Unlock()
				default:
				}
			})
			return ctx.Err()
		}
	}
	stop := func() {
		mu.Lock()
		defer mu.Unlock()
		if armed {
			stopNotify(signals)
			armed = false
		}
		cancel()
	}
	return context.WithValue(ctx, signalArmKey{}, arm), stop
}

// cancelOnSignal makes Ctrl-C and SIGTERM cancel ctx instead of ending
// the process, until the returned func releases it. A command arms right
// before the first blocking call that reads the context, after any wait
// that does not (stdin, a prompt), and releases when that section ends.
// Release returns the context's error: a signal can land as the section
// ends, after its last call read the context, so a command with more
// work after the section returns that error instead of going on.
// Arming an armed context returns a release that only reports, since the
// outer section owns it. A context SignalContext did not make, such as a
// test's, has nothing to arm.
func cancelOnSignal(ctx context.Context) (release func() error) {
	if ctx == nil {
		return func() error { return nil }
	}
	if arm, ok := ctx.Value(signalArmKey{}).(func() func() error); ok {
		return arm()
	}
	return ctx.Err
}
