package rest

import (
	"context"
)

// WithPrincipal returns a copy of the context holding the principal, the
// name of the client a middleware authenticated the request of, such as
// the subject of a token, read by [PrincipalOf]. It lets the other
// middlewares, such as a rate limiter, and the handlers tell the clients
// apart without depending on the middleware authenticating them. An empty
// principal stands for none. The principal has no source, as read by
// [PrincipalSourceOf]: use [WithPrincipalFrom] to tell it.
func WithPrincipal(
	ctx context.Context,
	principal string,
) context.Context {
	return WithPrincipalFrom(ctx, principal, "")
}

// WithPrincipalFrom returns a copy of the context holding the principal,
// as [WithPrincipal] does, along with its source, the kind of the
// middleware that authenticated it, such as
// [github.com/cjdias/flam-in-go/pkg/flam/rest/middlewares/apikey.PrincipalSource],
// read by [PrincipalSourceOf], so that a middleware trusting the
// principals of a source only, such as the authz middleware giving roles
// to the principals of the API keys, tells them apart from the principals
// of the same name of the other sources, such as the subjects of the
// tokens.
func WithPrincipalFrom(
	ctx context.Context,
	principal string,
	source string,
) context.Context {
	return context.WithValue(ctx, principalKey{}, principalValue{name: principal, source: source})
}

// PrincipalOf returns the principal held by the context, set by
// [WithPrincipal] or [WithPrincipalFrom], and whether it holds a
// non-empty one.
func PrincipalOf(
	ctx context.Context,
) (string, bool) {
	if ctx == nil {
		return "", false
	}
	principal, _ := ctx.Value(principalKey{}).(principalValue)
	return principal.name, principal.name != ""
}

// PrincipalSourceOf returns the source of the principal held by the
// context, set by [WithPrincipalFrom], empty when set by [WithPrincipal]
// or when the principal is empty, and whether it holds a non-empty
// principal.
func PrincipalSourceOf(
	ctx context.Context,
) (string, bool) {
	if ctx == nil {
		return "", false
	}
	principal, _ := ctx.Value(principalKey{}).(principalValue)
	if principal.name == "" {
		return "", false
	}
	return principal.source, true
}

// principalKey is the key of the principal in the context of the requests.
type principalKey struct{}

// principalValue is the principal held by the context of a request, along
// with its source.
type principalValue struct {
	name   string
	source string
}
