package routes

import (
	"net/http"

	"sabuyhor/backend/controllers"
	"sabuyhor/backend/middleware"
)

type Dependencies struct {
	Health       *controllers.HealthController
	Auth         *controllers.AuthController
	Apartment    *controllers.ApartmentController
	Credits      *controllers.CreditsController
	Room         *controllers.RoomController
	Finance      *controllers.FinanceController
	BillTemplate *controllers.BillTemplateController
	Bill         *controllers.BillController
	Reservation  *controllers.ReservationController
	MoveInBill   *controllers.MoveInBillController
	JWTSecret    string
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

	// Rooms are always addressed relative to the apartment they belong to
	// (path-scoped), so ownership is verified both by {apartmentId} and the
	// JWT owner_id before any write happens.
	protected("GET /api/apartments/{apartmentId}/rooms", deps.Room.List)
	protected("POST /api/apartments/{apartmentId}/rooms", deps.Room.Create)
	protected("POST /api/apartments/{apartmentId}/rooms/bulk", deps.Room.BulkCreate)
	protected("PUT /api/rooms/{id}", deps.Room.Update)
	protected("DELETE /api/rooms/{id}", deps.Room.Delete)

	// Finance ledger: apartment-scoped list/create, entry-scoped update/delete.
	protected("GET /api/finance/summary", deps.Finance.Summary)
	protected("GET /api/apartments/{apartmentId}/finance", deps.Finance.List)
	protected("POST /api/apartments/{apartmentId}/finance", deps.Finance.Create)
	protected("GET /api/apartments/{apartmentId}/finance/summary", deps.Finance.ApartmentSummary)
	protected("PUT /api/finance/{id}", deps.Finance.Update)
	protected("DELETE /api/finance/{id}", deps.Finance.Delete)

	// Bill template — per-apartment customisation for invoice generation.
	protected("GET /api/apartments/{apartmentId}/bill-template", deps.BillTemplate.Get)
	protected("PUT /api/apartments/{apartmentId}/bill-template", deps.BillTemplate.Upsert)
	protected("POST /api/apartments/{apartmentId}/bill-template/generate", deps.BillTemplate.GenerateBill)

	// Bills — persisted invoices with meter reading history.
	protected("GET /api/apartments/{apartmentId}/meter-readings", deps.Bill.GetMeterReadings)
	protected("POST /api/apartments/{apartmentId}/bills", deps.Bill.Create)
	protected("GET /api/apartments/{apartmentId}/bills", deps.Bill.List)
	protected("GET /api/bills/{id}", deps.Bill.Get)
	protected("PATCH /api/bills/{id}/status", deps.Bill.UpdateStatus)

	// Reservation template + reservation records (deposit receipts).
	protected("GET /api/apartments/{apartmentId}/reservation-template", deps.Reservation.GetTemplate)
	protected("PUT /api/apartments/{apartmentId}/reservation-template", deps.Reservation.UpsertTemplate)
	protected("POST /api/apartments/{apartmentId}/reservations", deps.Reservation.Create)
	protected("GET /api/apartments/{apartmentId}/reservations", deps.Reservation.List)
	protected("GET /api/apartments/{apartmentId}/reservations/active", deps.Reservation.ListActive)
	protected("PATCH /api/reservations/{id}/status", deps.Reservation.UpdateStatus)

	// Move-in bill template + records ("บิลแรกเข้า").
	protected("GET /api/apartments/{apartmentId}/move-in-template", deps.MoveInBill.GetTemplate)
	protected("PUT /api/apartments/{apartmentId}/move-in-template", deps.MoveInBill.UpsertTemplate)
	protected("POST /api/apartments/{apartmentId}/move-in-bills", deps.MoveInBill.Create)
	protected("GET /api/apartments/{apartmentId}/move-in-bills", deps.MoveInBill.List)
	protected("PATCH /api/move-in-bills/{id}/status", deps.MoveInBill.UpdateStatus)

	return mux
}

