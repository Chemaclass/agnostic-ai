//go:build !linux

package conversations

func systemProcessFiles() (processFileReader, error) {
	return lsofProcessFiles{}, nil
}
