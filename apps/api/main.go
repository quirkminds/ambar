// Command api is the Ambar backend: one binary, configured by environment variables (see .env.example).
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"ambar/api/auth"
	"ambar/api/billing"
	"ambar/api/mail"
	"ambar/api/migrations"
	"ambar/api/oauth"
	"ambar/api/photos"
	"ambar/api/storage"
	"ambar/api/uploads"
)

func main() {
	migrate := flag.Bool("migrate", false, "apply database migrations and exit")
	flag.Parse()

	// The service environment takes precedence over local development settings.
	_ = godotenv.Load(".env.local")

	var err error
	if *migrate {
		err = migrateDatabase()
	} else {
		err = run(context.Background(), os.Getenv)
	}
	if err != nil {
		slog.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func migrateDatabase() error {
	env, err := requireEnv(os.Getenv, "DATABASE_URL")
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := openDatabase(ctx, env["DATABASE_URL"])
	if err != nil {
		return err
	}
	defer db.Close()

	return migrations.Up(ctx, db)
}

func openDatabase(ctx context.Context, url string) (*pgxpool.Pool, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		// The parse error can echo the URL, password included.
		return nil, errors.New("DATABASE_URL is not a valid connection string")
	}
	return db, nil
}

func run(ctx context.Context, getenv func(string) string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := newLogger(getenv("LOG_FORMAT"))
	slog.SetDefault(logger)

	// No defaults: addresses and credentials come only from the environment (.env.local in development).
	env, err := requireEnv(getenv, "ADDR", "DATABASE_URL", "APP_URL", "ALLOWED_ORIGINS")
	if err != nil {
		return err
	}

	addr, databaseURL, appURL := env["ADDR"], env["DATABASE_URL"], env["APP_URL"]
	// The app that receives the sign-in link. An https URL means production: every secret must be set.
	production := strings.HasPrefix(appURL, "https://")

	secret, err := authSecret(getenv("AUTH_SECRET"), production)
	if err != nil {
		return err
	}

	mailer, err := newMailer(getenv("RESEND_API_KEY"), getenv("MAIL_FROM"), production)
	if err != nil {
		return err
	}

	providers, err := oauthProviders(getenv)
	if err != nil {
		return err
	}

	bucket, err := mediaStorage(getenv, production)
	if err != nil {
		return err
	}

	processing, err := photoTools(ctx, bucket != nil, production)
	if err != nil {
		return err
	}

	db, err := openDatabase(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	if err := migrations.Up(ctx, db); err != nil {
		return err
	}

	payments, err := billing.New(db, strings.TrimSuffix(appURL, "/"), getenv("STRIPE_SECRET_KEY"), getenv("STRIPE_WEBHOOK_SECRET"), getenv("STRIPE_PRICE_PLUS_MONTHLY"))
	if err != nil {
		return err
	}

	authService := auth.NewService(db, mailer, secret, appURL)

	var uploadService *uploads.Service
	if bucket != nil {
		uploadService = uploads.NewService(db, bucket)
	}

	go cleanupLoop(ctx, authService, uploadService)
	if payments != nil {
		go payments.Run(ctx)
	}

	// Workers stop with ctx; run waits for them before closing the pool.
	workersDone := make(chan struct{})
	if uploadService != nil && processing {
		go func() {
			uploadService.Work(ctx, uploadWorkers)
			close(workersDone)
		}()
	} else {
		close(workersDone)
	}

	defer func() { <-workersDone }()

	handler := newRouter(&api{
		logger:         logger,
		db:             db,
		auth:           authService,
		billing:        payments,
		uploads:        uploadService,
		providers:      providers,
		appURL:         strings.TrimSuffix(appURL, "/"),
		allowedOrigins: splitList(env["ALLOWED_ORIGINS"]),
		// Only "true" when the Cloudflare Tunnel is the only way in (see realIP).
		trustProxy:   getenv("TRUST_PROXY") == "true",
		secureCookie: production,
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	serveErr := make(chan error, 1)

	go func() {
		logger.Info("api listening", "addr", addr, "production", production)
		serveErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	// Let in-flight requests finish before exiting.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	logger.Info("api stopped cleanly")

	return nil
}

// oauthProviders turns on each sign-in provider whose client id and secret are both set. The redirect URI
// is API_URL/v1/auth/oauth/<name>/callback and must be registered at the provider exactly like that.
func oauthProviders(getenv func(string) string) (map[string]*oauth.Provider, error) {
	type credentials struct {
		name, id, secret string
		build            func(id, secret, redirectURL string, ep oauth.Endpoints) *oauth.Provider
		endpoints        oauth.Endpoints
	}

	all := []credentials{
		{"google", getenv("GOOGLE_CLIENT_ID"), getenv("GOOGLE_CLIENT_SECRET"), oauth.Google, oauth.GoogleEndpoints},
		{"github", getenv("GITHUB_CLIENT_ID"), getenv("GITHUB_CLIENT_SECRET"), oauth.GitHub, oauth.GitHubEndpoints},
	}

	apiURL := strings.TrimSuffix(getenv("API_URL"), "/")
	providers := map[string]*oauth.Provider{}

	for _, c := range all {
		key := strings.ToUpper(c.name)

		switch {
		case c.id == "" && c.secret == "":
			continue
		case c.id == "" || c.secret == "":
			return nil, fmt.Errorf("set both %s_CLIENT_ID and %s_CLIENT_SECRET, or neither", key, key)
		case apiURL == "":
			return nil, fmt.Errorf("API_URL is required with %s sign-in: it builds the redirect URI", c.name)
		}

		redirectURL := apiURL + "/v1/auth/oauth/" + c.name + "/callback"
		providers[c.name] = c.build(c.id, c.secret, redirectURL, c.endpoints)

		slog.Info("sign-in provider on", "provider", c.name, "redirect_uri", redirectURL)
	}

	return providers, nil
}

// cleanupLoop runs the hourly cleanups once at start and then every auth.CleanupEvery until ctx ends.
// uploadService is nil when storage isn't configured.
func cleanupLoop(ctx context.Context, service *auth.Service, uploadService *uploads.Service) {
	ticker := time.NewTicker(auth.CleanupEvery)
	defer ticker.Stop()

	for {
		challenges, sessions, err := service.Cleanup(ctx)
		if err != nil {
			slog.WarnContext(ctx, "auth cleanup failed", "err", err)
		} else if challenges > 0 || sessions > 0 {
			slog.InfoContext(ctx, "auth cleanup", "event", "auth.cleanup", "challenges", challenges, "sessions", sessions)
		}

		if uploadService != nil {
			expired, deleted, err := uploadService.Cleanup(ctx)
			if err != nil {
				slog.WarnContext(ctx, "upload cleanup failed", "err", err)
			} else if expired > 0 || deleted > 0 {
				slog.InfoContext(ctx, "upload cleanup", "event", "upload.expired", "expired", expired, "deleted", deleted)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// uploadWorkers is how many photos are processed at once: each runs libvips on one core.
const uploadWorkers = 2

// photoTools checks libvips, which processing runs. Production refuses to start without it; development
// warns and leaves uploads in "uploaded" (nothing processes them).
func photoTools(ctx context.Context, storage, production bool) (bool, error) {
	if !storage {
		return false, nil
	}

	if err := photos.CheckTools(ctx); err != nil {
		if production {
			return false, fmt.Errorf("photo processing: %w (install libvips-tools)", err)
		}

		slog.WarnContext(ctx, "photo processing off: uploads stay uploaded", "err", err)

		return false, nil
	}

	return true, nil
}

// mediaStorage connects to the R2 bucket when its four variables are set. Development may run without it
// (uploads then answer 503); production refuses to start.
func mediaStorage(getenv func(string) string, production bool) (*storage.Client, error) {
	keys := []string{"R2_ENDPOINT", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY", "R2_BUCKET"}
	values := make(map[string]string, len(keys))

	var missing []string

	for _, key := range keys {
		if values[key] = getenv(key); values[key] == "" {
			missing = append(missing, key)
		}
	}

	switch {
	case len(missing) == 0:
		if !strings.HasPrefix(values["R2_ENDPOINT"], "https://") {
			return nil, errors.New("R2_ENDPOINT must be the bucket's https S3 endpoint")
		}

		return storage.New(values["R2_ENDPOINT"], values["R2_ACCESS_KEY_ID"], values["R2_SECRET_ACCESS_KEY"], values["R2_BUCKET"]), nil
	case production:
		return nil, fmt.Errorf("missing %s: media storage is required in production", strings.Join(missing, ", "))
	case len(missing) < len(keys):
		return nil, fmt.Errorf("set all of R2_ENDPOINT, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY and R2_BUCKET, or none (missing %s)", strings.Join(missing, ", "))
	}

	slog.Warn("R2_* unset: uploads are off")

	return nil, nil
}

// authSecret keys the sign-in code hashes. Development gets a random one per run (codes from a previous
// run stop working, which is fine there).
func authSecret(value string, production bool) ([]byte, error) {
	if len(value) >= 32 {
		return []byte(value), nil
	}

	if production {
		return nil, errors.New("AUTH_SECRET must be set to at least 32 random characters")
	}

	secret := make([]byte, 32)
	_, _ = rand.Read(secret)

	return secret, nil
}

// newMailer: Resend when configured; otherwise the console, which production refuses.
func newMailer(apiKey, from string, production bool) (auth.Mailer, error) {
	if apiKey != "" && from != "" {
		return mail.NewResend(apiKey, from), nil
	}

	if production {
		return nil, errors.New("RESEND_API_KEY and MAIL_FROM are required in production")
	}

	slog.Warn("RESEND_API_KEY unset: sign-in emails are printed to the console")

	return mail.Console{}, nil
}

// newLogger writes JSON for the VPS log collector (LOG_FORMAT=json) or readable text.
func newLogger(format string) *slog.Logger {
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, nil))
	}

	return slog.New(slog.NewTextHandler(os.Stdout, nil))
}

// requireEnv reads the variables that have no default, naming every missing one at once.
func requireEnv(getenv func(string) string, keys ...string) (map[string]string, error) {
	values := make(map[string]string, len(keys))

	var missing []string

	for _, key := range keys {
		if values[key] = getenv(key); values[key] == "" {
			missing = append(missing, key)
		}
	}

	if len(missing) > 0 {
		return nil, fmt.Errorf("missing %s: copy .env.example to .env.local (development) or set them in the service environment", strings.Join(missing, ", "))
	}

	return values, nil
}

func splitList(value string) []string {
	var items []string

	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}

	return items
}
