package cli

import (
	"fmt"
	"io/fs"
	"strings"
)

func liveAppliedPackNames(project string, modes map[string]fs.FileMode) ([]string, error) {
	applied, err := openImportAppliedPacks(project, modes, defaultOutput())
	if err != nil || applied == nil {
		return nil, err
	}
	defer applied.Close()
	var names []string
	for _, name := range applied.names {
		owned, err := applied.ownsNativeEntries(applied.records[name].state)
		if err != nil {
			return nil, err
		}
		if owned {
			names = append(names, name)
		}
	}
	return names, nil
}

func appliedPackSyncDeferred(names []string) string {
	return fmt.Sprintf("Sync deferred to preserve the applied pack entries. Run %s, then `agnostic-ai packs add <source>` and `agnostic-ai sync`.",
		appliedPackRemoveCommands(names))
}

func appliedPackRemoveCommands(names []string) string {
	commands := make([]string, 0, len(names))
	for _, name := range names {
		commands = append(commands, "`agnostic-ai packs apply --remove "+appliedPackRemoveArg(name)+"`")
	}
	return strings.Join(commands, " and ")
}

func appliedPackRemoveArg(name string) string {
	arg := newRenderPathArg(name)
	if strings.HasPrefix(name, "-") {
		return "-- " + strings.Replace(arg, "./", "", 1)
	}
	return arg
}

func (p *importAppliedPacks) ownsNativeEntries(record appliedPack) (bool, error) {
	for _, entry := range record.MCPs {
		if owned, err := p.plan.ownsMCP(entry); owned || err != nil {
			return owned, err
		}
	}
	for _, skill := range record.Skills {
		for _, asset := range skill.Files {
			if owned, err := p.ownsAsset(asset); owned || err != nil {
				return owned, err
			}
		}
	}
	return false, nil
}

func (plan *packApplyPlan) ownsMCP(entry appliedPackMCP) (bool, error) {
	file, err := plan.file(entry.Path)
	if err != nil {
		return false, err
	}
	value, present, err := readPackApplyMCP(file.Before.Data(), entry.native())
	return present && appliedPackHash(value) == entry.Hash, err
}

func (plan *packApplyPlan) ownsAsset(asset appliedPackAsset) (bool, error) {
	file, err := plan.file(asset.Path)
	if err != nil {
		return false, err
	}
	before := file.Before
	return before.Info() != nil && appliedPackHash(before.Data()) == asset.Hash && packApplyModeEqual(before.Info().Mode(), asset.Mode), nil
}
