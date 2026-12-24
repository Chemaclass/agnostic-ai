package macos

import "fmt"

// AllowsEachApp reports whether a person picks the apps that another app
// may control, as macOS asks since 27.3.
func AllowsEachApp(version string) bool {
	var major, minor int
	_, _ = fmt.Sscanf(version, "%d.%d", &major, &minor)
	return major > 27 || major == 27 && minor >= 3
}
