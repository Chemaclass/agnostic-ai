package adapters

// HookMatcherCovers reports whether target could write the native
// matcher for a spec declaring spec. Without the interface, only an
// identical matcher does.
func HookMatcherCovers(target, native, spec string) bool {
	if coverer, ok := registry[target].(HookMatcherCoverer); ok {
		return coverer.HookMatcherCovers(native, spec)
	}
	return native == spec
}

// AcceptsHook returns why target would not run the hook as written, or
// "" when it would. A target that cannot tell never vouches for one.
func AcceptsHook(target string, meta map[string]any) string {
	if accepter, ok := registry[target].(HookAccepter); ok {
		return accepter.AcceptsHook(meta)
	}
	return "agnostic-ai cannot tell whether " + target + " runs it"
}

// JudgesHooks reports whether target can tell whether it runs a hook.
func JudgesHooks(target string) bool {
	_, ok := registry[target].(HookAccepter)
	return ok
}
