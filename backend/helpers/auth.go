package helpers

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type ctxKey string

const contextKeyClaims ctxKey = "auth.claims"

// WithClaims returns a child context carrying the authenticated JWT claims.
func WithClaims(parent context.Context, c *JWTClaims) context.Context {
	return context.WithValue(parent, contextKeyClaims, c)
}

// ClaimsFromContext returns the JWT claims set by the auth middleware.
func ClaimsFromContext(ctx context.Context) (*JWTClaims, bool) {
	c, ok := ctx.Value(contextKeyClaims).(*JWTClaims)
	return c, ok
}

// CurrentUserID returns the authenticated user's MongoDB ObjectID.
func CurrentUserID(ctx context.Context) (bson.ObjectID, error) {
	claims, ok := ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return bson.ObjectID{}, errors.New("unauthenticated")
	}
	return bson.ObjectIDFromHex(claims.UserID)
}
