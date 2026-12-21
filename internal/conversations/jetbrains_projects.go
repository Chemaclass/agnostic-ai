package conversations

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// jetBrainsStateLimit caps what is read of a JetBrains IDE's own files.
const jetBrainsStateLimit = 4 << 20

// jetBrainsOpenProject returns the one open project of the IDE in bundle
// that holds folder, itself or a folder above it. A folder that no open
// project holds, or that nested open projects both hold, names no
// window.
func jetBrainsOpenProject(bundle, folder, home string) (string, bool) {
	dir := folderKey(filepath.Clean(folder))
	found := ""
	seen := map[string]bool{}
	for _, project := range jetBrainsOpenProjects(bundle, home) {
		key := folderKey(project)
		if seen[key] || (dir != key && !strings.HasPrefix(dir, key+"/")) {
			continue
		}
		seen[key] = true
		if found != "" {
			return "", false
		}
		found = project
	}
	return found, found != ""
}

// jetBrainsOpenProjects lists the projects the IDE that bundle holds
// marks open in options/recentProjects.xml under its data folder, which
// the bundle's product-info.json names. The bundle is the copy that runs
// the terminal, as the scan found it: another installed version keeps
// its own list, which still marks its last projects open. Only macOS
// keeps a bundle, so elsewhere the reader is left out of the build.
func jetBrainsOpenProjects(bundle, home string) []string {
	if runtime.GOOS != "darwin" || !strings.HasSuffix(bundle, ".app") || !filepath.IsAbs(bundle) {
		return nil
	}
	product, ok := jetBrainsProduct(bundle)
	if !ok {
		return nil
	}
	return openRecentProjects(filepath.Join(home, "Library", "Application Support", product.Vendor, product.DataDirectory, "options", "recentProjects.xml"), home)
}

type jetBrainsProductInfo struct {
	Vendor        string `json:"productVendor"`
	DataDirectory string `json:"dataDirectoryName"`
}

func jetBrainsProduct(bundle string) (jetBrainsProductInfo, bool) {
	var product jetBrainsProductInfo
	data, err := readJetBrainsState(filepath.Join(bundle, "Contents", "Resources", "product-info.json"))
	if err != nil || json.Unmarshal(data, &product) != nil {
		return jetBrainsProductInfo{}, false
	}
	if product.Vendor == "" {
		product.Vendor = "JetBrains"
	}
	// Both name one folder each; a path in either is not trusted.
	return product, oneFolderName(product.Vendor) && oneFolderName(product.DataDirectory)
}

func oneFolderName(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name
}

type recentProjectsState struct {
	Components []struct {
		Name    string `xml:"name,attr"`
		Options []struct {
			Name    string `xml:"name,attr"`
			Entries []struct {
				Key  string `xml:"key,attr"`
				Info struct {
					Opened bool `xml:"opened,attr"`
				} `xml:"value>RecentProjectMetaInfo"`
			} `xml:"map>entry"`
		} `xml:"option"`
	} `xml:"component"`
}

// openRecentProjects reads the projects a recentProjects.xml marks open.
// The IDE writes a folder under home as $USER_HOME$/...; a key with any
// other macro is skipped.
func openRecentProjects(path, home string) []string {
	data, err := readJetBrainsState(path)
	if err != nil {
		return nil
	}
	var state recentProjectsState
	if xml.Unmarshal(data, &state) != nil {
		return nil
	}
	var open []string
	for _, component := range state.Components {
		if component.Name != "RecentProjectsManager" {
			continue
		}
		for _, option := range component.Options {
			if option.Name != "additionalInfo" {
				continue
			}
			for _, entry := range option.Entries {
				key := entry.Key
				if rest, under := strings.CutPrefix(key, "$USER_HOME$"); under {
					key = home + rest
				}
				if entry.Info.Opened && !strings.Contains(key, "$") && filepath.IsAbs(filepath.FromSlash(key)) {
					open = append(open, filepath.Clean(filepath.FromSlash(key)))
				}
			}
		}
	}
	return open
}

func readJetBrainsState(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, jetBrainsStateLimit))
}
