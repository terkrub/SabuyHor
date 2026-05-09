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
	roomRepo := repositories.NewRoomRepository(mongo.Database)
	financeRepo := repositories.NewFinanceRepository(mongo.Database)
	billTemplateRepo := repositories.NewBillTemplateRepository(mongo.Database)
	meterReadingRepo := repositories.NewMeterReadingRepository(mongo.Database)
	billRepo := repositories.NewBillRepository(mongo.Database)
	reservationTemplateRepo := repositories.NewReservationTemplateRepository(mongo.Database)
	reservationRepo := repositories.NewReservationRepository(mongo.Database)
	moveInTemplateRepo := repositories.NewMoveInTemplateRepository(mongo.Database)
	moveInBillRepo := repositories.NewMoveInBillRepository(mongo.Database)
	lineSettingsRepo := repositories.NewApartmentLineSettingsRepository(mongo.Database)
	lineUserRepo := repositories.NewApartmentLineUserRepository(mongo.Database)
	lineLinkCodeRepo := repositories.NewRoomLineLinkCodeRepository(mongo.Database)
	lineWebhookEventRepo := repositories.NewLineWebhookEventRepository(mongo.Database)
	lineChatMessageRepo := repositories.NewLineChatMessageRepository(mongo.Database)
	moveOutRequestRepo := repositories.NewMoveOutRequestRepository(mongo.Database)
	billAttachmentRepo := repositories.NewBillAttachmentRepository(mongo.Database)

	if err := userRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create user indexes: %v", err)
	}
	if err := apartmentRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create apartment indexes: %v", err)
	}
	if err := creditsTxRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create credit_transactions indexes: %v", err)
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
	if err := reservationRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create reservation indexes: %v", err)
	}
	if err := moveInTemplateRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create move_in_template indexes: %v", err)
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
	if err := billAttachmentRepo.EnsureIndexes(ctx); err != nil {
		log.Printf("warning: cannot create bill_attachment indexes: %v", err)
	}

	healthCtrl := controllers.NewHealthController("sabaihor-backend", "0.1.0")
	authCtrl := controllers.NewAuthController(userRepo, creditsTxRepo, cfg.JWTSecret, cfg.JWTTTL, cfg.StarterCredits)
	apartmentCtrl := controllers.NewApartmentController(apartmentRepo, roomRepo, financeRepo, billTemplateRepo)
	creditsCtrl := controllers.NewCreditsController(userRepo, creditsTxRepo)
	roomCtrl := controllers.NewRoomController(roomRepo, apartmentRepo)
	financeCtrl := controllers.NewFinanceController(financeRepo, apartmentRepo, roomRepo)
	billTemplateCtrl := controllers.NewBillTemplateController(billTemplateRepo, apartmentRepo)
	billCtrl := controllers.NewBillController(billRepo, meterReadingRepo, billTemplateRepo, financeRepo, apartmentRepo, roomRepo)
	reservationCtrl := controllers.NewReservationController(reservationTemplateRepo, reservationRepo, financeRepo, apartmentRepo, roomRepo)
	moveInBillCtrl := controllers.NewMoveInBillController(moveInTemplateRepo, moveInBillRepo, reservationRepo, meterReadingRepo, financeRepo, apartmentRepo, roomRepo)
	lineSettingsCtrl := controllers.NewLineSettingsController(lineSettingsRepo, apartmentRepo, cfg.PublicBaseURL)
	lineUserCtrl := controllers.NewLineUserController(lineSettingsRepo, lineUserRepo, lineLinkCodeRepo, billAttachmentRepo, apartmentRepo, roomRepo, billRepo, moveInBillRepo, cfg.JWTSecret, cfg.PublicBaseURL)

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
			LLM:          helpers.NewLLMClient(cfg.LLMAPIKey, cfg.LLMBaseURL, cfg.LLMModel),
			Users:        lineUserRepo,
			Rooms:        roomRepo,
			Bills:        billRepo,
			Apartments:   apartmentRepo,
			Memory:       lineChatMessageRepo,
			MoveOuts:     moveOutRequestRepo,
			LineSettings: lineSettingsRepo,
			VisionModel:  cfg.VisionLLMModel,
		}
		log.Printf("line ai assistant enabled (model=%s base=%s vision=%s)",
			cfg.LLMModel, cfg.LLMBaseURL, cfg.VisionLLMModel)
	}

	moveOutRequestCtrl := controllers.NewMoveOutRequestController(moveOutRequestRepo, apartmentRepo, roomRepo, lineSettingsRepo)

	lineWebhookCtrl := controllers.NewLineWebhookController(lineSettingsRepo, lineUserRepo, lineLinkCodeRepo, lineWebhookEventRepo, lineAIHandler)
	billShareCtrl := controllers.NewPublicBillShareController(billRepo, moveInBillRepo, cfg.JWTSecret)
	billAttachmentCtrl := controllers.NewPublicBillAttachmentController(billAttachmentRepo, cfg.JWTSecret)

	handler := routes.Register(routes.Dependencies{
		Health:         healthCtrl,
		Auth:           authCtrl,
		Apartment:      apartmentCtrl,
		Credits:        creditsCtrl,
		Room:           roomCtrl,
		Finance:        financeCtrl,
		BillTemplate:   billTemplateCtrl,
		Bill:           billCtrl,
		Reservation:    reservationCtrl,
		MoveInBill:     moveInBillCtrl,
		MoveOutRequest: moveOutRequestCtrl,
		LineSettings:   lineSettingsCtrl,
		LineUser:       lineUserCtrl,
		LineWebhook:    lineWebhookCtrl,
		BillShare:      billShareCtrl,
		BillAttachment: billAttachmentCtrl,
		JWTSecret:      cfg.JWTSecret,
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
