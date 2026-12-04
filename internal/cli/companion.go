package cli

import (
	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/companionapp"
)

func newCompanionCmd() *cobra.Command {
	return companionapp.NewCommand(companionUpdateStatusCommand(detectCompanionUpdate))
}

func requireLatestProvenance(latest string) error {
	return companionapp.RequireLatestProvenance(latest)
}
