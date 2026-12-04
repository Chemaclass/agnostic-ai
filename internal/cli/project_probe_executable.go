package cli

import (
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type projectProbeFile struct {
	Path     string
	Size     int64
	Modified int64
	Mode     os.FileMode
	Identity [2]uint64
}

func (b projectBinary) probeStamp(verifyCLI bool) string {
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "LD_") || strings.HasPrefix(entry, "DYLD_") {
			return ""
		}
	}
	var files []projectProbeFile
	switch len(b.prefix) {
	case 0:
		if file, cpu := projectProbeExecutable(b.path, verifyCLI); cpu != "" {
			files = []projectProbeFile{file}
		} else {
			files = projectNPMProbeFiles(b.path, verifyCLI)
		}
	case 1:
		files = projectNPMProbeFiles(b.prefix[0], verifyCLI)
	}
	if len(files) == 0 {
		return ""
	}
	data, _ := json.Marshal(files)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// These hashes cover the launcher and platform table whose file lookups
// projectNPMProbeFiles tracks. A different launcher still gets live probes.
const (
	projectNPMLauncherHash = "b0d6ddfe956c1de9a10b31e8721ee6dbbd864b50f377758d137399aa4e4c8af8"
	projectNPMTableHash    = "80976965aafbda08afe7b208c8ef916142e5839a73af0a0595223e01d61d87b4"
)

func projectNPMProbeFiles(launcher string, verifyCLI bool) []projectProbeFile {
	if os.Getenv("NODE_OPTIONS") != "" || os.Getenv("NODE_PATH") != "" || os.Getenv("NODE_PRESERVE_SYMLINKS") != "" {
		return nil
	}
	shim, script := projectProbeFileData(launcher)
	if fmt.Sprintf("%x", sha256.Sum256(script)) != projectNPMLauncherHash ||
		filepath.Base(shim.Path) != "agnostic-ai.js" || filepath.Base(filepath.Dir(shim.Path)) != "bin" {
		return nil
	}
	packageDir := filepath.Dir(filepath.Dir(shim.Path))
	if filepath.Base(packageDir) != "agnostic-ai" {
		return nil
	}
	lib := filepath.Join(packageDir, "lib", "platforms")
	if _, err := os.Lstat(lib); !os.IsNotExist(err) {
		return nil
	}
	table, code := projectProbeFileData(lib + ".js")
	if fmt.Sprintf("%x", sha256.Sum256(code)) != projectNPMTableHash {
		return nil
	}
	manifest, data := projectProbeFileData(filepath.Join(packageDir, "package.json"))
	var pkg struct{ Type string }
	if json.Unmarshal(data, &pkg) != nil || pkg.Type != "" && pkg.Type != "commonjs" {
		return nil
	}
	files := []projectProbeFile{shim, table, manifest}
	if runtime.GOOS != "windows" {
		if !projectProbeCanExecute(shim.Path) || slices.ContainsFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool { return !filepath.IsAbs(dir) }) {
			return nil
		}
		envFile, env := openProjectProbeFile("/usr/bin/env")
		if envFile == nil {
			return nil
		}
		_ = envFile.Close()
		files = append(files, env)
	}
	engine, cpu := projectNodeExecutable()
	if cpu == "" {
		return nil
	}
	files = append(files, engine)
	if override := os.Getenv("AGNOSTIC_AI_BINARY"); override != "" {
		if !filepath.IsAbs(override) {
			return nil
		}
		if payload, cpu := projectProbeExecutable(override, verifyCLI); cpu != "" {
			return append(files, payload)
		}
		return nil
	}
	return appendProjectPlatformFiles(files, filepath.Dir(shim.Path), cpu, verifyCLI)
}

func projectNodeExecutable() (projectProbeFile, string) {
	node, err := exec.LookPath("node")
	if err != nil {
		return projectProbeFile{}, ""
	}
	stamp, cpu := projectProbeExecutable(node, false)
	name := filepath.Base(stamp.Path)
	if !strings.EqualFold(name, "node") && !strings.EqualFold(name, "node.exe") && name != "nodejs" {
		return projectProbeFile{}, ""
	}
	return stamp, cpu
}

func appendProjectPlatformFiles(files []projectProbeFile, from, cpu string, verifyCLI bool) []projectProbeFile {
	osName, exe := runtime.GOOS, "agnostic-ai"
	if osName == "windows" {
		osName, exe = "win32", "agnostic-ai.exe"
	}
	for dir := from; ; dir = filepath.Dir(dir) {
		if filepath.Base(dir) != "node_modules" {
			pkg := filepath.Join(dir, "node_modules", "@agnostic-ai", osName+"-"+cpu)
			if _, err := os.Lstat(pkg); !os.IsNotExist(err) {
				manifest, data := projectProbeFileData(filepath.Join(pkg, "package.json"))
				var platform struct{ Exports json.RawMessage }
				if json.Unmarshal(data, &platform) != nil || len(platform.Exports) != 0 {
					return nil
				}
				payload, cpu := projectProbeExecutable(filepath.Join(pkg, exe), verifyCLI)
				if cpu == "" {
					return nil
				}
				return append(files, manifest, payload)
			}
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func projectProbeFileData(path string) (projectProbeFile, []byte) {
	f, stamp := openProjectProbeFile(path)
	if f == nil {
		return projectProbeFile{}, nil
	}
	defer func() { _ = f.Close() }()
	const limit = 16 << 10
	if stamp.Size > limit {
		return projectProbeFile{}, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return projectProbeFile{}, nil
	}
	return stamp, data
}

func openProjectProbeFile(path string) (*os.File, projectProbeFile) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, projectProbeFile{}
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return nil, projectProbeFile{}
	}
	f, err := os.OpenFile(real, projectProbeReadFlags, 0)
	if err != nil {
		return nil, projectProbeFile{}
	}
	opened, err := f.Stat()
	if err == nil && os.SameFile(info, opened) && opened.Mode().IsRegular() {
		if id, ok := projectProbeIdentity(f, opened); ok {
			return f, projectProbeFile{
				Path: real, Size: opened.Size(), Modified: opened.ModTime().UnixNano(), Mode: opened.Mode(), Identity: id,
			}
		}
	}
	_ = f.Close()
	return nil, projectProbeFile{}
}

func projectProbeExecutable(path string, requireCLI bool) (projectProbeFile, string) {
	f, stamp := openProjectProbeFile(path)
	if f == nil {
		return projectProbeFile{}, ""
	}
	defer func() { _ = f.Close() }()
	if !projectProbeCanExecute(stamp.Path) || requireCLI && !isProjectProbeCLI(f) {
		return projectProbeFile{}, ""
	}
	return stamp, projectExecutableCPU(f)
}

var isProjectProbeCLI = func(f *os.File) bool {
	info, err := buildinfo.Read(f)
	return err == nil && info.Path == "github.com/chemaclass/agnostic-ai/cmd/agnostic-ai"
}

func projectExecutableCPU(f *os.File) string {
	var head [64]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return ""
	}
	switch runtime.GOOS {
	case "linux":
		if string(head[:4]) != elf.ELFMAG || head[5] != byte(elf.ELFDATA2LSB) {
			return ""
		}
		switch elf.Machine(binary.LittleEndian.Uint16(head[18:])) {
		case elf.EM_X86_64:
			return "x64"
		case elf.EM_AARCH64:
			return "arm64"
		}
	case "darwin":
		if binary.LittleEndian.Uint32(head[:]) != macho.Magic64 {
			return ""
		}
		switch macho.Cpu(binary.LittleEndian.Uint32(head[4:])) {
		case macho.CpuAmd64:
			return "x64"
		case macho.CpuArm64:
			return "arm64"
		}
	case "windows":
		var peHead [6]byte
		if string(head[:2]) != "MZ" {
			return ""
		}
		if _, err := f.ReadAt(peHead[:], int64(binary.LittleEndian.Uint32(head[60:]))); err != nil || string(peHead[:4]) != "PE\x00\x00" {
			return ""
		}
		switch binary.LittleEndian.Uint16(peHead[4:]) {
		case pe.IMAGE_FILE_MACHINE_AMD64:
			return "x64"
		case pe.IMAGE_FILE_MACHINE_ARM64:
			return "arm64"
		}
	}
	return ""
}
