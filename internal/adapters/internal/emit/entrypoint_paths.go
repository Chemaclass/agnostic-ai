package emit

func DefaultEntryPointPathFor(target string) string {
	return declarationsFor(target).DefaultEntryPointPath
}
