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
// ends it. Ctrl-C and SIGTERM cancel it only once the running command
// arms it with cancelOnSignal; until then they end the process as
// before, since a command that does not read the context would let a
// caught signal pass unnoticed.
func SignalContext(parent context.Context) (context.Context, func()) {
	return armableContext(parent, signal.Notify, signal.Stop)
}

func armableContext(parent context.Context, notify func(chan<- os.Signal, ...os.Signal), stopNotify func(chan<- os.Signal)) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	signals := make(chan os.Signal, 1)
	var once sync.Once
	arm := func() {
		once.Do(func() {
			notify(signals, os.Interrupt, syscall.SIGTERM)
			go func() {
				select {
				case <-signals:
					// The next signal takes the default action and ends the process.
					stopNotify(signals)
					cancel()
				case <-ctx.Done():
				}
			}()
		})
	}
	stop := func() {
		stopNotify(signals)
		cancel()
	}
	return context.WithValue(ctx, signalArmKey{}, arm), stop
}

// cancelOnSignal makes Ctrl-C and SIGTERM cancel ctx instead of ending
// the process. A command calls it first when every blocking call on its
// path reads the context. A context SignalContext did not make, such as
// a test's, has nothing to arm.
func cancelOnSignal(ctx context.Context) {
	if ctx == nil {
		return
	}
	if arm, ok := ctx.Value(signalArmKey{}).(func()); ok {
		arm()
	}
}
