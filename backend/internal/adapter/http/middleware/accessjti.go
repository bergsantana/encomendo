package middleware

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type accessJTIKey struct{}

// WithAccessJTI returns a copy of ctx that carries the jti of the access
// token that authenticated the request. RequireClient sets it, so a handler
// that must stop the caller's own token (Excluir minha conta) reads it from
// the verified token and never from the body.
func WithAccessJTI(ctx context.Context, jti shared.ID) context.Context {
	return context.WithValue(ctx, accessJTIKey{}, jti)
}

// AccessJTI returns the jti of the request's verified access token and
// whether authn put one in ctx.
func AccessJTI(ctx context.Context) (shared.ID, bool) {
	jti, ok := ctx.Value(accessJTIKey{}).(shared.ID)
	return jti, ok && !jti.IsZero()
}
