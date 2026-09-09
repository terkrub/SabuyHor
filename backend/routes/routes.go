package routes

import (
	"net/http"

	"sabuyhor/backend/controllers"
	"sabuyhor/backend/middleware"
)

type Dependencies struct {
	Health             *controllers.HealthController
	Auth               *controllers.AuthController
	Apartment          *controllers.ApartmentController
	Credits            *controllers.CreditsController
	Topup              *controllers.TopupController
	Room               *controllers.RoomController
	Finance            *controllers.FinanceController
	BillTemplate       *controllers.BillTemplateController
	ApartmentProfile   *controllers.ApartmentProfileController
	Bill               *controllers.BillController
	Reservation        *controllers.ReservationController
	MoveInBill         *controllers.MoveInBillController
	MoveOutBill        *controllers.MoveOutBillController
	MoveOutRequest     *controllers.MoveOutRequestController
	DueDateRequest     *controllers.DueDateChangeRequestController
	MaintenanceRequest *controllers.MaintenanceRequestController
	LineSettings       *controllers.LineSettingsController
	LineUser           *controllers.LineUserController
	LineWebhook        *controllers.LineWebhookController
	BillShare          *controllers.PublicBillShareController
	BillAttachment     *controllers.PublicBillAttachmentController
	SlipTest           *controllers.SlipTestController
	SlipReview         *controllers.SlipReviewController
	// Sidebar badge counts (slip reviews + tenant requests) in one request.
	PendingCounts   *controllers.PendingCountsController
	ApartmentMember *controllers.ApartmentMemberController
	Admin           *controllers.AdminController
	Lease           *controllers.LeaseContractController
	PublicLease     *controllers.PublicLeaseController
	DocConvert      *controllers.DocConvertController
	ExternalMeter   *controllers.ExternalMeterController
	JWTSecret       string
	AdminPhones     string
}

// Register builds the HTTP handler for all routes. Protected routes require
// a bearer token issued by the auth controller.
func Register(deps Dependencies) http.Handler {
	mux := http.NewServeMux()
	auth := middleware.RequireAuth(deps.JWTSecret)
	// Platform-admin allowlist gate (ADMIN_PHONES). Shared by the /admin
	// back-office and the few owner-facing actions deemed too destructive
	// for general availability (delete-all-rooms).
	adminGate := middleware.RequireAdmin(deps.AdminPhones)

	// Public
	mux.HandleFunc("GET /api/health", deps.Health.Health)
	mux.HandleFunc("GET /api/hello", deps.Health.Hello)
	// Phone + OTP auth. Registration is two-step (request OTP → verify + create);
	// forgot-password mirrors it (request OTP → reset). Login is phone + password.
	mux.HandleFunc("POST /api/auth/register/request", deps.Auth.Register)
	mux.HandleFunc("POST /api/auth/register/verify", deps.Auth.RegisterVerify)
	mux.HandleFunc("POST /api/auth/login", deps.Auth.Login)
	mux.HandleFunc("POST /api/auth/password/request", deps.Auth.PasswordResetRequest)
	mux.HandleFunc("POST /api/auth/password/reset", deps.Auth.PasswordReset)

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
	protected("GET /api/credits/rates", deps.Credits.Rates)
	// Real, slip-verified credit top-up (packages + bonus, paid via bank transfer).
	if deps.Topup != nil {
		protected("GET /api/credits/topup-options", deps.Topup.Options)
		protected("GET /api/credits/topup-qr", deps.Topup.QR)
		protected("POST /api/credits/topup-slip", deps.Topup.SubmitSlip)
	}

	// Rooms are always addressed relative to the apartment they belong to
	// (path-scoped), so ownership is verified both by {apartmentId} and the
	// JWT owner_id before any write happens.
	protected("GET /api/apartments/{apartmentId}/rooms", deps.Room.List)
	protected("POST /api/apartments/{apartmentId}/rooms", deps.Room.Create)
	// Bulk wipe — PLATFORM ADMIN only (on top of the founding-owner and
	// retype-the-name checks inside the handler). Regular owners never get
	// this; the frontend hides the button for them too.
	mux.Handle("DELETE /api/apartments/{apartmentId}/rooms", auth(adminGate(http.HandlerFunc(deps.Room.DeleteAll))))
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
	if deps.ApartmentProfile != nil {
		protected("GET /api/apartments/{apartmentId}/profile", deps.ApartmentProfile.Get)
		protected("PUT /api/apartments/{apartmentId}/profile", deps.ApartmentProfile.Upsert)
	}
	protected("GET /api/apartments/{apartmentId}/bill-template", deps.BillTemplate.Get)
	protected("PUT /api/apartments/{apartmentId}/bill-template", deps.BillTemplate.Upsert)
	protected("POST /api/apartments/{apartmentId}/bill-template/generate", deps.BillTemplate.GenerateBill)

	// Bills — persisted invoices with meter reading history.
	protected("GET /api/apartments/{apartmentId}/meter-readings", deps.Bill.GetMeterReadings)
	protected("PUT /api/apartments/{apartmentId}/meter-readings", deps.Bill.SaveMeterReadings)
	// Server-side create-bill drafts (rent override + custom fees per room)
	// so what's typed on one device is there on the next.
	protected("GET /api/apartments/{apartmentId}/bill-drafts", deps.Bill.ListBillDrafts)
	protected("PUT /api/apartments/{apartmentId}/bill-drafts", deps.Bill.SaveBillDraft)

	// External digital-meter API. Key management is owner-facing (JWT);
	// the /api/external/v1/* endpoints authenticate with the per-apartment
	// API key INSIDE the controller (machine clients, no user session).
	if deps.ExternalMeter != nil {
		protected("GET /api/apartments/{apartmentId}/meter-api-key", deps.ExternalMeter.GetKey)
		protected("POST /api/apartments/{apartmentId}/meter-api-key", deps.ExternalMeter.GenerateKey)
		protected("DELETE /api/apartments/{apartmentId}/meter-api-key", deps.ExternalMeter.RevokeKey)
		mux.HandleFunc("GET /api/external/v1/me", deps.ExternalMeter.Me)
		mux.HandleFunc("GET /api/external/v1/rooms", deps.ExternalMeter.ListRooms)
		mux.HandleFunc("POST /api/external/v1/meter-readings", deps.ExternalMeter.SubmitReadings)
	}
	// Word → PDF conversion for the lease-agreement upload.
	protected("POST /api/apartments/{apartmentId}/convert-doc", deps.DocConvert.Convert)
	protected("POST /api/apartments/{apartmentId}/bills", deps.Bill.Create)
	protected("GET /api/apartments/{apartmentId}/bills", deps.Bill.List)
	protected("GET /api/apartments/{apartmentId}/bills/last-rent", deps.Bill.LastRent)
	protected("GET /api/bills/{id}", deps.Bill.Get)
	protected("PATCH /api/bills/{id}/status", deps.Bill.UpdateStatus)
	protected("PATCH /api/bills/{id}/due-date", deps.Bill.UpdateDueDate)
	protected("PATCH /api/bills/{id}/waive-penalty", deps.Bill.WaivePenalty)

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

	// Move-out settlement bills — creating one completes a move-out: it
	// records the deposit settlement, clears the room and sweeps the old
	// tenant's LINE binding.
	protected("POST /api/apartments/{apartmentId}/move-out-bills", deps.MoveOutBill.Create)
	protected("GET /api/apartments/{apartmentId}/move-out-bills", deps.MoveOutBill.List)
	protected("GET /api/apartments/{apartmentId}/move-out-bills/prefill", deps.MoveOutBill.Prefill)
	// Server-side auto-save of the move-out modal (survives mobile tab kills).
	protected("GET /api/apartments/{apartmentId}/move-out-bills/draft", deps.MoveOutBill.GetDraft)
	protected("PUT /api/apartments/{apartmentId}/move-out-bills/draft", deps.MoveOutBill.SaveDraft)
	protected("DELETE /api/apartments/{apartmentId}/move-out-bills/draft", deps.MoveOutBill.DeleteDraft)
	protected("PATCH /api/move-out-bills/{id}/status", deps.MoveOutBill.UpdateStatus)

	// Lease contracts (สัญญาเช่า) — per-apartment template + issued contracts
	// with e-signature. The tenant-facing signing flow lives on the PUBLIC
	// routes below; sending the sign link via LINE is under LineUser.
	if deps.Lease != nil {
		protected("GET /api/apartments/{apartmentId}/lease-template", deps.Lease.GetTemplate)
		protected("PUT /api/apartments/{apartmentId}/lease-template", deps.Lease.UpsertTemplate)
		protected("POST /api/apartments/{apartmentId}/lease-contracts", deps.Lease.Create)
		protected("GET /api/apartments/{apartmentId}/lease-contracts", deps.Lease.List)
		protected("GET /api/lease-contracts/{id}", deps.Lease.Get)
		protected("PATCH /api/lease-contracts/{id}/status", deps.Lease.UpdateStatus)
		protected("GET /api/lease-contracts/{id}/share-link", deps.Lease.ShareLink)
		protected("POST /api/lease-contracts/{id}/send-line", deps.LineUser.SendLeaseContract)
	}

	// Move-out approval queue — tenant-initiated via the LINE AI assistant,
	// owner approves/rejects here.
	protected("GET /api/apartments/{apartmentId}/move-out-requests", deps.MoveOutRequest.List)
	protected("PATCH /api/move-out-requests/{id}/status", deps.MoveOutRequest.UpdateStatus)

	// Due-date change queue — tenant asks (via LINE AI) to move this month's
	// bill due date; approving rewrites the bill's due date.
	if deps.DueDateRequest != nil {
		protected("GET /api/apartments/{apartmentId}/due-date-requests", deps.DueDateRequest.List)
		protected("PATCH /api/due-date-requests/{id}/status", deps.DueDateRequest.UpdateStatus)
	}

	// Maintenance / repair queue — tenant-initiated via the LINE AI assistant
	// (with optional photos), owner works the status here.
	if deps.MaintenanceRequest != nil {
		protected("GET /api/apartments/{apartmentId}/maintenance-requests", deps.MaintenanceRequest.List)
		protected("PATCH /api/maintenance-requests/{id}/status", deps.MaintenanceRequest.UpdateStatus)
		protected("GET /api/maintenance-requests/{id}/images", deps.MaintenanceRequest.ListImages)
		protected("GET /api/maintenance-requests/{id}/images/{attId}", deps.MaintenanceRequest.Image)
	}

	// LINE channel settings (per apartment).
	protected("GET /api/apartments/{apartmentId}/line-settings", deps.LineSettings.Get)
	protected("PUT /api/apartments/{apartmentId}/line-settings", deps.LineSettings.Upsert)
	protected("POST /api/apartments/{apartmentId}/line-settings/test", deps.LineSettings.Test)

	// LINE users + room linking.
	protected("GET /api/apartments/{apartmentId}/line-users", deps.LineUser.List)
	protected("DELETE /api/apartments/{apartmentId}/line-users/{id}/link", deps.LineUser.Unlink)
	protected("POST /api/apartments/{apartmentId}/line-users/{id}/pause-ai", deps.LineUser.PauseAI)
	protected("DELETE /api/apartments/{apartmentId}/line-users/{id}/pause-ai", deps.LineUser.ResumeAI)
	protected("POST /api/apartments/{apartmentId}/rooms/{roomId}/line-link-code", deps.LineUser.GenerateLinkCode)
	protected("POST /api/apartments/{apartmentId}/owner-line-link-code", deps.LineUser.GenerateOwnerLinkCode)
	protected("POST /api/apartments/{apartmentId}/line-broadcast", deps.LineUser.Broadcast)

	// Send bills to a tenant's LINE — recipient is derived server-side from
	// billId → roomId → linked LINE user.
	protected("POST /api/bills/{billId}/send-line", deps.LineUser.SendMonthlyBill)
	protected("POST /api/move-in-bills/{billId}/send-line", deps.LineUser.SendMoveInBill)
	protected("POST /api/move-out-bills/{billId}/send-line", deps.LineUser.SendMoveOutBill)

	// Owner-side slip verification dry-run — runs the full pipeline
	// against an uploaded image without persisting / marking bills paid.
	if deps.SlipTest != nil {
		protected("POST /api/apartments/{apartmentId}/slip-test", deps.SlipTest.Test)
	}

	// Manual slip-approval queue — slips the auto-verify pipeline couldn't
	// settle land here for the owner to review (image), approve (mark bills
	// paid), or reject.
	if deps.SlipReview != nil {
		protected("GET /api/apartments/{apartmentId}/slip-reviews", deps.SlipReview.List)
		protected("GET /api/apartments/{apartmentId}/slip-reviews/{id}/image", deps.SlipReview.Image)
		protected("POST /api/slip-reviews/{id}/approve", deps.SlipReview.Approve)
		if deps.PendingCounts != nil {
			protected("GET /api/apartments/{apartmentId}/pending-counts", deps.PendingCounts.Get)
		}
		protected("POST /api/slip-reviews/{id}/reject", deps.SlipReview.Reject)
		// Clears an already-handled slip out of the queue without notifying
		// the tenant (see SlipReviewController.Close).
		protected("POST /api/slip-reviews/{id}/close", deps.SlipReview.Close)
	}

	// Apartment members (multi-user access). Role-gated inside each
	// handler — list visible to all members, mutations gated by Owner
	// or CoOwner depending on the target role.
	if deps.ApartmentMember != nil {
		protected("GET /api/apartments/{apartmentId}/members", deps.ApartmentMember.List)
		protected("POST /api/apartments/{apartmentId}/members", deps.ApartmentMember.Add)
		protected("PATCH /api/apartments/{apartmentId}/members/{memberId}", deps.ApartmentMember.UpdateRole)
		protected("DELETE /api/apartments/{apartmentId}/members/{memberId}", deps.ApartmentMember.Remove)
	}

	// Platform admin back-office — behind RequireAuth AND the admin allowlist.
	if deps.Admin != nil {
		admin := func(pattern string, h http.HandlerFunc) {
			mux.Handle(pattern, auth(adminGate(h)))
		}
		admin("GET /api/admin/overview", deps.Admin.Overview)
		admin("GET /api/admin/users", deps.Admin.ListUsers)
		admin("GET /api/admin/users/{id}", deps.Admin.GetUser)
		admin("POST /api/admin/users/{id}/credits", deps.Admin.AdjustCredits)
		admin("GET /api/admin/config", deps.Admin.GetConfig)
		admin("PUT /api/admin/config", deps.Admin.UpdateConfig)
	}

	// PUBLIC routes (no JWT) — auth comes from per-request signature/token.
	mux.HandleFunc("POST /api/line/webhook/{apartmentId}", deps.LineWebhook.Handle)
	mux.HandleFunc("GET /api/public/bills/{token}", deps.BillShare.Handle)
	mux.HandleFunc("GET /api/public/bill-attachments/{tokenWithExt}", deps.BillAttachment.Handle)
	if deps.PublicLease != nil {
		mux.HandleFunc("GET /api/public/lease-contracts/{token}", deps.PublicLease.Get)
		mux.HandleFunc("POST /api/public/lease-contracts/{token}/sign", deps.PublicLease.Sign)
	}

	return mux
}
