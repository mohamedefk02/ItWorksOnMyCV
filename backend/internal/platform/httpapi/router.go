package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
)

// DBPinger checks database reachability for the readiness endpoint.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// Dependencies holds shared dependencies injected into the HTTP router.
type Dependencies struct {
	Logger             *slog.Logger
	DB                 DBPinger
	CORSAllowedOrigins []string
	Version            string
	MountV1            func(api chi.Router)
}

type healthResponse struct {
	Status   string            `json:"status"`
	Version  string            `json:"version"`
	Services map[string]string `json:"services"`
}

// NewRouter builds the Chi router with middleware, health checks, and the /api/v1 group.
func NewRouter(deps Dependencies) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(120 * time.Second))
	if deps.Logger != nil {
		r.Use(RequestLogger(deps.Logger))
	}
	if len(deps.CORSAllowedOrigins) > 0 {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins:   deps.CORSAllowedOrigins,
			AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID"},
			AllowCredentials: true,
			MaxAge:           300,
		}))
	}

	r.Get("/health", healthHandler(deps))

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", healthHandler(deps))
		if deps.MountV1 != nil {
			deps.MountV1(api)
		}
	})

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotFound, "NOT_FOUND", "route not found", nil)
	})

	return r
}

func healthHandler(deps Dependencies) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		services := map[string]string{
			"database": "not_configured",
		}
		overall := "ok"
		statusCode := http.StatusOK

		if deps.DB != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := deps.DB.Ping(ctx); err != nil {
				services["database"] = "unavailable"
				overall = "degraded"
				statusCode = http.StatusServiceUnavailable
			} else {
				services["database"] = "ok"
			}
		}

		WriteJSON(w, statusCode, healthResponse{
			Status:   overall,
			Version:  deps.Version,
			Services: services,
		})
	}
}
