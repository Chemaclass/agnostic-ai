package projectfs

type renderPaths struct {
	shadow  string
	project string
}

// WithRenderRoot gives a render the original spelling of paths in the project
// copy. The preview file mappings still govern file access.
func (access Access) WithRenderRoot(shadow, project string) Access {
	access.render = renderPaths{shadow: shadow, project: project}
	return access
}

func (access Access) RenderRoot() (shadow, project string) {
	return access.render.shadow, access.render.project
}
