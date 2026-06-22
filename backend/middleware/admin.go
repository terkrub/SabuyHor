package middleware

import (
	"net/http"

	"sabuyhor/backend/helpers"
)

// RequireAdmin gates a route to the platform admin allowlist. It must wrap a
// handler that is ALSO behind RequireAuth (it reads the JWT claims from the
// context that RequireAuth populated). Non-admins get a 404-style 403 so the
// admin surface isn't enumerable.
func RequireAdmin(adminEmails string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := helpers.ClaimsFromContext(r.Context())
			if !ok || claims == nil || !helpers.IsPlatformAdmin(claims.Email, adminEmails) {
				helpers.WriteError(w, http.StatusForbidden, "ไม่มีสิทธิ์เข้าถึง", "forbidden")
				return
			}
			next.ServeHTTP(w, r.WithContext(r.Context()))
		})
	}
}
