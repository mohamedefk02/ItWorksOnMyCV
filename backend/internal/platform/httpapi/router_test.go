package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type stubDB struct {
	err error
}

func (s stubDB) Ping(_ context.Context) error { return s.err }

func TestHealthEndpoint(t *testing.T) {
	tests := []struct {
		name           string
		db             DBPinger
		wantStatusCode int
		wantStatus     string
		wantDBState    string
	}{
		{
			name:           "healthy database",
			db:             stubDB{err: nil},
			wantStatusCode: http.StatusOK,
			wantStatus:     "ok",
			wantDBState:    "ok",
		},
		{
			name:           "unavailable database",
			db:             stubDB{err: errors.New("connection refused")},
			wantStatusCode: http.StatusServiceUnavailable,
			wantStatus:     "degraded",
			wantDBState:    "unavailable",
		},
		{
			name:           "no database configured",
			db:             nil,
			wantStatusCode: http.StatusOK,
			wantStatus:     "ok",
			wantDBState:    "not_configured",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(Dependencies{
				DB:      tt.db,
				Version: "0.1.0-test",
			})
			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatusCode {
				t.Fatalf("status code = %d, want %d", rec.Code, tt.wantStatusCode)
			}
			var body healthResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if body.Status != tt.wantStatus {
				t.Fatalf("status = %q, want %q", body.Status, tt.wantStatus)
			}
			if body.Services["database"] != tt.wantDBState {
				t.Fatalf("database = %q, want %q", body.Services["database"], tt.wantDBState)
			}
		})
	}
}

func TestNotFoundEnvelope(t *testing.T) {
	router := NewRouter(Dependencies{Version: "0.1.0-test"})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status code = %d, want 404", rec.Code)
	}
	var env ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v", err)
	}
	if env.Error.Code != "NOT_FOUND" {
		t.Fatalf("error code = %q, want NOT_FOUND", env.Error.Code)
	}
}
