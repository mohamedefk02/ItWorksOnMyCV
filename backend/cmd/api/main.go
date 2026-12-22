package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cvtailor/backend/internal/applications"
	"github.com/cvtailor/backend/internal/auth"
	"github.com/cvtailor/backend/internal/compiler"
	"github.com/cvtailor/backend/internal/config"
	"github.com/cvtailor/backend/internal/gemini"
	"github.com/cvtailor/backend/internal/mastercv"
	"github.com/cvtailor/backend/internal/platform/db"
	"github.com/cvtailor/backend/internal/platform/httpapi"
	"github.com/cvtailor/backend/internal/platform/logger"
	"github.com/cvtailor/backend/internal/research"
	"github.com/cvtailor/backend/internal/storage"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const appVersion = "1.0.0"

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic("failed to load config: " + err.Error())
	}

	log := logger.New(cfg.AppEnv, cfg.LogLevel)
	log.Info("starting cvtailor backend", "env", cfg.AppEnv, "version", appVersion)

	store, err := storage.NewLocalStore(cfg.DataDir)
	if err != nil {
		log.Error("failed to initialize storage", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var pool *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		pool, err = db.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Error("database connection failed", "error", err)
			os.Exit(1)
		}
		defer pool.Close()
		log.Info("connected to postgresql")

		if cfg.AutoMigrate {
			if err := db.RunMigrations(pool); err != nil {
				log.Error("database migration failed", "error", err)
				os.Exit(1)
			}
			log.Info("database migrations applied")
		}
	} else {
		log.Warn("DATABASE_URL is empty; running without database connection")
	}

	compClient := compiler.NewClient(cfg.CompilerURL)
	geminiClient := gemini.NewClient(cfg.GeminiAPIKey, cfg.GeminiModelFast, cfg.GeminiModelReasoning, pool)
	searchProvider := research.NewProvider(cfg.SearchProvider, cfg.SearchAPIKey)

	var pinger httpapi.DBPinger
	var mountV1 func(api chi.Router)
	if pool != nil {
		pinger = pool
		authSvc := auth.NewService(pool, cfg.AppEnv == "production")
		if _, err := authSvc.EnsureAdminUser(ctx, cfg.AdminEmail, cfg.AdminPassword); err != nil {
			log.Warn("could not seed admin user", "error", err)
		} else {
			log.Info("single-user account ready", "email", cfg.AdminEmail)
		}

		authH := auth.NewHandler(authSvc)
		mcvH := mastercv.NewHandler(pool, store, compClient)
		appH := applications.NewHandler(pool, store, geminiClient, searchProvider, compClient)

		mountV1 = func(api chi.Router) {
			api.Post("/auth/login", authH.Login)
			api.Post("/auth/logout", authH.Logout)
			api.Get("/auth/me", authH.Me)

			api.Group(func(pr chi.Router) {
				pr.Use(authSvc.RequireAuth)

				// Master CV & templates
				pr.Post("/master-cvs", mcvH.Create)
				pr.Get("/master-cvs", mcvH.List)
				pr.Get("/master-cvs/{id}", mcvH.Get)
				pr.Post("/master-cvs/{id}/versions", mcvH.UploadVersion)
				pr.Post("/master-cvs/{id}/versions/edit", mcvH.CreateEditedVersion)
				pr.Post("/master-cvs/{id}/active-version", mcvH.SetActiveVersion)

				pr.Get("/cv-versions/{versionId}", mcvH.GetVersion)
				pr.Get("/cv-versions/{versionId}/files", mcvH.GetVersionFiles)
				pr.Put("/cv-versions/{versionId}/region-map", mcvH.UpdateRegionMap)
				pr.Post("/cv-versions/{versionId}/reparse", mcvH.Reparse)
				pr.Get("/cv-versions/{versionId}/facts", mcvH.GetFacts)
				pr.Patch("/cv-versions/{versionId}/facts/{factId}", mcvH.UpdateFact)
				pr.Post("/cv-versions/{versionId}/compile", mcvH.TriggerCompile)
				pr.Get("/cv-versions/{versionId}/pdf", mcvH.GetPDF)

				pr.Get("/templates", mcvH.ListTemplates)
				pr.Post("/templates", mcvH.CreateTemplate)

				// Applications & ingestion
				pr.Post("/applications", appH.Create)
				pr.Get("/applications", appH.List)
				pr.Get("/applications/{id}", appH.Get)
				pr.Patch("/applications/{id}", appH.Update)
				pr.Delete("/applications/{id}", appH.Delete)

				pr.Post("/applications/{id}/ingest/text", appH.IngestText)
				pr.Post("/applications/{id}/ingest/url", appH.IngestURL)
				pr.Post("/applications/{id}/ingest/file", appH.IngestFile)
				pr.Put("/applications/{id}/job-description", appH.UpdateJobDescription)

				// Research, analysis & matching
				pr.Post("/applications/{id}/research", appH.RunResearch)
				pr.Get("/applications/{id}/research", appH.GetResearch)
				pr.Post("/applications/{id}/analyze-job", appH.AnalyzeJob)
				pr.Get("/applications/{id}/job-analysis", appH.GetJobAnalysis)
				pr.Post("/applications/{id}/match", appH.RunMatch)
				pr.Get("/applications/{id}/matching", appH.GetMatch)

				// Generation, editor, compilation & export
				pr.Post("/applications/{id}/generate", appH.Generate)
				pr.Get("/applications/{id}/generated", appH.ListGenerated)

				pr.Get("/generated-versions/{genVerId}", appH.GetGeneratedVersion)
				pr.Patch("/generated-versions/{genVerId}", appH.UpdateGeneratedVersion)
				pr.Post("/generated-versions/{genVerId}/sections/{sectionKey}/regenerate", appH.RegenerateSection)
				pr.Post("/generated-versions/{genVerId}/render-compile", appH.RenderAndCompile)
				pr.Get("/generated-versions/{genVerId}/source", appH.GetSource)
				pr.Put("/generated-versions/{genVerId}/source", appH.PutSource)
				pr.Get("/generated-versions/{genVerId}/pdf", appH.GetPDF)
				pr.Post("/generated-versions/{genVerId}/approve", appH.Approve)
				pr.Get("/generated-versions/{genVerId}/export/{type}", appH.Export)

				// Usage observability
				pr.Get("/usage", appH.GetUsage)
			})
		}
	}

	router := httpapi.NewRouter(httpapi.Dependencies{
		Logger:             log,
		DB:                 pinger,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		Version:            appVersion,
		MountV1:            mountV1,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.APIPort,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      150 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		log.Error("server exited with error", "error", err)
		os.Exit(1)
	case <-ctx.Done():
		log.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		log.Info("server stopped cleanly")
	}
}
