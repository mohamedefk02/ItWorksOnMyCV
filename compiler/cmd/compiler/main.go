package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/cvtailor/compiler/internal/runner"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}
	baseDir := os.Getenv("BUILD_DIR")
	if baseDir == "" {
		baseDir = "/tmp/builds"
	}
	_ = os.MkdirAll(baseDir, 0o700)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		_, hasPDF := exec.LookPath("pdflatex")
		_, hasXe := exec.LookPath("xelatex")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   "ok",
			"pdflatex": hasPDF == nil,
			"xelatex":  hasXe == nil,
		})
	})

	mux.HandleFunc("POST /compile", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 55*1024*1024)
		var req runner.CompileRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(runner.CompileResponse{Success: false, Error: "invalid compile request JSON"})
			return
		}
		res := runner.Compile(r.Context(), baseDir, req)
		log.Info("compile_finished", "engine", res.Engine, "success", res.Success, "pages", res.PageCount, "warnings", len(res.Warnings))
		w.Header().Set("Content-Type", "application/json")
		if !res.Success {
			w.WriteHeader(http.StatusUnprocessableEntity)
		}
		_ = json.NewEncoder(w).Encode(res)
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      90 * time.Second,
	}
	log.Info("compiler service listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Error("compiler exited", "error", err)
		os.Exit(1)
	}
}
