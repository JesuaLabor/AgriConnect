package router

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/agriconnect/backend/internal/handler"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/observability"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// AuthRatePerMinute is how many requests one client address may make a minute to the public sign-in routes (register, login,
// reset, accept-invite, two-step verify). Failed sign-ins are limited separately and more strictly (login_attempts). Set by main from AUTH_RATE_LIMIT_PER_MIN.
var AuthRatePerMinute = 20

// AuthRefreshPerMinute is how many silent session renewals (POST /api/auth/refresh) one client address may make a minute. It is separate from
// the sign-in limit above because every signed-in device renews its session (every access-token lifetime, and each time a phone comes back
// from the background), and many phones share one mobile-data address; with the sign-in limit a busy address was told "too many requests"
// and its people were signed out.
var AuthRefreshPerMinute = 60

// ReadyCheck is set by main: nil from it means this copy may receive traffic (the database answers and it is not shutting down).
// Unset (tests), a copy is always ready.
var ReadyCheck func(ctx context.Context) error

// fileOnlyFS serves files and nothing else: a directory (which http.FileServer would list, naming every upload) is "not found".
type fileOnlyFS struct{ fs http.FileSystem }

func (f fileOnlyFS) Open(name string) (http.File, error) {
	file, err := f.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := file.Stat(); err != nil || st.IsDir() {
		_ = file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

// globalMiddleware is the chain every request goes through. It is a function so a test can prove that none of it hides
// http.Flusher, which the AI chat's server-sent events need.
func globalMiddleware(corsOrigins string) []func(http.Handler) http.Handler {
	return []func(http.Handler) http.Handler{
		middleware.RequestID, middleware.RequestLog, observability.Middleware, chimiddleware.Recoverer, middleware.ClientIP,
		middleware.AuditMeta, middleware.SecurityHeaders, middleware.CORS(corsOrigins),
		// JSON answers (lists, prices) shrink about 5 to 10 times. Last, so the handlers write through it; event streams are another
		// content type and are never compressed, and the wrapper keeps http.Flusher and Unwrap (see TestGlobalMiddlewareKeepsStreamingWorking).
		chimiddleware.Compress(5, "application/json"),
	}
}

// New creates and configures the application router with all routes and middleware.
func New(
	authHandler *handler.AuthHandler,
	userHandler *handler.UserHandler,
	produceHandler *handler.ProduceHandler,
	supplyHandler *handler.SupplyHandler,
	priceHandler *handler.PriceHandler,
	financialHandler *handler.FinancialHandler,
	farmCalendarHandler *handler.FarmCalendarHandler,
	rotationHandler *handler.RotationHandler,
	programHandler *handler.ProgramHandler,
	communityHandler *handler.CommunityHandler,
	analyticsHandler *handler.AnalyticsHandler,
	notifHandler *handler.NotificationHandler,
	adminHandler *handler.AdminHandler,
	uploadHandler *handler.UploadHandler,
	chatHandler *handler.ChatHandler,
	auditHandler *handler.AuditHandler,
	tenantHandler *handler.TenantHandler,
	cropHandler *handler.CropHandler,
	priceWatchHandler *handler.PriceWatchHandler,
	overviewHandler *handler.OverviewHandler,
	locationHandler *handler.LocationHandler,
	billingHandler *handler.BillingHandler,
	exportHandler *handler.ExportHandler,
	jobsHandler *handler.JobsHandler,
	aiHandler *handler.AIHandler,
	profileHandler *handler.ProfileHandler,
	guideHandler *handler.GuideHandler,
	pushHandler *handler.PushHandler,
	metricsHandler *handler.MetricsHandler,
	eventsHandler *handler.EventsHandler,
	fieldReportHandler *handler.FieldReportHandler,
	farmHandler *handler.FarmHandler,
	jwtSecret string,
	uploadDir string,
	corsOrigins string,
) http.Handler {
	r := chi.NewRouter()

	// Answers that are the same for every caller: revalidated with an ETag, and a shared cache may keep them a few seconds.
	publicRead := middleware.PublicCache(15 * time.Second)

	// Global middleware
	r.Use(globalMiddleware(corsOrigins)...)

	// Health check
	r.Get("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	// Readiness for load balancers: 503 while the database is unreachable or this copy is draining before a shutdown, so traffic goes to
	// the copies that can serve it. Liveness (/healthz) stays a plain "ok": a slow database must not make the platform restart the process.
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if ReadyCheck != nil {
			ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
			defer cancel()
			if err := ReadyCheck(ctx); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte("not ready"))
				return
			}
		}
		_, _ = w.Write([]byte("ok"))
	})

	// Liveness for load balancers and uptime monitors: the word "ok" and nothing else (no version, no database detail).
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	// Public auth routes
	r.Route("/api/auth", func(r chi.Router) {
		limit := middleware.RateLimit(AuthRatePerMinute, time.Minute) // one counter for every sign-in route, as before
		r.With(limit).Post("/register", authHandler.Register)
		r.With(limit).Post("/login", authHandler.Login)
		r.With(limit).Post("/forgot-password", authHandler.ForgotPassword)
		r.With(limit).Post("/reset-password", authHandler.ResetPassword)
		r.With(limit).Post("/accept-invite", authHandler.AcceptInvite)
		r.With(limit).Post("/verify-email", authHandler.VerifyEmail)       // the e-mailed link is the credential
		r.With(limit).Post("/cancel-deletion", authHandler.CancelDeletion) // the e-mailed link is the credential
		r.With(limit).Post("/mfa/verify", authHandler.MFAVerify)           // the challenge token in the body is the credential

		// The refresh cookie is the credential of these two, so they need the custom header and an allowed Origin (no cross-site requests).
		// Renewing a session has its own, wider limit (AuthRefreshPerMinute): everybody signed in does it, so it must not share the sign-in count.
		r.With(middleware.RateLimit(AuthRefreshPerMinute, time.Minute), middleware.RequireIntent(corsOrigins)).Post("/refresh", authHandler.Refresh)
		r.With(limit, middleware.RequireIntent(corsOrigins)).Post("/logout", authHandler.Logout)

		// Where I am signed in.
		r.Group(func(r chi.Router) {
			r.Use(limit)
			r.Use(middleware.JWTAuth(jwtSecret))
			r.Get("/sessions", authHandler.ListSessions)
			r.Delete("/sessions/{id}", authHandler.RevokeSession)
			r.Post("/sessions/revoke-others", authHandler.RevokeOtherSessions)
		})

		// Two-step sign-in set-up: an enrollment-only token (before the first session) or a normal session.
		r.Group(func(r chi.Router) {
			r.Use(limit)
			r.Use(middleware.EnrollOrJWT(jwtSecret))
			r.Get("/mfa/status", authHandler.MFAStatus)
			r.Post("/mfa/setup", authHandler.MFASetup)
			r.Post("/mfa/enable", authHandler.MFAEnable)
			r.Post("/mfa/disable", authHandler.MFADisable)
		})
	})

	// Platform Admin: subscribing municipalities and cities (tenants) and their first admins.
	r.Route("/api/platform", func(r chi.Router) {
		r.Use(middleware.PlatformNetworks) // optional PLATFORM_ALLOWED_CIDRS; no limit when unset
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleSuperAdmin))

		r.Get("/overview", overviewHandler.Get)
		r.Get("/reports", profileHandler.ListReports)
		r.Put("/reports/{id}/resolve", profileHandler.ResolveReport)
		r.Get("/tenants", tenantHandler.ListTenants)
		r.Post("/tenants", tenantHandler.CreateTenant)
		r.Get("/tenants/{id}", tenantHandler.GetTenant)
		r.Put("/tenants/{id}", tenantHandler.UpdateTenant)
		r.Put("/tenants/{id}/status", tenantHandler.SetTenantStatus)
		r.Get("/tenants/{id}/staff", tenantHandler.ListTenantStaff)
		r.Post("/tenants/{id}/admin", tenantHandler.CreateTenantAdmin)
		r.Post("/invites/{id}/resend", tenantHandler.ResendInvite)
		r.Delete("/invites/{id}", tenantHandler.RevokeInvite)

		// Plans, subscriptions and invoices (billing statements).
		// The Platform Admin's own AgriBot connection (same handlers as a municipality's; the service tells them apart by role).
		r.Get("/ai/settings", aiHandler.GetSettings)
		r.Put("/ai/settings", aiHandler.SaveSettings)
		r.Delete("/ai/settings", aiHandler.RemoveSettings)
		r.With(middleware.RateLimit(10, time.Minute)).Post("/ai/test", aiHandler.TestConnection)
		r.Get("/ai/usage", aiHandler.Usage)
		r.Get("/tenants/{id}/ai", aiHandler.PlatformState)
		r.Put("/tenants/{id}/ai", aiHandler.PlatformSwitch)
		r.Get("/billing/settings", billingHandler.Settings)
		r.Get("/plans", billingHandler.ListPlans)
		r.Post("/plans", billingHandler.CreatePlan)
		r.Put("/plans/{code}", billingHandler.UpdatePlan)
		r.Get("/tenants/{id}/quote", billingHandler.Quote)
		r.Put("/tenants/{id}/subscription", billingHandler.UpdateSubscription)
		r.Post("/tenants/{id}/convert-pilot", billingHandler.ConvertPilot)
		r.Post("/tenants/{id}/invoices", billingHandler.CreateInvoice)
		r.With(middleware.RateLimit(10, time.Hour)).Get("/tenants/{id}/export", exportHandler.ByTenant)
		r.Get("/invoices", billingHandler.ListInvoices)
		r.Get("/invoices/{id}", billingHandler.GetInvoice)
		r.Post("/invoices/{id}/issue", billingHandler.IssueInvoice)
		r.Post("/invoices/{id}/pay", billingHandler.PayInvoice)
		r.Post("/invoices/{id}/void", billingHandler.VoidInvoice)

		// The crop catalog: only the Platform Admin writes it.
		r.Get("/crops", cropHandler.ListAll)
		r.Post("/crops", cropHandler.Create)
		r.Get("/crops/unmatched", cropHandler.ListUnmatched)
		r.Post("/crops/unmatched/assign", cropHandler.AssignUnmatched)
		r.Put("/crops/{id}", cropHandler.Update)
		r.Put("/crops/{id}/retire", cropHandler.Retire)
		r.Put("/crops/{id}/reactivate", cropHandler.Reactivate)
	})

	// A tenant's own team: its staff, and invitations for its farmers, buyers and suppliers.
	r.Route("/api/tenant", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleTenantAdmin, models.RoleLGUStaff))

		r.Get("/me", tenantHandler.Me)
		r.With(middleware.RateLimit(4, time.Hour)).Get("/export", exportHandler.Own) // the service lets only the tenant admin through
		// The AI connection is the Municipal/City Admin's alone (the service checks staff.manage as well).
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRole(models.RoleTenantAdmin))
			r.Get("/ai/settings", aiHandler.GetSettings)
			r.Put("/ai/settings", aiHandler.SaveSettings)
			r.Delete("/ai/settings", aiHandler.RemoveSettings)
			r.With(middleware.RateLimit(10, time.Minute)).Post("/ai/test", aiHandler.TestConnection)
			r.Get("/ai/usage", aiHandler.Usage)
			r.Put("/settings/farm-target", farmHandler.SetFarmTarget)
		})
		r.Get("/staff", tenantHandler.ListStaff)
		r.Post("/staff", tenantHandler.CreateStaff)
		r.Put("/staff/{id}", tenantHandler.UpdateStaff)
		r.Get("/invites", tenantHandler.ListInvites)
		r.Get("/invites/bulk-jobs/{id}", tenantHandler.GetInviteJob)
		r.Group(func(r chi.Router) {
			r.Use(middleware.RateLimit(30, time.Minute)) // invites send emails
			r.Post("/invites", tenantHandler.InviteMember)
			r.Post("/invites/bulk", tenantHandler.BulkInvite)
			r.Post("/invites/bulk-jobs", tenantHandler.StartBulkInvite)
			r.Post("/invites/{id}/resend", tenantHandler.ResendInvite)
			r.Delete("/invites/{id}", tenantHandler.RevokeInvite)
		})
	})

	// A Municipal/City Admin's own subscription and invoices (read only; staff never see billing).
	r.Route("/api/billing", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleTenantAdmin))

		r.Get("/", billingHandler.MyBilling)
		r.Get("/invoices/{id}", billingHandler.GetInvoice)
	})

	// The AI assistant: the admin, staff the admin allowed (ai.use) and members of the roles the admin switched on; the service checks which. Answers stream as server-sent events.
	r.Route("/api/ai", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleSuperAdmin, models.RoleTenantAdmin, models.RoleLGUStaff, models.RoleFarmer, models.RoleBuyer, models.RoleSupplier))

		r.Get("/status", aiHandler.Status)
		r.Post("/consent", aiHandler.AcceptConsent)
		r.Delete("/consent", aiHandler.WithdrawConsent)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/chat", aiHandler.Chat)
		r.Get("/conversations", aiHandler.Conversations)
		r.Get("/conversations/{id}", aiHandler.Conversation)
		r.Delete("/conversations/{id}", aiHandler.DeleteConversation)
		// Writes AgriBot proposed: the person answers with Confirm or Cancel (the browser sends only the id).
		r.Get("/actions/{id}", aiHandler.ActionStatus)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/actions/{id}/confirm", aiHandler.ConfirmAction)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/actions/{id}/cancel", aiHandler.CancelAction)
	})

	// Scheduled jobs: called by the scheduler with a shared secret; the route answers 404 unless JOBS_SECRET is set.
	r.With(middleware.RateLimit(5, time.Minute)).Post("/api/internal/jobs/run", jobsHandler.Run)
	// Request and runtime numbers for dashboards and load tests: a bearer token checked by the handler; 404 unless METRICS_TOKEN is set.
	r.Get("/api/internal/metrics", metricsHandler.Serve)

	// Admin / LGU account management routes
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleSuperAdmin, models.RoleLGUStaff, models.RoleTenantAdmin))

		r.Get("/users", adminHandler.ListUsers)
		r.Put("/users/{id}/approve", adminHandler.ApproveUser)
		r.Put("/users/{id}/reject", adminHandler.RejectUser)
		r.Put("/users/{id}/suspend", adminHandler.SuspendUser)
		r.Put("/users/{id}/unsuspend", adminHandler.UnsuspendUser)
		r.Put("/users/{id}/deactivate", adminHandler.DeactivateUser)
	})

	// Audit trail (read-only; there is deliberately no write route)
	r.Route("/api/audit-logs", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleSuperAdmin, models.RoleLGUStaff, models.RoleTenantAdmin))

		r.Get("/", auditHandler.ListAuditLogs)
		r.With(middleware.RateLimit(5, time.Minute)).Get("/export", auditHandler.ExportAuditLogs)
	})

	// Notification routes
	r.Route("/api/notifications", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))

		r.Get("/", notifHandler.ListNotifications)
		r.Get("/unread-count", notifHandler.GetUnreadCount)
		r.Put("/{id}/read", notifHandler.MarkAsRead)
		r.Put("/read-all", notifHandler.MarkAllAsRead)
	})

	// One server-sent event stream per open tab or phone: "something changed for you" (see package events). A busy route that clients
	// retry with backoff, so the limit is counted per process.
	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimitLocal(120, time.Minute)).Get("/api/events", eventsHandler.Stream)
	// The green "online" dot: which of up to 50 people have the app open. Polled by every open screen, so counted per process.
	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimitLocal(30, time.Minute)).Get("/api/presence", eventsHandler.Presence)

	// The privacy notice is public; accepting it needs a session (and is allowed before the notice is accepted).
	r.Get("/api/privacy", authHandler.PrivacyNotice)
	r.With(middleware.JWTAuth(jwtSecret)).Post("/api/privacy/accept", authHandler.AcceptPrivacy)

	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimit(5, time.Hour)).Post("/api/me/delete-request", authHandler.RequestDeletion)

	// A copy of your own data (any role); a few a day is plenty.
	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimit(5, time.Hour)).Get("/api/me/export", exportHandler.Mine)

	// User routes
	r.Route("/api/users", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))

		r.Get("/me", userHandler.GetProfile)
		r.Get("/{id}/public", userHandler.GetPublicProfile)
		r.Put("/me", userHandler.UpdateProfile)
		r.Put("/me/photo", userHandler.UploadPhoto)
		r.Put("/me/password", userHandler.ChangePassword)
		r.Get("/support-contacts", userHandler.ListSupportContacts)
	})

	// Payment proofs and QR codes: private pictures. Upload needs a session; opening needs the signed link that came with the record.
	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimit(30, time.Minute)).Post("/api/files", uploadHandler.PrivateUpload)
	r.With(middleware.RateLimitLocal(120, time.Minute)).Get("/api/files/{id}", uploadHandler.PrivateServe)

	// General file/image upload route
	r.With(middleware.JWTAuth(jwtSecret), middleware.RateLimit(30, time.Minute)).Post("/api/upload", uploadHandler.UploadImage)

	// Produce Marketplace routes
	r.Route("/api/produce", func(r chi.Router) {
		r.With(publicRead).Get("/listings", produceHandler.ListListings)
		r.With(publicRead).Get("/listings/{id}", produceHandler.GetListingByID)

		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(jwtSecret))

			r.With(middleware.RequireRole(models.RoleFarmer)).Post("/listings", produceHandler.CreateListing)
			r.With(middleware.RequireRole(models.RoleFarmer)).Put("/listings/{id}", produceHandler.UpdateListing)
			r.With(middleware.RequireRole(models.RoleFarmer)).Delete("/listings/{id}", produceHandler.DeleteListing)

			r.With(middleware.RequireRole(models.RoleBuyer, models.RoleFarmer), middleware.RateLimit(30, time.Minute)).Post("/transactions", produceHandler.InitiateTransaction)

			r.Get("/transactions", produceHandler.ListTransactions)
			r.Get("/transactions/{id}", produceHandler.GetTransaction)
			r.Put("/transactions/{id}/status", produceHandler.UpdateTransactionStatus)
			r.Post("/transactions/{id}/quote-decision", produceHandler.RespondToQuote)
		})
	})

	// Agri-Supply Store routes
	r.Route("/api/supply", func(r chi.Router) {
		r.With(publicRead).Get("/products", supplyHandler.ListProducts)
		r.With(publicRead).Get("/products/{id}", supplyHandler.GetProductByID)

		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(jwtSecret))

			r.With(middleware.RequireRole(models.RoleSupplier)).Get("/my-products", supplyHandler.ListMyProducts)
			r.With(middleware.RequireRole(models.RoleSupplier)).Post("/products", supplyHandler.CreateProduct)
			r.With(middleware.RequireRole(models.RoleSupplier)).Put("/products/{id}", supplyHandler.UpdateProduct)
			r.With(middleware.RequireRole(models.RoleSupplier)).Delete("/products/{id}", supplyHandler.DeleteProduct)

			r.With(middleware.RequireRole(models.RoleFarmer, models.RoleBuyer), middleware.RateLimit(30, time.Minute)).Post("/orders", supplyHandler.CreateOrder)
			r.Get("/orders/{id}", supplyHandler.GetOrder)

			r.Get("/orders", supplyHandler.ListOrders)
			r.Put("/orders/{id}/status", supplyHandler.UpdateOrderStatus)
			// Payment status: supplier confirms COD receipt; future: gateway webhook for online payments.
			r.Put("/orders/{id}/payment-status", supplyHandler.UpdatePaymentStatus)
			r.Put("/orders/{id}/payment-ref", supplyHandler.SubmitPaymentRef)
			r.Post("/orders/{id}/quote-decision", supplyHandler.RespondToQuote)
		})
	})

	// Philippine Standard Geographic Code (public read; cacheable by dataset version).
	r.Route("/api/locations", func(r chi.Router) {
		r.Use(middleware.RateLimitLocal(240, time.Minute)) // a busy public read: counted per process
		r.Get("/", locationHandler.Children)
		r.Get("/version", locationHandler.Version)
		r.Get("/search", locationHandler.Search)
		r.Get("/{code}", locationHandler.Get)
	})

	// Crop catalog (public read) and crop requests from municipalities.
	r.With(publicRead).Get("/api/crops", cropHandler.ListActive)
	r.Route("/api/crop-requests", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin))

		r.Get("/", cropHandler.ListRequests)
		r.With(middleware.RateLimit(10, time.Minute)).Post("/", cropHandler.CreateRequest)
		r.With(middleware.RequireRole(models.RoleSuperAdmin)).Get("/pending-count", cropHandler.PendingCount)
		r.With(middleware.RequireRole(models.RoleSuperAdmin)).Put("/{id}/approve", cropHandler.Approve)
		r.With(middleware.RequireRole(models.RoleSuperAdmin)).Put("/{id}/reject", cropHandler.Reject)
	})

	// Price alerts: members follow a crop and are notified when its price moves.
	r.Route("/api/price-watches", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer, models.RoleBuyer, models.RoleSupplier))

		r.Get("/", priceWatchHandler.List)
		r.Post("/", priceWatchHandler.Create)
		r.Put("/{id}", priceWatchHandler.Update)
		r.Delete("/{id}", priceWatchHandler.Delete)
	})

	// Market Price Monitoring routes
	r.Route("/api/market-prices", func(r chi.Router) {
		r.With(publicRead).Get("/", priceHandler.ListHistory)
		r.With(publicRead).Get("/latest", priceHandler.GetLatestPrice)
		r.With(publicRead).Get("/reference", priceHandler.Reference)

		// LGU staff / Admin role can record daily crop prices
		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(jwtSecret))
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin)).Post("/", priceHandler.CreateRecord)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin), middleware.RateLimit(10, time.Minute)).Post("/bulk", priceHandler.CreateBulk)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin)).Put("/{id}", priceHandler.UpdateRecord)
			// The Platform Admin may hide a wrong record, never create or edit one.
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Delete("/{id}", priceHandler.DeleteRecord)
		})
	})

	// Farm Income & Expense Tracker routes
	r.Route("/api/finances", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer))

		r.Get("/entries", financialHandler.ListEntries)
		r.Post("/entries", financialHandler.CreateEntry)
		r.Delete("/entries/{id}", financialHandler.DeleteEntry)
		r.Get("/summary", financialHandler.GetSummary)
	})

	// Farm calendar: a farmer's own planned and finished farm work
	r.Route("/api/farm-calendar", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer))

		r.Get("/activities", farmCalendarHandler.List)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/activities", farmCalendarHandler.Create)
		r.Put("/activities/{id}", farmCalendarHandler.Update)
		r.Post("/activities/{id}/done", farmCalendarHandler.SetDone)
		r.Delete("/activities/{id}", farmCalendarHandler.Delete)
	})

	// Field report: a farmer's drawn field is checked and read in memory only (never stored). One analysis is slow and costly, so each farmer has a few an hour (FieldReportService.SetLimit, counted per person); this address limit only stops a flood.
	r.Route("/api/field-report", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer))

		r.With(middleware.RateLimit(120, time.Hour)).Post("/analyze", fieldReportHandler.Analyze)
	})

	// Farms: a farmer marks a farm on the map and sends it to their municipality. The outline is a land location: only the owner reads it here.
	r.Route("/api/farms", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer))

		r.Get("/", farmHandler.List)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/", farmHandler.Create)
		r.Get("/{id}", farmHandler.Get)
		r.With(middleware.RateLimit(60, time.Minute)).Put("/{id}", farmHandler.Update)
		r.Delete("/{id}", farmHandler.Delete)
		r.With(middleware.RateLimit(30, time.Hour)).Post("/{id}/submit", farmHandler.Submit)
	})

	// The municipality team's farm verification (permission farms.verify, checked by the service; the Platform Admin has no access).
	r.Route("/api/lgu/farms", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleTenantAdmin, models.RoleLGUStaff))
		r.With(middleware.RateLimit(120, time.Minute)).Get("/", farmHandler.TeamList)
		r.With(middleware.RateLimit(120, time.Minute)).Get("/pending-count", farmHandler.PendingCount)
		r.With(middleware.RateLimit(60, time.Minute)).Get("/stats", farmHandler.Stats)
		r.With(middleware.RateLimit(10, time.Hour)).Get("/export", farmHandler.Export)
		r.With(middleware.RateLimit(60, time.Minute)).Get("/assist", farmHandler.AssistList)
		r.With(middleware.RateLimit(60, time.Minute)).Get("/assist/farmers", farmHandler.AssistFarmers)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/assist", farmHandler.AssistCreate)
		r.With(middleware.RateLimit(60, time.Minute)).Put("/assist/{id}", farmHandler.AssistUpdate)
		r.With(middleware.RateLimit(60, time.Minute)).Delete("/assist/{id}", farmHandler.AssistDelete)
		r.With(middleware.RateLimit(120, time.Minute)).Get("/{id}", farmHandler.TeamGet)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/{id}/verify", farmHandler.Verify)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/{id}/reject", farmHandler.Reject)
		r.With(middleware.RateLimit(60, time.Minute)).Post("/{id}/revoke", farmHandler.Revoke)
	})

	// Rotation planner: a farmer's own planning aid. Suggesting stores nothing; keeping a plan adds activities to the farmer's calendar.
	r.Route("/api/rotation-planner", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Use(middleware.RequireRole(models.RoleFarmer))

		r.Get("/crops", rotationHandler.Crops)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/suggest", rotationHandler.Suggest)
		r.With(middleware.RateLimit(10, time.Minute)).Post("/apply", rotationHandler.Apply)
	})

	// Government Program Application & Tracking routes
	r.Route("/api/programs", func(r chi.Router) {
		r.With(publicRead).Get("/", programHandler.ListPrograms)
		r.With(publicRead).Get("/{id}", programHandler.GetProgramByID)

		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(jwtSecret))

			// Farmer endpoints
			r.With(middleware.RequireRole(models.RoleFarmer)).Post("/{id}/applications", programHandler.SubmitApplication)
			r.With(middleware.RequireRole(models.RoleFarmer)).Get("/applications/my", programHandler.ListApplicationsByFarmer)

			// Beneficiary list PDF: view is checked per program in the service; changes are staff/admin only.
			r.Get("/{id}/list", programHandler.DownloadList)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Put("/{id}/list", programHandler.UploadList)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Delete("/{id}/list", programHandler.RemoveList)

			// LGU / Admin endpoints
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Post("/", programHandler.CreateProgram)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Put("/{id}/status", programHandler.UpdateProgramStatus)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Get("/drafts", programHandler.ListDrafts)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Delete("/{id}", programHandler.DeleteDraft)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Get("/{id}/applications", programHandler.ListApplicationsByProgram)
			r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Put("/applications/{appId}/status", programHandler.ReviewApplication)
		})
	})

	// Learn & Field Guides: signed-in, approved accounts; the service decides who may read or write which guide.
	r.Route("/api/guides", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Get("/", guideHandler.List)
		r.Get("/{id}", guideHandler.Get)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/", guideHandler.Create)
		r.With(middleware.RateLimit(60, time.Minute)).Put("/{id}", guideHandler.Update)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/{id}/publish", guideHandler.Publish)
		r.With(middleware.RateLimit(30, time.Minute)).Post("/{id}/archive", guideHandler.Archive)
	})

	// Community Hub routes
	r.Route("/api/community", func(r chi.Router) {
		// Public pages, but a signed-in caller is recognised (own reactions, no blocked people, the Following filter).
		r.With(middleware.OptionalJWTAuth(jwtSecret)).Get("/posts", communityHandler.ListPosts)
		r.With(middleware.OptionalJWTAuth(jwtSecret)).Get("/posts/{id}/comments", communityHandler.ListCommentsByPost)
		r.Get("/posts/{id}/reactions", communityHandler.GetPostReactions)

		r.Group(func(r chi.Router) {
			r.Use(middleware.JWTAuth(jwtSecret))

			// /my must be registered before /{id} to avoid being matched as a param
			// Profiles: signed-in, approved accounts only (the service decides visibility). "me" is your own.
			r.With(middleware.RateLimit(60, time.Minute)).Get("/profiles/{id}", profileHandler.Get)
			r.With(middleware.RateLimit(60, time.Minute)).Get("/profiles/{id}/posts", profileHandler.Posts)
			r.Put("/profiles/me", profileHandler.UpdateMine)
			r.With(middleware.RateLimit(60, time.Minute)).Get("/profiles/{id}/offers", profileHandler.Offers)
			r.With(middleware.RateLimit(60, time.Minute)).Post("/profiles/{id}/follow", profileHandler.Follow)
			r.With(middleware.RateLimit(60, time.Minute)).Delete("/profiles/{id}/follow", profileHandler.Unfollow)
			r.Get("/blocks", profileHandler.Blocked)
			r.With(middleware.RateLimit(30, time.Minute)).Post("/blocks/{id}", profileHandler.Block)
			r.With(middleware.RateLimit(30, time.Minute)).Delete("/blocks/{id}", profileHandler.Unblock)
			r.With(middleware.RateLimit(30, time.Minute)).Get("/people", profileHandler.Search)
			r.With(middleware.RateLimit(10, time.Hour)).Post("/reports", profileHandler.Report)

			r.Get("/posts/my", communityHandler.ListMyPosts)
			r.Get("/posts/{id}", communityHandler.GetPostByID)

			r.Post("/posts", communityHandler.CreatePost)
			r.Put("/posts/{id}", communityHandler.UpdatePost)
			r.Delete("/posts/{id}", communityHandler.DeletePost)
			r.Post("/posts/{id}/react", communityHandler.ReactToPost)
			r.Post("/posts/{id}/upvote", communityHandler.ToggleUpvote)
			r.Post("/posts/{id}/comments", communityHandler.CreateComment)
		})
	})

	// LGU Regional Monitoring Dashboard routes
	r.Route("/api/lgu", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.With(middleware.RequireRole(models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin)).Get("/dashboard", analyticsHandler.GetLGUDashboard)
	})

	// Chat routes
	r.Route("/api/chat", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))

		r.Post("/conversations", chatHandler.CreateConversation)
		r.Get("/conversations", chatHandler.ListConversations)
		r.Get("/conversations/{id}", chatHandler.GetConversation)
		r.Get("/conversations/{id}/messages", chatHandler.ListMessages)
		r.With(middleware.RateLimit(120, time.Minute)).Post("/conversations/{id}/messages", chatHandler.SendMessage)
		r.Put("/conversations/{id}/read", chatHandler.MarkAsRead)
		r.Get("/unread-count", chatHandler.GetUnreadCount)
	})

	// Notifications on a device (Web Push): any signed-in person manages their own devices.
	r.Route("/api/push", func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret))
		r.Get("/config", pushHandler.Config)
		r.With(middleware.RateLimit(20, time.Minute)).Post("/subscriptions", pushHandler.Subscribe)
		r.With(middleware.RateLimit(30, time.Minute)).Delete("/subscriptions", pushHandler.Unsubscribe)
	})

	// Serve uploaded files
	fileServer := http.StripPrefix("/uploads/", http.FileServer(fileOnlyFS{http.Dir(uploadDir)}))
	r.Get("/uploads/*", fileServer.ServeHTTP) // GET and HEAD only: the file server would answer any method
	r.Head("/uploads/*", fileServer.ServeHTTP)

	return r
}
