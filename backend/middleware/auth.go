package middleware

import (
	"net/http"
	"strings"

	"sabuyhor/backend/helpers"
)

func RequireAuth(secret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			parts := strings.SplitN(auth, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
				helpers.WriteError(w, http.StatusUnauthorized, "missing bearer token", "unauthorized")
				return
			}
			claims, err := helpers.ParseJWT(parts[1], secret)
			if err != nil {
				helpers.WriteError(w, http.StatusUnauthorized, "invalid or expired token", "unauthorized")
				return
			}
			ctx := helpers.WithClaims(r.Context(), claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
