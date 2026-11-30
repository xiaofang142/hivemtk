// Package toolidentity carries the trusted caller identity in a context without
// depending on tooluse. Keeping the key here lets low-level packages (for example
// RAG retrieval) read the caller identity without importing tooluse, whose
// transitive imports would create an import cycle.
package toolidentity

import "context"

type callerIDKey struct{}

// WithCallerID attaches the already-normalized caller ID to ctx.
func WithCallerID(ctx context.Context, callerID string) context.Context {
	return context.WithValue(ctx, callerIDKey{}, callerID)
}

// CallerID returns the trusted caller ID, or "" when the context is unbound.
// An empty value must be treated as fail-closed by consumers guarding private data.
func CallerID(ctx context.Context) string {
	if v, ok := ctx.Value(callerIDKey{}).(string); ok {
		return v
	}
	return ""
}
