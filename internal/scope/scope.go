// Package scope carries report attributes in a context.
package scope

import (
	"context"
	"maps"
)

// Provider returns attributes at the moment an error is reported. Being a
// function lets it return values that are not known yet when it is stored,
// such as the route of an HTTP request.
type Provider func() map[string]any

type key struct{}

// With returns a context that also carries provider.
func With(ctx context.Context, provider Provider) context.Context {
	providers, _ := ctx.Value(key{}).([]Provider)

	return context.WithValue(ctx, key{}, append(providers[:len(providers):len(providers)], provider))
}

// Attributes returns the attributes of every provider in ctx. A provider
// added later wins over an earlier one.
func Attributes(ctx context.Context) map[string]any {
	if ctx == nil {
		return nil
	}

	providers, _ := ctx.Value(key{}).([]Provider)
	if len(providers) == 0 {
		return nil
	}

	attrs := map[string]any{}
	for _, provider := range providers {
		maps.Copy(attrs, provider())
	}

	return attrs
}
