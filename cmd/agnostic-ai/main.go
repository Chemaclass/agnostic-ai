package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/chemaclass/agnostic-ai/internal/cli"
)

var version = "0.103.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		// The first signal cancels; the next one ends the process at once.
		stop()
	}()
	cmd, err := cli.Execute(ctx, cli.NewRootCmd(version), os.Args[1:])
	stop()
	if err != nil {
		if text := cli.ErrorText(err); text != "" {
			fmt.Fprintln(os.Stderr, text)
		}
		if recoveryErr := cli.OfferErrorRecovery(cmd, err); recoveryErr != nil {
			fmt.Fprintln(os.Stderr, cli.ErrorText(recoveryErr))
		}
		var exitErr interface{ ExitCode() int }
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		os.Exit(1)
	}
	cli.SignVersion(cmd)
}
