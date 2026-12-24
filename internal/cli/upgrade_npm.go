package cli

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/chemaclass/agnostic-ai/internal/shellquote"
)

const npmUpgradeGuidance = "Could not verify a global npm prefix for this CLI. Update it with the package manager that installed it."

var powerShellQuotes = strings.NewReplacer(
	"'", "''",
	"\U00002018", "\U00002018\U00002018",
	"\U00002019", "\U00002019\U00002019",
	"\U0000201a", "\U0000201a\U0000201a",
	"\U0000201b", "\U0000201b\U0000201b",
)

func powerShellWord(s string) string { return "'" + powerShellQuotes.Replace(s) + "'" }

func npmUpgradeStatusCommand(path string) string {
	if runtime.GOOS == "windows" {
		return "& " + powerShellWord(path) + " upgrade"
	}
	return shellquote.POSIX(path) + " upgrade"
}

func npmPlatformPath() []string {
	npmOS, npmArch := runtime.GOOS, runtime.GOARCH
	name := binaryName
	if runtime.GOOS == "windows" {
		npmOS, name = "win32", name+".exe"
	}
	if npmArch == "amd64" {
		npmArch = "x64"
	}
	return []string{"node_modules", "@agnostic-ai", npmOS + "-" + npmArch, name}
}

func npmGlobalPrefix(exe string) string {
	platformPath := npmPlatformPath()
	prefix := trimNPMPathSuffix(exe, platformPath...)
	if prefix == "" {
		return ""
	}

	umbrella := prefix
	if base := trimNPMPathSuffix(umbrella, "node_modules", repoName); base != "" {
		prefix = base
	} else {
		umbrella = filepath.Join(prefix, "node_modules", repoName)
		// The launcher resolves a nested dependency before a hoisted one.
		if _, err := os.Stat(filepath.Join(umbrella, filepath.Join(platformPath...))); !errors.Is(err, os.ErrNotExist) {
			return ""
		}
	}
	if runtime.GOOS != "windows" {
		prefix = trimNPMPathSuffix(prefix, "lib")
	}
	if prefix == "" || !npmGlobalLauncher(prefix, umbrella) {
		return ""
	}
	return prefix
}

func npmGlobalPlatformBinary(prefix string) string {
	base := prefix
	if runtime.GOOS != "windows" {
		base = filepath.Join(base, "lib")
	}
	return npmPlatformBinary(base)
}

func npmPlatformBinary(base string) string {
	platformPath := filepath.Join(npmPlatformPath()...)
	nested := filepath.Join(base, "node_modules", repoName, platformPath)
	if _, err := os.Stat(nested); errors.Is(err, os.ErrNotExist) {
		return filepath.Join(base, platformPath)
	}
	return nested
}

// npmLauncherTarget returns the binary that npm's launcher starts, or
// nothing when the file is not one. A .bin folder holds a link to the
// launcher's script, or a script of its own when pnpm wrote it.
func npmLauncherTarget(launcher string) string {
	if dir := filepath.Dir(launcher); filepath.Base(dir) == ".bin" {
		launcher = filepath.Join(filepath.Dir(dir), repoName, "bin", binaryName+".js")
	}
	script, err := filepath.EvalSymlinks(launcher)
	if err != nil {
		return ""
	}
	base := trimNPMPathSuffix(script, "node_modules", repoName, "bin", binaryName+".js")
	if base == "" {
		return ""
	}
	binary := os.Getenv("AGNOSTIC_AI_BINARY")
	if binary == "" {
		binary = npmPlatformBinary(base)
	}
	if binary, err = filepath.EvalSymlinks(binary); err != nil {
		return ""
	}
	return binary
}

func trimNPMPathSuffix(path string, parts ...string) string {
	for _, expected := range slices.Backward(parts) {
		part := filepath.Base(path)
		if part != expected && (runtime.GOOS != "windows" || !strings.EqualFold(part, expected)) {
			return ""
		}
		path = filepath.Dir(path)
	}
	return path
}

func npmGlobalLauncher(prefix, umbrella string) bool {
	targetPath := filepath.Join(umbrella, "bin", binaryName+".js")
	entryPoint, err := os.Lstat(targetPath)
	if err != nil || !entryPoint.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		shim, err := os.ReadFile(filepath.Join(prefix, binaryName+".cmd"))
		if err != nil {
			return false
		}
		target := `"%dp0%\node_modules\agnostic-ai\bin\agnostic-ai.js"`
		normalized := strings.ReplaceAll(strings.ToLower(string(shim)), `\\`, `\`)
		return strings.Contains(normalized, target)
	}
	shim, err := filepath.EvalSymlinks(filepath.Join(prefix, "bin", binaryName))
	return err == nil && shim == targetPath
}

func runNPMUpgrade(out io.Writer, prefix string) error {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("powershell.exe", "-NoProfile", "-Command", upgradeCommandFor(installNPM))
		cmd.Env = append(os.Environ(), "npm_config_prefix="+prefix)
		return runUpgradeCommand(out, cmd)
	}
	cmd := exec.Command("npm", "install", "-g", "--prefix", prefix, repoName+"@latest")
	return runUpgradeCommand(out, cmd)
}
