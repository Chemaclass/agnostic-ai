package adapters

import "github.com/chemaclass/agnostic-ai/internal/adapters/internal/emit"

func init() {
	emit.HookPathsFor = hookPathsFor
	emit.AdapterHookRoots = adapterHookRoots
}

func hookPathsFor(target string) emit.HookPaths {
	return adapterHookPaths(registry[target])
}

func adapterHookPaths(a Adapter) emit.HookPaths {
	adapter, ok := a.(interface{ HookPaths() emit.HookPaths })
	if !ok {
		return emit.HookPaths{}
	}
	return adapter.HookPaths()
}

func adapterHookRoots(yield func(string) bool) {
	for _, adapter := range registry {
		if !yield(adapterHookPaths(adapter).ProjectRootVariable) {
			return
		}
	}
}
