package pi

import (
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/config"
)

func (Adapter) NativeArtifacts(cfg *config.Config) []emit.NativeArtifact {
	return []emit.NativeArtifact{
		{Label: "Skills", Location: skillsDir(cfg) + "/"},
		{Label: "Commands", Location: commandsDir(cfg) + "/"},
		{Label: "MCP servers", Location: mcpPath(cfg)},
		{Label: "Settings", Location: emit.OutputConfFile(cfg, target, emit.OutputSubDir(cfg, target, "settings.json", ".pi/settings.json"))},
	}
}
