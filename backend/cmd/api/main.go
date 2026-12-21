package main

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/agriconnect/backend/internal/cluster"
	"github.com/agriconnect/backend/internal/config"
	"github.com/agriconnect/backend/internal/database"
	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/handler"
	"github.com/agriconnect/backend/internal/logmask"
	"github.com/agriconnect/backend/internal/metrics"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/netguard"
	"github.com/agriconnect/backend/internal/observability"
	"github.com/agriconnect/backend/internal/privacy"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/redisx"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/router"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/agriconnect/backend/internal/service"
	"github.com/agriconnect/backend/internal/storage"
	"github.com/joho/godotenv"
)

func main() {
	// Nothing reaches the log with an e-mail address, phone number or token in it (internal/logmask).
	log.SetOutput(logmask.Writer{W: os.Stderr})

	// Load .env file if present
	_ = godotenv.Load()

	// Load configuration
	cfg := config.Load()
	models.PrivacyCurrent = privacy.Version
	handler.SecureCookies = cfg.Production
	flushSentry, err := observability.Init(cfg.SentryDSN, map[bool]string{true: "production", false: "development"}[cfg.Production])
	if err != nil {
		log.Fatal("❌ SENTRY_DSN: ", err)
	}
	defer flushSentry()
	if problems := cfg.Problems(); len(problems) > 0 {
		for _, p := range problems {
			log.Println("❌ configuration:", p)
		}
		log.Fatal("❌ the API will not start with these settings (see backend/.env.example and SECURITY_SETUP.md)")
	}

	if err := middleware.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatal("❌ TRUSTED_PROXIES: ", err)
	}
	if err := middleware.SetPlatformNetworks(cfg.PlatformAllowedCIDRs); err != nil {
		log.Fatal("❌ PLATFORM_ALLOWED_CIDRS: ", err)
	}
	if cfg.TrustedProxies == "" {
		log.Println("ℹ️  TRUSTED_PROXIES is not set: the connecting address is used as the client address. Behind a proxy or Cloudflare every user would share one address (and one sign-in limit): set it")
	}

	if cfg.AccessTokenMinutes > 15 {
		log.Printf("⚠️  JWT_ACCESS_MINUTES=%d: access tokens are meant to last about 10 minutes; a long value delays the effect of a revoked session. Keep it for tests only", cfg.AccessTokenMinutes)
	}

	// Connect to MongoDB
	mongoClient, err := database.ConnectWith(cfg.MongoURI, cfg.MongoPool())
	if err != nil {
		log.Fatal("❌ Failed to connect to MongoDB:", err)
	}
	defer func() {
		if err := mongoClient.Disconnect(context.Background()); err != nil {
			log.Println("Error disconnecting from MongoDB:", err)
		}
	}()

	db := mongoClient.Database(cfg.DBName)

	// Ensure local upload directory exists (used as fallback when R2 is not configured)
	if err := os.MkdirAll(cfg.UploadDir, 0o750); err != nil {
		log.Fatal("❌ Failed to create upload directory:", err)
	}

	// Initialize storage service (Cloudflare R2 if configured, otherwise local disk)
	storageSvc, err := storage.New(cfg)
	if err != nil {
		log.Fatal("❌ Failed to initialize storage service:", err)
	}

	// Repositories
	userColl := database.GetCollection(mongoClient, cfg.DBName, "users")
	userRepo := repository.NewUserRepository(userColl)
	produceRepo := repository.NewProduceRepository(db)
	supplyRepo := repository.NewSupplyRepository(db)
	priceRepo := repository.NewPriceRepository(db)
	financialRepo := repository.NewFinancialRepository(db)
	farmActivityRepo := repository.NewFarmActivityRepository(db)
	programRepo := repository.NewProgramRepository(db)
	communityRepo := repository.NewCommunityRepository(db)
	analyticsRepo := repository.NewAnalyticsRepository(db)
	notifRepo := repository.NewNotificationRepository(db)
	chatRepo := repository.NewChatRepository(db)
	resetTokenRepo := repository.NewResetTokenRepository(db)
	auditRepo := repository.NewAuditRepository(db, cfg.AuditRetentionDays)
	tenantRepo := repository.NewTenantRepository(db)
	cropRepo := repository.NewCropRepository(db)
	cropRequestRepo := repository.NewCropRequestRepository(db)

	// Services
	auditService := service.NewAuditService(auditRepo, userRepo)
	auditService.SetTenantRepo(tenantRepo)
	emailService := service.NewEmailService(cfg.BrevoAPIKey)
	var alertTo []string
	for _, a := range strings.Split(cfg.AlertEmailTo, ",") {
		if a = strings.TrimSpace(a); a != "" {
			alertTo = append(alertTo, a)
		}
	}
	if len(alertTo) == 0 && cfg.Production {
		log.Println("⚠️  ALERT_EMAIL_TO is not set: security alerts are written to the log but nobody is e-mailed")
	}
	auditService.SetAlerts(service.NewAlertService(repository.NewAlertRepository(db), auditRepo, emailService, alertTo))
	authService := service.NewAuthService(userRepo, resetTokenRepo, emailService, cfg.JWTSecret, time.Duration(cfg.AccessTokenMinutes)*time.Minute, cfg.AppBaseURL, auditService)
	authService.SetSessions(repository.NewSessionRepository(db), time.Duration(cfg.AccessTokenMinutes)*time.Minute)
	authService.SetRevokeHooks(middleware.Forget, middleware.ForgetSession)
	authService.SetTenantRepo(tenantRepo)
	service.SetBcryptCost(cfg.BcryptCost)
	var policy service.PasswordPolicy
	if cfg.HIBPEnabled {
		policy.Breaches = service.NewHIBPChecker()
	}
	authService.SetPasswordPolicy(policy)
	authService.SetMemberBaseURL(cfg.MemberAppURL)
	attemptRepo := repository.NewLoginAttemptRepository(db)
	// Several API copies share their state through Redis when REDIS_URL is set (internal/cluster); without it, or while Redis is down,
	// each copy works alone and limits fall back to the shared MongoDB counter.
	rdb := connectRedis(cfg.RedisURL)
	defer rdb.Close()
	link := cluster.New(rdb)
	middleware.SetRateLimitStore(link.CounterStore(attemptRepo)) // limits hold across API instances
	authService.SetLoginAttempts(attemptRepo, service.LoginLimits{
		Account: max(cfg.LoginMaxAccount, 1), IP: max(cfg.LoginMaxIP, 1), Window: time.Duration(max(cfg.LoginWindowMinutes, 1)) * time.Minute,
	})
	userService := service.NewUserService(userRepo, storageSvc, auditService)
	userService.SetRelations(produceRepo, supplyRepo)
	userService.SetTenantRepo(tenantRepo)
	userService.SetPasswordPolicy(policy)
	adminService := service.NewAdminService(userRepo, auditService)
	adminService.SetNotifier(notifRepo, emailService)
	adminService.SetTenantRepo(tenantRepo)
	produceService := service.NewProduceService(produceRepo, userRepo, notifRepo)
	supplyService := service.NewSupplyService(supplyRepo, userRepo, notifRepo)
	priceService := service.NewPriceService(priceRepo, userRepo, cropRepo, auditService)
	financialService := service.NewFinancialService(financialRepo)
	farmCalendarService := service.NewFarmCalendarService(farmActivityRepo)
	rotationService, err := service.NewRotationService(farmCalendarService)
	if err != nil {
		log.Fatalf("rotation planner: %v", err)
	}
	programService := service.NewProgramService(programRepo, userRepo, notifRepo, auditService)
	programService.SetListLimitMB(cfg.ProgramListMaxMB)
	programService.SetTenantRepo(tenantRepo)
	communityService := service.NewCommunityService(communityRepo, userRepo, notifRepo)
	analyticsService := service.NewAnalyticsService(analyticsRepo, userRepo)
	inviteService := service.NewInviteService(resetTokenRepo, emailService, cfg.AppBaseURL, cfg.MemberAppURL)
	tenantService := service.NewTenantService(tenantRepo, userRepo, inviteService, auditService)
	tenantService.SetInviteJobs(repository.NewInviteJobRepository(db))
	priceWatchRepo := repository.NewPriceWatchRepository(db)
	priceAlertService := service.NewPriceAlertService(priceWatchRepo, priceRepo, cropRepo, userRepo, notifRepo)
	priceService.SetAlerts(priceAlertService)
	overviewService := service.NewOverviewService(repository.NewOverviewRepository(db), tenantRepo, userRepo, cropRequestRepo, priceRepo)
	cropService := service.NewCropService(cropRepo, priceRepo, cropRequestRepo, userRepo, tenantRepo, notifRepo, auditService)
	notifService := service.NewNotificationService(notifRepo)
	chatService := service.NewChatService(chatRepo, userRepo, notifRepo)
	// Per-person chat limits count in the same shared store as the HTTP rate limits (Redis in front of MongoDB when several copies run).
	chatService.SetLimits(link.CounterStore(attemptRepo), service.ChatLimits{MessagesPerMinute: cfg.ChatMessagesPerMinute, NewChatsPerDay: cfg.ChatNewPerDay, NewChatsPerDayStaff: cfg.ChatNewPerDayStaff})
	countLimited := metrics.Default.RegisterCounter("agriconnect_chat_limited_total", "Chat requests refused by a per-person limit, by kind.", "kind", service.LimitMessagesPerMinute, service.LimitNewConversations)
	chatService.SetOnLimited(func(kind string) { countLimited(kind) })

	// Billing: plans, subscriptions, invoices (billing statements, not official receipts) and the daily jobs.
	planRepo := repository.NewPlanRepository(db)
	invoiceRepo := repository.NewInvoiceRepository(db)
	billingService := service.NewBillingService(planRepo, invoiceRepo, tenantRepo, userRepo, auditService, tenantService, notifService, emailService, service.BillingConfig{
		PricesConfirmed: cfg.BillingPricesConfirmed,
		VATBps:          int(math.Round(cfg.BillingVATPercent * 100)),
		Seller:          models.InvoiceSeller{Name: cfg.SellerName, Address: cfg.SellerAddress, TIN: cfg.SellerTIN, PaymentInstructions: cfg.PaymentInstructions},
	})
	// AI assistant: each municipality brings its own provider key, encrypted with AI_KEY_ENCRYPTION_KEY. Without that key the
	// assistant stays off.
	keyRing, err := secret.NewRing(cfg.AIKeyEncryptionKey, cfg.AIKeyEncryptionKeyOld)
	if err != nil && !errors.Is(err, secret.ErrNotConfigured) {
		log.Fatal("❌ ", err)
	}
	if keyRing == nil {
		// The same key seals the TOTP secrets of two-step sign-in, which admins and staff cannot do without.
		log.Fatal("❌ AI_KEY_ENCRYPTION_KEY is not set. It encrypts the two-step sign-in secrets (and the AI keys). Create one with: openssl rand -base64 32")
	}
	authService.SetDeletion(repository.NewAnonymizeRepository(db))
	authService.SetMFA(keyRing)
	privateFiles := service.NewPrivateFileService(repository.NewPrivateFileRepository(db), keyRing)
	privatefile.SetKey(cfg.JWTSecret)
	produceService.SetPrivateFiles(privateFiles)
	supplyService.SetPrivateFiles(privateFiles)
	userService.SetPrivateFiles(privateFiles)
	programService.SetPrivateFiles(privateFiles)
	programService.SetRing(keyRing) // beneficiary lists are stored encrypted
	aiRepo := repository.NewAIRepository(db)
	aiSettingsService := service.NewAISettingsService(aiRepo, tenantRepo, planRepo, userRepo, auditService, tenantService,
		service.AIConfig{Enabled: cfg.AIEnabled, Ring: keyRing, MaxDailyTokens: cfg.AIMaxDailyTokens, RetentionDays: cfg.AIRetentionDays, AllowPrivate: cfg.AIAllowPrivateURLs})
	aiService := service.NewAIService(aiRepo, aiSettingsService, tenantService, adminService, programService, priceService, auditService, billingService)

	jobRunRepo := repository.NewJobRunRepository(db)
	jobsService := service.NewJobsService(jobRunRepo, service.BillingRemindersJob(billingService), service.AIKeyRotationJob(aiSettingsService), service.SeatsJob(tenantService), service.InviteJobsJob(tenantService), service.InviteExpiryJob(tenantService), service.SecretsResealJob(keyRing, userRepo, programService), service.DeletionJob(authService), service.OrphanCardJob(repository.NewPrivateFileRepository(db), programRepo), service.ApproverReminderJob(tenantRepo, userRepo, repository.NewFarmRepository(db), notifRepo, emailService), service.RetentionJob(repository.NewChatRepository(db), notifRepo, cfg.ChatRetentionDays, cfg.NotificationRetentionDays))
	overviewService.SetBilling(planRepo, invoiceRepo, jobsService)
	overviewService.SetAI(aiSettingsService)
	aiService.SetOverview(overviewService)
	exportService := service.NewExportService(tenantService, repository.NewExportRepository(db), invoiceRepo, auditService)

	// One-time start-up work (recounts, seeds, migrations) runs under a lock shared by every API copy, so copies starting together take
	// turns instead of racing; all of it is idempotent, so a copy that comes second finds nothing to do.
	locks := repository.NewLockRepository(db)
	startupWork := func(name string, fn func()) {
		err := service.RunExclusive(context.Background(), locks, name, 2*time.Minute, 3*time.Minute, 500*time.Millisecond, func(context.Context) error { fn(); return nil })
		if err != nil {
			log.Printf("❌ Start-up work %q did not run: %v\n", name, err)
		}
	}
	startupWork("startup.migrations", func() {
		// Seats are counted in a counter that is reserved atomically; recount it once at start (older tenants have none) and daily.
		if checked, fixed, err := tenantService.ReconcileSeats(context.Background()); err != nil {
			log.Printf("❌ Seat recount failed: %v\n", err)
		} else if fixed > 0 {
			log.Printf("Corrected the seat counter of %d of %d municipalities\n", fixed, checked)
		}

		// Bulk invitations that were running when the API stopped continue where they left off.
		if n, err := tenantService.ResumeInviteJobs(context.Background()); err != nil {
			log.Printf("❌ Could not resume invitation jobs: %v\n", err)
		} else if n > 0 {
			log.Printf("Resumed %d bulk invitation job(s)\n", n)
		}

		// Seed the first Platform Admin, only when no Platform Admin exists. It never changes an existing account.
		if made, err := authService.SeedSuperAdmin(context.Background(), cfg.SeedAdminEmail, cfg.SeedAdminPassword); err != nil {
			log.Printf("⚠️ Warning: Failed to seed Super Admin: %v\n", err)
		} else if made {
			log.Println("ℹ️  Created the first Platform Admin from SEED_ADMIN_EMAIL; it must choose a new password and set up two-step sign-in at first sign-in. Remove SEED_ADMIN_PASSWORD from the environment now.")
		} else if cfg.SeedAdminPassword != "" {
			log.Println("⚠️  SEED_ADMIN_PASSWORD is still set although a Platform Admin exists. It is ignored; remove it from the environment so the password is not left lying around.")
		}

		// Fill the plan catalog with the placeholder plans (only if it is empty) and give legacy tenants their plan code.
		if _, err := billingService.SeedPlans(context.Background()); err != nil {
			log.Printf("❌ Plan seeding failed: %v\n", err)
		}
		if _, err := billingService.MigratePlanFeatures(context.Background()); err != nil {
			log.Printf("❌ Plan feature migration failed: %v\n", err)
		}
		if _, err := billingService.MigrateTenantPlans(context.Background()); err != nil {
			log.Printf("❌ Tenant plan migration failed: %v\n", err)
		}
		if !cfg.BillingPricesConfirmed {
			log.Println("ℹ️  Plan prices are placeholders: invoices cannot be issued until BILLING_PRICES_CONFIRMED=true")
		}

		// Seed the crop catalog and link older price records to it (idempotent).
		if _, err := cropService.MigrateCropCatalog(context.Background()); err != nil {
			log.Printf("❌ Crop catalog migration failed: %v\n", err)
		}

		// Accounts created before approvals existed have no status; they were active, and a missing status is never treated as active.
		if n, err := authService.MigrateUserStatus(context.Background()); err != nil {
			log.Printf("❌ Legacy account status migration failed: %v\n", err)
		} else if n > 0 {
			log.Printf("Marked %d accounts without a status as approved\n", n)
		}

		// Older crop listings carried the seller's phone number; contact details now reach a buyer only through an order.
		if n, err := produceService.MigrateListingPhones(context.Background()); err != nil {
			log.Printf("❌ Listing phone clean-up failed: %v\n", err)
		} else if n > 0 {
			log.Printf("Removed the seller phone number from %d crop listings\n", n)
		}
	})

	// Reject tokens of users who are no longer approved (suspended, rejected, deleted) and, for a tenant's
	// team, tokens of a tenant whose subscription is not active.
	middleware.SetAuthChecks(authService.UserState, authService.SessionLive)
	adminService.SetSessionRevoker(authService)
	tenantService.SetSessionRevoker(authService)
	tenantService.SetDecisionNotifier(adminService.NotifyDecision)
	userService.SetSessions(authService)

	// Handlers
	authHandler := handler.NewAuthHandler(authService)
	userHandler := handler.NewUserHandler(userService)
	adminHandler := handler.NewAdminHandler(adminService)
	produceHandler := handler.NewProduceHandler(produceService)
	supplyHandler := handler.NewSupplyHandler(supplyService)
	priceHandler := handler.NewPriceHandler(priceService)
	financialHandler := handler.NewFinancialHandler(financialService)
	farmCalendarHandler := handler.NewFarmCalendarHandler(farmCalendarService)
	rotationHandler := handler.NewRotationHandler(rotationService)
	fieldSource := fieldreport.NewSource(netguard.NewClient(cfg.FieldReportAllowPrivate))
	if cfg.FieldReportSTACURL != "" {
		fieldSource.STACURL = cfg.FieldReportSTACURL
	}
	if cfg.FieldReportAssetBase != "" {
		fieldSource.AssetBase = cfg.FieldReportAssetBase
	}
	fieldReportService := service.NewFieldReportService(fieldSource, service.FieldReportOptions{Enabled: cfg.FieldReportEnabled, MaxConcurrent: cfg.FieldReportMaxConcurrent})
	fieldReportService.SetLimit(link.CounterStore(attemptRepo), cfg.FieldReportPerHour)
	fieldReportHandler := handler.NewFieldReportHandler(fieldReportService)
	farmRepo := repository.NewFarmRepository(db)
	farmService := service.NewFarmService(farmRepo, userRepo, auditService)
	programService.SetFarms(farmRepo)
	overviewService.SetFarms(farmRepo)
	farmService.SetPrograms(programRepo)
	farmService.SetTenantRepo(tenantRepo)
	farmService.SetFiles(privateFiles)
	farmService.SetNotifier(notifRepo, emailService)
	farmService.SetLimit(link.CounterStore(attemptRepo), cfg.FarmSubmitsPerDay)
	farmHandler := handler.NewFarmHandler(farmService)
	programHandler := handler.NewProgramHandler(programService)
	communityHandler := handler.NewCommunityHandler(communityService)
	analyticsHandler := handler.NewAnalyticsHandler(analyticsService)
	notifHandler := handler.NewNotificationHandler(notifService)
	var scanner scan.Scanner // videos and beneficiary lists are checked for malware when a ClamAV address is set
	switch cfg.VirusScanAddr {
	case "":
		log.Printf("⚠️ VIRUS_SCAN_ADDR is not set: uploaded videos and beneficiary lists are not scanned for malware")
	case "off":
		log.Printf("⚠️ malware scanning is switched off (VIRUS_SCAN_ADDR=off)")
	default:
		scanner = scan.NewClam(cfg.VirusScanAddr, time.Duration(cfg.VirusScanTimeoutSec)*time.Second)
	}
	programService.SetScanner(scanner)
	pushService := service.NewPushService(repository.NewPushRepository(db), userRepo, service.PushConfig{PublicKey: cfg.WebPushPublicKey, PrivateKey: cfg.WebPushPrivateKey, Subject: cfg.WebPushSubject, AllowPrivate: cfg.WebPushAllowPrivate})
	// Every saved in-app notification may wake the device (push: chat, orders, payments only; generic words) and tells the person's open
	// tabs and phones to look (event stream: a kind only, never the text).
	eventHub := events.NewHub()
	metrics.Default.RegisterGauge("agriconnect_event_streams", "Live-event streams open on this API copy.", func() float64 { return float64(eventHub.Streams()) })
	notifRepo.SetOnCreated(func(n models.Notification) {
		pushService.OnNotification(n)
		eventHub.Publish(n.UserID.Hex(), events.Event{Type: "notification", Kind: string(n.Type)})
	})
	notifHandler.SetEvents(eventHub)
	link.AttachPresence(eventHub)
	if link.Enabled() {
		if err := link.AttachEvents(context.Background(), eventHub); err != nil {
			log.Printf("❌ Redis: live events will not reach other API copies: %v", err)
		}
		if err := link.AttachInvalidation(context.Background()); err != nil {
			log.Printf("❌ Redis: session changes will reach other API copies only after the cache lifetime: %v", err)
		}
		if err := link.AttachCaches(context.Background()); err != nil {
			log.Printf("❌ Redis: list caches of other API copies will not be cleared on a write (they expire on their own): %v", err)
		}
		pushService.SetClaimer(link.Claim)
		log.Println("ℹ️  Redis connected: events, cache invalidation, rate limits and push bursts are shared between API copies")
	} else {
		log.Println("ℹ️  REDIS_URL is not set: this API copy works alone (run ONE copy, or set REDIS_URL)")
	}
	if !pushService.Enabled() {
		log.Printf("ℹ️ WEBPUSH_VAPID keys are not set: notifications on devices are off")
	}
	uploadHandler := handler.NewUploadHandler(storageSvc)
	uploadHandler.SetScanner(scanner)
	privateFileHandler := handler.NewPrivateFileHandler(privateFiles) // payment proofs, QR codes and farm evidence
	privateFileHandler.SetScanner(scanner)
	uploadHandler.SetPrivate(privateFileHandler)
	chatHandler := handler.NewChatHandler(chatService)
	chatHandler.SetEvents(eventHub)
	auditHandler := handler.NewAuditHandler(auditService)
	tenantHandler := handler.NewTenantHandler(tenantService)
	cropHandler := handler.NewCropHandler(cropService)
	priceWatchHandler := handler.NewPriceWatchHandler(priceAlertService)
	overviewHandler := handler.NewOverviewHandler(overviewService)
	locationHandler := handler.NewLocationHandler(psgc.MustDefault())
	billingHandler := handler.NewBillingHandler(billingService)
	exportHandler := handler.NewExportHandler(exportService)
	jobsService.SetAudit(auditService)
	jobsHandler := handler.NewJobsHandler(jobsService, cfg.JobsSecret)
	aiHandler := handler.NewAIHandler(aiSettingsService, aiService)
	socialRepo := repository.NewSocialRepository(db)
	profileService := service.NewProfileService(userRepo, communityService, communityRepo)
	profileService.SetSocial(socialRepo)
	profileService.SetOffers(produceRepo, supplyRepo)
	profileService.SetAudit(auditService)
	uploadPrefixes := []string{"/uploads/", cfg.R2PublicURL, cloudinaryPrefix(cfg.CloudinaryCloudName)}
	userService.SetImagePrefixes(uploadPrefixes...)
	produceService.SetImagePrefixes(uploadPrefixes...)
	supplyService.SetImagePrefixes(uploadPrefixes...)
	programService.SetImagePrefixes(uploadPrefixes...)
	profileService.SetImagePrefixes("/uploads/", cfg.R2PublicURL, cloudinaryPrefix(cfg.CloudinaryCloudName))
	communityService.SetSocial(socialRepo)
	chatService.SetSocial(socialRepo)
	overviewService.SetReports(profileService.OpenReports)
	profileHandler := handler.NewProfileHandler(profileService)
	guideService := service.NewGuideService(repository.NewGuideRepository(db), userRepo, tenantRepo, auditService)
	guideService.SetImagePrefixes("/uploads/", cfg.R2PublicURL, cloudinaryPrefix(cfg.CloudinaryCloudName))
	startupWork("startup.guides", func() {
		if n, err := guideService.SeedStarterGuides(context.Background()); err != nil {
			log.Printf("❌ Starter guides failed: %v\n", err)
		} else if n > 0 {
			log.Printf("Added %d starter guides\n", n)
		}
	})
	guideHandler := handler.NewGuideHandler(guideService)

	// Build router
	handler.StrictJSON = cfg.StrictJSON
	router.AuthRatePerMinute = max(cfg.AuthRatePerMinute, 1)
	router.AuthRefreshPerMinute = max(cfg.AuthRefreshPerMinute, 1)
	eventsHandler := handler.NewEventsHandler(eventHub)
	eventsHandler.SetPresence(service.NewPresenceService(userRepo, socialRepo, eventHub))
	r := router.New(
		authHandler,
		userHandler,
		produceHandler,
		supplyHandler,
		priceHandler,
		financialHandler,
		farmCalendarHandler,
		rotationHandler,
		programHandler,
		communityHandler,
		analyticsHandler,
		notifHandler,
		adminHandler,
		uploadHandler,
		chatHandler,
		auditHandler,
		tenantHandler,
		cropHandler,
		priceWatchHandler,
		overviewHandler,
		locationHandler,
		billingHandler,
		exportHandler,
		jobsHandler,
		aiHandler,
		profileHandler,
		guideHandler,
		handler.NewPushHandler(pushService),
		handler.NewMetricsHandler(metrics.Default, cfg.MetricsToken),
		eventsHandler,
		fieldReportHandler,
		farmHandler,
		cfg.JWTSecret,
		cfg.UploadDir,
		cfg.CORSOrigins,
	)

	// Start server
	addr := ":" + cfg.Port
	log.Printf("🚀 AgriConnect API starting on http://localhost%s\n", addr)
	// Timeouts keep a slow or stalled client from holding a connection forever. The write timeout is generous (exports and
	// downloads stream); the AI chat stream extends its own deadline (handler/ai_handler.go).
	srv := &http.Server{
		Addr: addr, Handler: r, MaxHeaderBytes: 1 << 16,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute,
	}

	// A copy is ready while it is not draining and the database answers (/readyz).
	var draining atomic.Bool
	router.ReadyCheck = func(ctx context.Context) error {
		if draining.Load() {
			return errors.New("draining")
		}
		return mongoClient.Ping(ctx, nil)
	}

	// On SIGTERM (a deploy or a scale-down): say "not ready" so the load balancer stops sending, wait a moment for it to notice, end the
	// event streams (their clients reconnect to a copy that stays), then let running requests finish before the process exits.
	stopped := make(chan struct{})
	sigs, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stopSignals()
	go func() {
		defer close(stopped)
		<-sigs.Done()
		log.Println("ℹ️  Shutting down: draining")
		draining.Store(true)
		time.Sleep(time.Duration(max(cfg.DrainDelaySeconds, 0)) * time.Second)
		eventHub.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(max(cfg.ShutdownGraceSeconds, 1))*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("⚠️  Some requests were still running at the end of the grace period: %v", err)
		}
	}()
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("❌ Server failed:", err)
	}
	<-stopped
	log.Println("ℹ️  Stopped")
}

// connectRedis opens the shared Redis, retrying briefly while it starts. If it cannot be reached the API runs alone (nil client) rather
// than not at all: Redis only holds rebuildable shared state.
func connectRedis(url string) *redisx.Client {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		var c *redisx.Client
		if c, err = redisx.Connect(url); err == nil {
			return c
		}
		time.Sleep(time.Duration(attempt) * time.Second)
	}
	log.Printf("❌ Redis is configured but cannot be used, so this copy runs alone: %v", err)
	return nil
}

// cloudinaryPrefix is where uploads of the Cloudinary storage live ("" when it is not used).
func cloudinaryPrefix(cloud string) string {
	if cloud == "" {
		return ""
	}
	return "https://res.cloudinary.com/" + cloud + "/"
}
