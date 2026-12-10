package permrule

import "slices"

// AppendUnique keeps source order and drops a repeat, so two native
// rules that collapse onto one portable spelling write it once.
func AppendUnique(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}
