//go:build !darwin

package companionapp

import (
	"context"
	"errors"
)

func signCompanion(context.Context, string, string) error {
	return errors.New("only macOS signs the companion app")
}
