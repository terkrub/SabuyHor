package routes

import (
	"net/http"

	"sabuyhor/backend/controllers"
	"sabuyhor/backend/middleware"
)

type Dependencies struct {
	Health    *controllers.HealthController
	Auth      *controllers.AuthController
	Apartment *controllers.ApartmentController
	Credits   *controllers.CreditsController
	JWTSecret string
}

// Register builds the HTTP handler for all routes. Protected routes require
// a bearer token issued by the auth controller.
func Register(deps Dependencies) http.Handler {
	mux := http.NewServeMux()
	auth := middleware.RequireAuth(deps.JWTSecret)

	// Public
	mux.HandleFunc("GET /api/health", deps.Health.Health)
	mux.HandleFunc("GET /api/hello", deps.Health.Hello)
	mux.HandleFunc("POST /api/auth/register", deps.Auth.Register)
	mux.HandleFunc("POST /api/auth/login", deps.Auth.Login)

	// Protected
	protected := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, auth(h))
	}

	protected("GET /api/auth/me", deps.Auth.Me)

	protected("GET /api/apartments", deps.Apartment.List)
	protected("POST /api/apartments", deps.Apartment.Create)
	protected("GET /api/apartments/{id}", deps.Apartment.Get)
	protected("PUT /api/apartments/{id}", deps.Apartment.Update)
	protected("DELETE /api/apartments/{id}", deps.Apartment.Delete)

	protected("GET /api/credits", deps.Credits.Balance)
	protected("GET /api/credits/transactions", deps.Credits.History)
	protected("POST /api/credits/topup", deps.Credits.Topup)

	return mux
}
