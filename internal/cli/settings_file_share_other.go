//go:build !unix

package cli

import "os"

func settingsFileShared(os.FileInfo) string {
	return ""
}

func preserveSettingsFileGroup(os.FileInfo) func(*os.File) error { return nil }
