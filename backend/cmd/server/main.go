package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"sabuyhor/backend/config"
	"sabuyhor/backend/controllers"
	"sabuyhor/backend/database"
	"sabuyhor/backend/helpers"
	"sabuyhor/backend/middleware"
	"sabuyhor/backend/repositories"
	"sabuyhor/backend/routes"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	log.Printf("config: env=%s", cfg.Environment)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mongo, err := database.Connect(ctx, cfg.DBURI, cfg.DBName)
	if err != nil {
		log.Fatalf("mongo: %v", err)
	}
	defer func() {
		shutdownCtx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		_ = mongo.Close(shutdownCtx)
	}()

	userRepo := repositories.NewUserRepository(mongo.Database)
	apartmentRepo := repositories.NewApartmentRepository(mongo.Database)
	creditsTxRepo := repositories.NewCreditTransactionRepository(mongo.Database)
	serviceConfigRepo := repositories.NewServiceConfigRepository(mongo.Database)
	otpChallengeRepo := repositories.NewOTPChallengeRepository(mongo.Database)
	roomRepo := repositories.NewRoomRepository(mongo.Database)
	financeRepo := repositories.NewFinanceRepository(mongo.Database)
	billTemplateRepo := repositories.NewBillTemplateRepository(mongo.Database)
	meterReadingRepo := repositories.NewMeterReadingRepository(mongo.Database)
	billRepo := repositories.NewBillRepository(mongo.Database)
	reservationTemplateRepo := repositories.NewReservationTemplateRepository(mongo.Database)
	reservationRepo := repositories.NewReservationRepository(mongo.Database)
	moveInTemplateRepo := repositories.NewMoveInTemplateRepository(mongo.Database)
	apartmentProfileRepo := repositories.NewApartmentProfileRepository(mongo.Database)
	moveInBillRepo := repositories.NewMoveInBillRepository(mongo.Database)
	// Content-addressed store that dedups bill/move-in/reservation logos out of
	// each snapshot — wired into the three repos (hydrate-on-read) and their
	// controllers (dedup-on-write) below.
	billAssetRepo := repositories.NewBillAssetRepository(mongo.Database)
	billRepo.Assets = billAssetRepo
	moveInBillRepo.Assets = billAssetRepo
	reservationRepo.Assets = billAssetRepo
	moveOutBillRepo := repositories.NewMoveOutBillRepository(mongo.Database)
	moveOutBillRepo.Assets = billAssetRepo
	moveOutDraftRepo := repositories.NewMoveOutDraftRepository(mongo.Database)
	// Lease contracts (สัญญาเช่า): template + issued contracts + reminder ledger.
	leaseTemplateRepo := repositories.NewLeaseTemplateRepository(mongo.Database)
	leaseContractRepo := repositories.NewLeaseContractRepository(mongo.Database)
	leaseContractRepo.Assets = billAssetRepo
	leaseReminderRepo := repositories.NewLeaseReminderRepository(mongo.Database)
	lineSettingsRepo := repositories.NewApartmentLineSettingsRepository(mongo.Database)
	lineUserRepo := repositories.NewApartmentLineUserRepository(mongo.Database)
	lineLinkCodeRepo := repositories.NewRoomLineLinkCodeRepository(mongo.Database)
	lineWebhookEventRepo := repositories.NewLineWebhookEventRepository(mongo.Database)
	lineChatMessageRepo := repositories.NewLineChatMessageRepository(mongo.Database)
	moveOutRequestRepo := repositories.NewMoveOutRequestRepository(mongo.Database)
	dueDateRequestRepo := repositories.NewDueDateChangeRequestRepository(mongo.Database)
	maintenanceRequestRepo := repositories.NewMaintenanceRequestRepository(mongo.Database)
	maintenanceAttachmentRepo := repositories.NewMaintenanceAttachmentRepository(mongo.Database)
	billAttachmentRepo := repositories.NewBillAttachmentRepository(mongo.Database)
	slipVerificationRepo := repositories.NewSlipVerificationRepository(mongo.Database)
	apartmentMemberRepo := repositories.NewApartmentMemberRepository(mongo.Database)
	billReminderRepo := repositories.NewBillReminderRepository(mongo.Database)

	if err := userRepo.EnsureIndexes(ctx); err != nil {
		// FATAL: the unique phone index is the backstop that prevents duplicate
		// accounts + double free-credit grants under a register race (the in-app
		// FindByPhone recheck is not atomic). Booting without it is unsafe.
		log.Fatalf("user indexes: %v", err)
	}
	if err := apartmentRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create apartment indexes: %v", err)
	}
	if err := creditsTxRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create credit_transactions indexes: %v", err)
	}
	if err := otpChallengeRepo.EnsureIndexes(ctx); err != nil {
		log.Fatalf("otp challenge indexes: %v", err)
	}
	if err := serviceConfigRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create service_config indexes: %v", err)
	}
	if err := serviceConfigRepo.EnsureSeed(ctx); err != nil {
		log.Printf("warning: cannot seed service_config: %v", err)
	}
	if err := roomRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create room indexes: %v", err)
	}
	if err := financeRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create finance indexes: %v", err)
	}
	if err := billTemplateRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bill_template indexes: %v", err)
	}
	if err := meterReadingRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create meter_readings indexes: %v", err)
	}
	if err := billRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bills indexes: %v", err)
	}
	if err := reservationTemplateRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create reservation_template indexes: %v", err)
	}
	if err := apartmentProfileRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create apartment_profile indexes: %v", err)
	}
	// One-time (idempotent) backfill: extract the shared identity+payment fields
	// out of the per-apartment templates into the shared profile, and clear them on
	// the templates so they inherit it. Skips apartments already migrated.
	if n, err := migrateApartmentProfiles(ctx, mongo.Database); err != nil {
		log.Printf("warning: apartment-profile migration: %v", err)
	} else if n > 0 {
		log.Printf("apartment-profile migration: backfilled %d apartment profile(s)", n)
	}
	// Idempotent repair: auto-verified slips used to close a bill without
	// syncing its ledger entry, leaving it "pending" behind a paid bill.
	if n, err := repairPaidBillFinanceEntries(ctx, mongo.Database); err != nil {
		log.Printf("warning: finance-entry repair: %v", err)
	} else if n > 0 {
		log.Printf("finance-entry repair: marked %d ledger entry(s) paid to match their bill", n)
	}
	// One-shot repair: move-in used to occupy a room without resyncing the
	// apartment's counters, so occupancy read 0% on fully-tenanted buildings.
	if n, err := repairApartmentRoomCounts(ctx, mongo.Database); err != nil {
		log.Printf("warning: room-count repair: %v", err)
	} else if n > 0 {
		log.Printf("room-count repair: recomputed occupancy for %d apartment(s)", n)
	}
	// One-shot repair: bills used to fall due on dueDay of period+1 ("Aug bill
	// due 5 Sep"); pending bills get their due MONTH pulled back to the period
	// month (day preserved — admins/tenants may have negotiated it).
	if n, err := repairBillDueMonths(ctx, mongo.Database, time.Now()); err != nil {
		log.Printf("warning: due-date repair: %v", err)
	} else if n > 0 {
		log.Printf("due-date repair: pulled %d pending bill(s) back to the period month", n)
	}
	if err := reservationRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create reservation indexes: %v", err)
	}
	if err := moveInTemplateRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_in_template indexes: %v", err)
	}
	if err := moveOutBillRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_out_bill indexes: %v", err)
	}
	if err := moveOutDraftRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_out_draft indexes: %v", err)
	}
	if err := moveInBillRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_in_bill indexes: %v", err)
	}
	if err := lineSettingsRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create line_settings indexes: %v", err)
	}
	if err := lineUserRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create line_user indexes: %v", err)
	}
	if err := lineLinkCodeRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create line_link_code indexes: %v", err)
	}
	if err := lineWebhookEventRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create line_webhook_event indexes: %v", err)
	}
	if err := lineChatMessageRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create line_chat_message indexes: %v", err)
	}
	if err := moveOutRequestRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_out_request indexes: %v", err)
	}
	if err := maintenanceRequestRepo.EnsureIndexes(ctx); err != nil {
		log.Fatalf("ensure maintenance_requests indexes: %v", err)
	}
	if err := maintenanceAttachmentRepo.EnsureIndexes(ctx); err != nil {
		log.Fatalf("ensure maintenance_attachments indexes: %v", err)
	}
	if err := dueDateRequestRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create due_date_change_request indexes: %v", err)
	}
	if err := billAttachmentRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bill_attachment indexes: %v", err)
	}
	if err := slipVerificationRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create slip_verification indexes: %v", err)
	}
	if err := apartmentMemberRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create apartment_member indexes: %v", err)
	}
	if err := billReminderRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bill_reminder indexes: %v", err)
	}
	if err := leaseTemplateRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create lease_template indexes: %v", err)
	}
	if err := leaseContractRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create lease_contract indexes: %v", err)
	}
	if err := leaseReminderRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create lease_reminder indexes: %v", err)
	}
	externalAPIKeyRepo := repositories.NewExternalAPIKeyRepository(mongo.Database)
	if err := externalAPIKeyRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create external_api_key indexes: %v", err)
	}
	billDraftRepo := repositories.NewBillDraftRepository(mongo.Database)
	if err := billDraftRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bill_draft indexes: %v", err)
	}

	healthCtrl := controllers.NewHealthController("sabaihor-backend", "0.1.0")
	// SMS OTP provider (Boost). In OTP dev mode it bypasses the network and
	// accepts a fixed code — for local/dev only; never in real production.
	smsClient := helpers.NewBoostSMSClient(cfg.BoostSMSAPIKey, cfg.BoostSMSBaseURL, cfg.OTPDevMode)
	switch {
	case cfg.OTPDevMode:
		log.Printf("OTP DEV MODE enabled — fixed code, no SMS sent (do NOT use in production)")
	case cfg.BoostSMSAPIKey != "":
		log.Printf("OTP via Boost SMS enabled (%s)", cfg.BoostSMSBaseURL)
	default:
		log.Printf("WARNING: OTP not configured — set BOOST_SMS_API_KEY (or OTP_DEV_MODE=true for dev); register/reset will fail")
	}

	authCtrl := controllers.NewAuthController(userRepo, creditsTxRepo, cfg.JWTSecret, cfg.JWTTTL, cfg.StarterCredits)
	authCtrl.AdminPhones = cfg.AdminPhones
	authCtrl.OTP = otpChallengeRepo
	authCtrl.SMS = smsClient
	// OTP abuse guards: per-IP (10-min window) + a global per-minute SMS-budget
	// circuit-breaker. Both tunable via env; 0 disables.
	authCtrl.IPLimiter = helpers.NewKeyedLimiter(cfg.OTPMaxPerIP, 10*time.Minute)
	authCtrl.GlobalLimiter = helpers.NewKeyedLimiter(cfg.OTPMaxPerMinGlobal, time.Minute)
	// The admin-editable free-credit policy (amount + validity) drives the sign-up
	// bonus; StarterCredits above is only the fallback when the config is missing.
	authCtrl.ServiceCfg = serviceConfigRepo
	// Chokepoint authz helper — single source of truth for "can this
	// user touch this apartment?". Wired into every apartment-scoped
	// controller below as Phase 2 lands.
	apartmentAuthz := helpers.NewApartmentAuthz(apartmentRepo, apartmentMemberRepo)

	apartmentCtrl := controllers.NewApartmentController(apartmentRepo, roomRepo, financeRepo, billTemplateRepo)
	// Multi-user support: when these two are populated, List/Get return
	// owned + member-of apartments and surface myRole on each row. Left
	// nil during the legacy single-owner-only fallback path.
	apartmentCtrl.Members = apartmentMemberRepo
	apartmentCtrl.Authz = apartmentAuthz
	// Owner credit balance stamped onto Get responses (the wallet bills
	// are charged to) so co-owners/managers see/gate on the right number.
	apartmentCtrl.Users = userRepo
	// Full-cascade repos wired so apartment delete sweeps every child
	// collection — no orphans left behind. All optional; missing ones
	// log a warning during cascade and continue.
	apartmentCtrl.Bills = billRepo
	apartmentCtrl.MoveInBills = moveInBillRepo
	apartmentCtrl.MoveOutBills = moveOutBillRepo
	apartmentCtrl.MoveOutDrafts = moveOutDraftRepo
	apartmentCtrl.Reservations = reservationRepo
	apartmentCtrl.Meters = meterReadingRepo
	apartmentCtrl.MoveInTemplates = moveInTemplateRepo
	apartmentCtrl.ReservationTemplates = reservationTemplateRepo
	apartmentCtrl.LineSettings = lineSettingsRepo
	apartmentCtrl.LineUsers = lineUserRepo
	apartmentCtrl.LineLinkCodes = lineLinkCodeRepo
	apartmentCtrl.BillAttachments = billAttachmentRepo
	apartmentCtrl.MoveOutRequests = moveOutRequestRepo
	apartmentCtrl.MaintenanceRequests = maintenanceRequestRepo
	apartmentCtrl.MaintenanceAttachments = maintenanceAttachmentRepo
	apartmentCtrl.BillReminders = billReminderRepo
	apartmentCtrl.DueDateRequests = dueDateRequestRepo
	apartmentCtrl.SlipVerifications = slipVerificationRepo
	apartmentCtrl.LeaseTemplates = leaseTemplateRepo
	apartmentCtrl.LeaseContracts = leaseContractRepo
	apartmentCtrl.LeaseReminders = leaseReminderRepo
	apartmentCtrl.ApartmentProfiles = apartmentProfileRepo
	apartmentCtrl.ExternalAPIKeys = externalAPIKeyRepo
	apartmentCtrl.BillDrafts = billDraftRepo

	apartmentMemberCtrl := controllers.NewApartmentMemberController(apartmentAuthz, userRepo, apartmentMemberRepo)
	creditsCtrl := controllers.NewCreditsController(userRepo, creditsTxRepo)
	creditsCtrl.ServiceCfg = serviceConfigRepo

	// Slip-verified credit top-up — packages + receiving account live in the
	// topup_config collection (seeded once, then operator-editable). Verifies
	// via the same EasySlip pipeline as rental slips.
	topupConfigRepo := repositories.NewTopupConfigRepository(mongo.Database)
	if err := topupConfigRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create topup_config indexes: %v", err)
	}
	if err := topupConfigRepo.EnsureSeed(ctx); err != nil {
		log.Printf("warning: cannot seed topup_config: %v", err)
	}
	var topupEasySlip *helpers.EasySlipClient
	if cfg.EasySlipAPIKey != "" {
		topupEasySlip = helpers.NewEasySlipClient(cfg.EasySlipAPIKey, cfg.EasySlipBaseURL)
	}
	topupCtrl := &controllers.TopupController{
		Accounts:  userRepo,
		CreditsTx: creditsTxRepo,
		Config:    topupConfigRepo,
		EasySlip:  topupEasySlip,
	}
	roomCtrl := controllers.NewRoomController(roomRepo, apartmentRepo)
	// Optional deps for the tenant-turnover sweep: when set, changing
	// a room's tenant_name unlinks the old tenant's LINE binding and
	// deletes the old 6-digit code.
	roomCtrl.LineUsers = lineUserRepo
	roomCtrl.LinkCodes = lineLinkCodeRepo
	// Move-in SMS: a new tenant phone on a room triggers a text with the
	// room's 6-digit LINE link code (best-effort, detached).
	lineCodeSMS := &controllers.LineCodeSMS{
		SMS:          smsClient,
		Sender:       cfg.BoostSMSSender,
		LineSettings: lineSettingsRepo,
		Codes:        lineLinkCodeRepo,
	}
	roomCtrl.CodeSMS = lineCodeSMS
	if smsClient.Enabled() {
		log.Printf("line-code SMS on move-in enabled (sender=%s)", cfg.BoostSMSSender)
	}
	// Multi-user authz chokepoint — Members + CoOwners can act on rooms.
	roomCtrl.Authz = apartmentAuthz
	roomCtrl.Drafts = billDraftRepo
	financeCtrl := controllers.NewFinanceController(financeRepo, apartmentRepo, roomRepo)
	// Multi-user authz chokepoint — Members + CoOwners can manage finance entries.
	financeCtrl.Authz = apartmentAuthz
	apartmentProfileCtrl := controllers.NewApartmentProfileController(apartmentProfileRepo, apartmentRepo)
	apartmentProfileCtrl.Authz = apartmentAuthz
	billTemplateCtrl := controllers.NewBillTemplateController(billTemplateRepo, apartmentRepo)
	// Multi-user authz chokepoint — Members + CoOwners can edit the bill template.
	billTemplateCtrl.Authz = apartmentAuthz
	billCtrl := controllers.NewBillController(billRepo, meterReadingRepo, billTemplateRepo, financeRepo, apartmentRepo, roomRepo)
	// Multi-user authz chokepoint — Members + CoOwners can act on bills.
	billCtrl.Authz = apartmentAuthz
	billCtrl.Profiles = apartmentProfileRepo
	billCtrl.Drafts = billDraftRepo
	// Manual due-date edits push a courtesy LINE message to the tenant.
	billCtrl.LineSettings = lineSettingsRepo
	billCtrl.LineUsers = lineUserRepo
	// Credit charge on fresh bill creation (owner's pool; rate from service config).
	billCtrl.Users = userRepo
	billCtrl.CreditsTx = creditsTxRepo
	billCtrl.ServiceCfg = serviceConfigRepo
	billCtrl.BillAssets = billAssetRepo
	reservationCtrl := controllers.NewReservationController(reservationTemplateRepo, reservationRepo, financeRepo, apartmentRepo, roomRepo)
	// Multi-user authz chokepoint — Members + CoOwners can manage reservations.
	reservationCtrl.Authz = apartmentAuthz
	reservationCtrl.BillAssets = billAssetRepo
	reservationCtrl.Profiles = apartmentProfileRepo
	moveInBillCtrl := controllers.NewMoveInBillController(moveInTemplateRepo, moveInBillRepo, reservationRepo, meterReadingRepo, financeRepo, apartmentRepo, roomRepo)
	// Multi-user authz chokepoint — Members + CoOwners can manage move-in
	// templates and bills.
	moveInBillCtrl.Authz = apartmentAuthz
	moveInBillCtrl.BillAssets = billAssetRepo
	moveInBillCtrl.Profiles = apartmentProfileRepo
	moveInBillCtrl.CodeSMS = lineCodeSMS
	moveInBillCtrl.LineUsers = lineUserRepo
	moveInBillCtrl.LinkCodes = lineLinkCodeRepo
	moveOutBillCtrl := controllers.NewMoveOutBillController(moveOutBillRepo, roomRepo, apartmentRepo, financeRepo)
	// Multi-user authz chokepoint — Members + CoOwners can settle move-outs.
	moveOutBillCtrl.Authz = apartmentAuthz
	moveOutBillCtrl.BillAssets = billAssetRepo
	moveOutBillCtrl.Templates = moveInTemplateRepo
	moveOutBillCtrl.Profiles = apartmentProfileRepo
	moveOutBillCtrl.MoveOutRequests = moveOutRequestRepo
	moveOutBillCtrl.LineUsers = lineUserRepo
	moveOutBillCtrl.BillTemplates = billTemplateRepo
	moveOutBillCtrl.Meters = meterReadingRepo
	moveOutBillCtrl.Drafts = moveOutDraftRepo
	lineSettingsCtrl := controllers.NewLineSettingsController(lineSettingsRepo, apartmentRepo, cfg.PublicBaseURL)
	lineSettingsCtrl.Authz = apartmentAuthz
	lineUserCtrl := controllers.NewLineUserController(lineSettingsRepo, lineUserRepo, lineLinkCodeRepo, billAttachmentRepo, apartmentRepo, roomRepo, billRepo, moveInBillRepo, cfg.JWTSecret, cfg.PublicBaseURL)
	// Multi-user authz chokepoint — Members + CoOwners can manage LINE
	// users, broadcast, and send bills via LINE.
	lineUserCtrl.Authz = apartmentAuthz
	// Credit charge on sending a bill to LINE (1 credit, or 2 with slip auto-verify).
	lineUserCtrl.Templates = billTemplateRepo
	lineUserCtrl.Accounts = userRepo
	lineUserCtrl.CreditsTx = creditsTxRepo
	lineUserCtrl.ServiceCfg = serviceConfigRepo
	// Lease-contract signing links go out through the LINE controller
	// (owner-picked recipient; sending is free — no credit charge).
	lineUserCtrl.LeaseContracts = leaseContractRepo
	// Move-out settlements are sent to the LINE identity snapshotted on the
	// bill (the room's link is gone by then).
	lineUserCtrl.MoveOutBill = moveOutBillRepo

	// Lease contracts (สัญญาเช่า) — template + issue + e-sign flow.
	leaseCtrl := controllers.NewLeaseContractController(
		leaseTemplateRepo, leaseContractRepo, apartmentRepo, roomRepo,
		cfg.JWTSecret, cfg.PublicBaseURL)
	leaseCtrl.Authz = apartmentAuthz
	leaseCtrl.BillAssets = billAssetRepo
	leaseCtrl.Profiles = apartmentProfileRepo
	publicLeaseCtrl := controllers.NewPublicLeaseController(
		leaseContractRepo, lineSettingsRepo, cfg.JWTSecret)

	// Optional: wire up the LLM-powered LINE AI assistant. When
	// LLM_API_KEY is unset the handler is nil and the webhook falls back
	// to its original "please type a 6-digit code" reply for free-text
	// messages (or just ignores them per apartment opt-in).
	//
	// Default provider is Typhoon (Thai-tuned, free tier). Switch to any
	// OpenAI-compatible provider via LLM_BASE_URL + LLM_MODEL.
	var lineAIHandler *controllers.LineAIHandler
	if cfg.LLMAPIKey != "" {
		lineAIHandler = &controllers.LineAIHandler{
			LLM:               helpers.NewLLMClient(cfg.LLMAPIKey, cfg.LLMBaseURL, cfg.LLMModel),
			Users:             lineUserRepo,
			Rooms:             roomRepo,
			Bills:             billRepo,
			Apartments:        apartmentRepo,
			Memory:            lineChatMessageRepo,
			MoveOuts:          moveOutRequestRepo,
			DueDateRequests:   dueDateRequestRepo,
			Maintenance:       maintenanceRequestRepo,
			MaintenanceImages: maintenanceAttachmentRepo,
			LineSettings:      lineSettingsRepo,
			BillTemplate:      billTemplateRepo,
			// send_my_bill: push the real bill bubble + QR + link when a
			// tenant asks for their bill.
			Attachments: billAttachmentRepo,
			JWTSecret:   cfg.JWTSecret,
			BaseURL:     cfg.PublicBaseURL,
		}
		log.Printf("line ai assistant enabled (model=%s base=%s)", cfg.LLMModel, cfg.LLMBaseURL)
	}

	moveOutRequestCtrl := controllers.NewMoveOutRequestController(moveOutRequestRepo, apartmentRepo, roomRepo, lineSettingsRepo)
	// Multi-user authz chokepoint — Members + CoOwners can list / approve.
	moveOutRequestCtrl.Authz = apartmentAuthz

	// Maintenance / repair queue — tenant-initiated via LINE AI (with photos).
	maintenanceRequestCtrl := controllers.NewMaintenanceRequestController(
		maintenanceRequestRepo, maintenanceAttachmentRepo, apartmentRepo, lineSettingsRepo)
	maintenanceRequestCtrl.Authz = apartmentAuthz

	// Due-date change requests — approving rewrites the bill's due date.
	dueDateRequestCtrl := controllers.NewDueDateChangeRequestController(
		dueDateRequestRepo, apartmentRepo, billRepo, lineSettingsRepo)
	dueDateRequestCtrl.Authz = apartmentAuthz

	// Slip verifier — only wired when an EasySlip key is configured.
	// Without one, image events fall back to the simple ack+pause path.
	var slipVerifier *controllers.SlipVerifier
	if cfg.EasySlipAPIKey != "" {
		slipVerifier = &controllers.SlipVerifier{
			EasySlip:      helpers.NewEasySlipClient(cfg.EasySlipAPIKey, cfg.EasySlipBaseURL),
			Bills:         billRepo,
			BillTemplates: billTemplateRepo,
			Slips:         slipVerificationRepo,
			Users:         lineUserRepo,
			Settings:      lineSettingsRepo,
			Profiles:      apartmentProfileRepo,
			Finance:       financeRepo,
			Apartments:    apartmentRepo,
		}
		log.Printf("slip verifier enabled (base=%s)", cfg.EasySlipBaseURL)
	}

	lineWebhookCtrl := controllers.NewLineWebhookController(lineSettingsRepo, lineUserRepo, lineLinkCodeRepo, lineWebhookEventRepo, lineAIHandler, slipVerifier)
	// Non-slip inbound photos become maintenance request attachments.
	lineWebhookCtrl.Maintenance = maintenanceRequestRepo
	lineWebhookCtrl.MaintenanceImages = maintenanceAttachmentRepo
	var slipTestCtrl *controllers.SlipTestController
	if slipVerifier != nil {
		slipTestCtrl = controllers.NewSlipTestController(slipVerifier)
		// Multi-user authz chokepoint — all three roles can run a dry-run slip test.
		slipTestCtrl.Authz = apartmentAuthz
	}
	// Manual slip-approval queue — works on the stored slip_verifications
	// regardless of whether EasySlip is configured (the list is just empty
	// when auto-verify never ran). Members + CoOwners can review.
	slipReviewCtrl := controllers.NewSlipReviewController(
		slipVerificationRepo, billRepo, financeRepo, roomRepo, lineSettingsRepo, apartmentRepo)
	slipReviewCtrl.Authz = apartmentAuthz

	// Sidebar badge counts — one request instead of loading four queues, so the
	// owner can SEE that slips / tenant requests are waiting without opening
	// each page on a hunch.
	pendingCountsCtrl := controllers.NewPendingCountsController(
		slipVerificationRepo, moveOutRequestRepo, dueDateRequestRepo, maintenanceRequestRepo)
	pendingCountsCtrl.Authz = apartmentAuthz

	billShareCtrl := controllers.NewPublicBillShareController(billRepo, moveInBillRepo, cfg.JWTSecret, apartmentRepo)
	billShareCtrl.MoveOutBill = moveOutBillRepo
	billAttachmentCtrl := controllers.NewPublicBillAttachmentController(billAttachmentRepo, cfg.JWTSecret)

	// Platform admin back-office (gated by the ADMIN_PHONES allowlist).
	adminCtrl := &controllers.AdminController{
		Users:       userRepo,
		CreditsTx:   creditsTxRepo,
		TopupConfig: topupConfigRepo,
		ServiceCfg:  serviceConfigRepo,
		EasySlipOn:  cfg.EasySlipAPIKey != "",
		AdminPhones: cfg.AdminPhones,
	}
	if cfg.AdminPhones != "" {
		log.Printf("platform admin enabled for: %s", cfg.AdminPhones)
	}

	handler := routes.Register(routes.Dependencies{
		Health:             healthCtrl,
		Auth:               authCtrl,
		Apartment:          apartmentCtrl,
		Credits:            creditsCtrl,
		Topup:              topupCtrl,
		Room:               roomCtrl,
		Finance:            financeCtrl,
		BillTemplate:       billTemplateCtrl,
		ApartmentProfile:   apartmentProfileCtrl,
		Bill:               billCtrl,
		Reservation:        reservationCtrl,
		MoveInBill:         moveInBillCtrl,
		MoveOutBill:        moveOutBillCtrl,
		MoveOutRequest:     moveOutRequestCtrl,
		DueDateRequest:     dueDateRequestCtrl,
		MaintenanceRequest: maintenanceRequestCtrl,
		LineSettings:       lineSettingsCtrl,
		LineUser:           lineUserCtrl,
		LineWebhook:        lineWebhookCtrl,
		BillShare:          billShareCtrl,
		BillAttachment:     billAttachmentCtrl,
		SlipTest:           slipTestCtrl,
		SlipReview:         slipReviewCtrl,
		PendingCounts:      pendingCountsCtrl,
		ApartmentMember:    apartmentMemberCtrl,
		Admin:              adminCtrl,
		Lease:              leaseCtrl,
		PublicLease:        publicLeaseCtrl,
		DocConvert:         &controllers.DocConvertController{Authz: apartmentAuthz},
		ExternalMeter: &controllers.ExternalMeterController{
			Authz:  apartmentAuthz,
			Keys:   externalAPIKeyRepo,
			Rooms:  roomRepo,
			Meters: meterReadingRepo,
			Bills:  billTemplateRepo,
			Aparts: apartmentRepo,
			// Billed-month detection: readings for an already-billed month
			// roll into the next month instead of drifting the billed one.
			IssuedBills: billRepo,
			// Pre-auth per-IP throttle: garbage keys must not translate
			// into unthrottled Mongo lookups. Generous for real gateways
			// (their own per-key bucket is the working limit).
			AuthAttempts: helpers.NewKeyedLimiter(300, time.Minute),
		},
		JWTSecret:   cfg.JWTSecret,
		AdminPhones: cfg.AdminPhones,
	})
	handler = middleware.CORS(cfg.CORSOrigin)(handler)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("sabaihor-backend listening on :%s (env=%s, db=%s)", cfg.Port, cfg.Environment, cfg.DBName)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	// Auto-reminder worker — pushes a LINE message to the tenant
	// EVERY overdue day (day 1, 2, 3, …) for any pending bill that's
	// accruing a penalty, so they watch the late fee grow. Ticks every
	// 15 min but only does work between 09:00–21:00 Bangkok time, with a
	// unique (bill_id, day) dedup index so concurrent ticks (and the
	// daily cadence) can't double-send within a day.
	reminderWorker := &controllers.BillReminderWorker{
		Apartments:   apartmentRepo,
		Bills:        billRepo,
		LineUsers:    lineUserRepo,
		LineSettings: lineSettingsRepo,
		Reminders:    billReminderRepo,
		// Rich reminders: signed public bill link + reused payment-QR image.
		Attachments: billAttachmentRepo,
		JWTSecret:   cfg.JWTSecret,
		BaseURL:     cfg.PublicBaseURL,
	}
	go func() {
		// Stagger 30s after start so we don't race indexes-being-built.
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			tickCtx, c := context.WithTimeout(context.Background(), 60*time.Second)
			reminderWorker.Tick(tickCtx)
			c()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Printf("bill reminder worker started (15m interval, 09:00-21:00 Asia/Bangkok, daily-per-overdue-bill)")

	// Slip-verification retry worker. Ticks every minute, lets the
	// verifier pick up any pending rows whose next_attempt_at is due.
	// Rows are bounded by deadline_at (created + 1h) so this can't
	// loop forever on a stuck slip.
	if slipVerifier != nil {
		go func() {
			ticker := time.NewTicker(1 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					// No shared batch timeout on purpose: TickRetries gives each
					// row its own budget and stops on a wall clock. One context
					// spanning the whole batch meant a slow first half ran the
					// rest against a dead context, silently dropping the writes
					// that advance next_attempt_at.
					slipVerifier.TickRetries(ctx)
				}
			}
		}()
		log.Printf("slip retry worker started (1m interval, 10m retry, 1h deadline)")
	}

	// Slip-image purge worker. Settled slips (auto-paid, manually approved,
	// dismissed, duplicate) keep their raw image bytes only for a 14-day grace
	// after they were last touched, then the heavy, PII-heavy pixels are
	// $unset — the bill marked paid + parsed slip fields remain. The 90-day
	// TTL is the backstop for everything still under review. Ticks every 6h.
	go func() {
		const grace = 14 * 24 * time.Hour
		purge := func() {
			tickCtx, c := context.WithTimeout(context.Background(), 60*time.Second)
			defer c()
			n, err := slipVerificationRepo.PurgeResolvedImages(tickCtx, time.Now().UTC().Add(-grace))
			if err != nil {
				log.Printf("warning: slip image purge: %v", err)
			} else if n > 0 {
				log.Printf("slip image purge: stripped image bytes from %d settled slip(s)", n)
			}
		}
		// Stagger after start so we don't race index builds, then run once.
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
		purge()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				purge()
			}
		}
	}()
	log.Printf("slip image purge worker started (6h interval, 14d grace after settle)")

	// Lease contract-end reminder worker. Pushes "สัญญาใกล้ครบกำหนด" to the
	// tenant at the template's lead days (default 30) + a fixed 7-day nudge.
	// Same safety net as the bill reminder worker: Bangkok-hours gate inside
	// Tick + unique (contract_id, sent_on_day) dedup index.
	leaseReminderWorker := &controllers.LeaseReminderWorker{
		Contracts:    leaseContractRepo,
		Templates:    leaseTemplateRepo,
		LineUsers:    lineUserRepo,
		LineSettings: lineSettingsRepo,
		Reminders:    leaseReminderRepo,
		Apartments:   apartmentRepo,
	}
	go func() {
		// Stagger 45s (offset from the bill worker's 30s) so startup work
		// doesn't race index builds or each other.
		select {
		case <-ctx.Done():
			return
		case <-time.After(45 * time.Second):
		}
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			tickCtx, c := context.WithTimeout(context.Background(), 60*time.Second)
			leaseReminderWorker.Tick(tickCtx)
			c()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Printf("lease reminder worker started (15m interval, 09:00-21:00 Asia/Bangkok, lead-days + 7d nudge)")

	// Free-credit expiry sweep: proactively zeroes expired promo wallets (+ an
	// "expire" ledger row) so credits don't linger until the user's next spend.
	creditExpiryWorker := &controllers.CreditExpiryWorker{
		Users:     userRepo,
		CreditsTx: creditsTxRepo,
	}
	go func() {
		// Stagger 60s after start (offset from the other workers) and run once,
		// so a restart also catches anything that expired while we were down.
		select {
		case <-ctx.Done():
			return
		case <-time.After(60 * time.Second):
		}
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			tickCtx, c := context.WithTimeout(context.Background(), 60*time.Second)
			creditExpiryWorker.Tick(tickCtx)
			c()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Printf("credit expiry worker started (1h interval)")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	log.Println("shutdown signal received")

	shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}
