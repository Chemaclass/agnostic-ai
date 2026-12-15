package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/chemaclass/agnostic-ai/internal/importer"
)

func newImportReconcileCmd() *cobra.Command {
	var base, migrated, upstream string
	var mappings []string
	var asJSON bool
	var plan importer.ReconciliationPlan
	cmd := &cobra.Command{
		Use:     "reconcile",
		Short:   "Plan upstream skill changes after moving a native source tree.",
		Long:    "Compare committed skill trees before and after a migration. --base is the original native tree, --migrated is the first canonical tree, --upstream holds later native changes, and HEAD holds current canonical changes. Map native skill directories to the configured skills source. Reports file additions, removals, updates, and conflicts, including assets. Does not apply or stage changes. Dirty mapped trees must be committed first.",
		Example: "  agnostic-ai import reconcile --base before --migrated migration --upstream main --map .cursor/skills=.agnostic-ai/skills",
		Args:    cobra.NoArgs,
		// Flag checks run in PreRunE, before the guided upgrade can ask
		// anything in RunE.
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			release := cancelOnSignal(cmd.Context())
			var err error
			plan, err = importer.PlanSkillReconciliation(cmd.Context(), base, migrated, upstream, mappings)
			if canceled := release(); err == nil {
				err = canceled
			}
			return err
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if asJSON {
				if err := json.NewEncoder(cmd.OutOrStdout()).Encode(plan); err != nil {
					return fmt.Errorf("write reconciliation plan: %w", err)
				}
				return nil
			}
			// The revisions and the empty-plan line are status, which --quiet
			// drops. The entries are the result and always print.
			if outputFor(cmd).Verbosity >= levelDefault {
				cmd.Printf("base %s\nmigrated %s\nupstream %s\ncurrent %s\n", plan.Base, plan.Migrated, plan.Upstream, plan.Current)
				if len(plan.Entries) == 0 {
					cmd.Println("no upstream skill changes to reconcile")
				}
			}
			for _, entry := range plan.Entries {
				cmd.Printf("%s\t%s\t%s\n", entry.Action, entry.Source, entry.Destination)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "Git revision before the source migration.")
	cmd.Flags().StringVar(&migrated, "migrated", "", "Git revision immediately after the canonical source migration.")
	cmd.Flags().StringVar(&upstream, "upstream", "", "Git revision with later native source changes.")
	cmd.Flags().StringArrayVar(&mappings, "map", nil, "Native-to-canonical skill directory mapping, old=new. Repeat for distinct native trees.")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print revisions and plan entries as JSON.")
	for _, name := range []string{"base", "migrated", "upstream", "map"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}
