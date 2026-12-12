package openhands

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/adapters/header"
	"github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"
	"github.com/chemaclass/agnostic-ai/internal/filealias"
	"github.com/chemaclass/agnostic-ai/internal/spec"
)

const FallbackAgentsDir = ".openhands/agents"

func ProjectAgentFile(file fs.DirEntry) bool {
	name := file.Name()
	return !file.IsDir() && strings.EqualFold(filepath.Ext(name), ".md") && name != "README.md" && name != "readme.md"
}

func ProjectAgentName(stem string, body []byte) (string, error) {
	agent, err := spec.ParseMarkdownBytes(spec.KindAgent, body)
	if err != nil {
		return "", err
	}
	if agent.Name != "" {
		return agent.Name, nil
	}
	return stem, nil
}

func noteShadowedAgents(sess *emit.Session, agents []spec.Entry) {
	if len(agents) == 0 || sess.IsCapturing() || !sess.Notes().Records() {
		return
	}
	files := sess.ProjectFileAccess()
	if err := files.CheckLinkedRead(FallbackAgentsDir, "."); err != nil {
		return
	}
	entries, err := os.ReadDir(FallbackAgentsDir)
	if err != nil {
		return
	}
	primary := make(map[string]string, len(agents))
	for _, agent := range agents {
		output := filepath.Join(defaultAgentsDir, agent.Name+".md")
		if !sess.IsUnmanaged(output) {
			primary[agent.Name] = output
		}
	}
	for _, entry := range entries {
		if !ProjectAgentFile(entry) {
			continue
		}
		path := filepath.Join(FallbackAgentsDir, entry.Name())
		data, err := files.ReadLinkedFile(path, ".")
		if err != nil {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		name, err := ProjectAgentName(stem, []byte(header.Strip(string(data))))
		if err != nil {
			continue
		}
		if output, ok := primary[name]; ok && filealias.ResolvedPath(output) != filealias.ResolvedPath(path) {
			sess.Notes().Warnf("! OpenHands: %s takes precedence over %s. Edit the agent spec to change this agent.\n", filepath.ToSlash(output), filepath.ToSlash(path))
		}
	}
}
