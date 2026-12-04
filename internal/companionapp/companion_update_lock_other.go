//go:build !darwin && !linux && !windows

package companionapp

// lockCompanionFolder takes no lock on systems without a companion build.
func lockCompanionFolder(string) (func(), error) {
	return func() {}, nil
}
