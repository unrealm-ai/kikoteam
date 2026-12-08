package service

import "context"

type groupToolCatalogKey struct{}

// WithGroupToolCatalog is solely for discovery of tool schemas in a trusted
// group. Do not propagate it into invocation authorization or Skill access.
func WithGroupToolCatalog(ctx context.Context) context.Context {
	return context.WithValue(ctx, groupToolCatalogKey{}, true)
}

func GroupToolCatalog(ctx context.Context) bool {
	return ctx.Value(groupToolCatalogKey{}) == true
}

func WithoutGroupToolCatalog(ctx context.Context) context.Context {
	return context.WithValue(ctx, groupToolCatalogKey{}, false)
}
