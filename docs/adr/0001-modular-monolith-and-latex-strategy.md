# ADR 0001: Modular Monolith, Evidence Grounding, and Deterministic LaTeX Splicing

## Status
Accepted (2026-12-22)

## Context
CV Tailor ingests arbitrary LaTeX master CVs, researches target companies, analyzes job descriptions, matches evidence, generates tailored CV content using Gemini, and compiles PDFs without altering the original visual design or inventing user facts.

## Decisions
1. **Modular Monolith (Go + Chi + pgx/v5 + sqlc + goose)**: Keep domain logic separated in `backend/internal/<module>` without introducing microservices, Kafka/RabbitMQ, or Kubernetes. Migrations are embedded via `go:embed` and run via `goose/v3`.
2. **File Storage Boundary**: Large and immutable artifacts (`.tex`, `.sty`, `.cls`, fonts, images, PDFs, ZIPs, compile logs) live on disk under `DATA_DIR` behind a `storage.Store` interface; PostgreSQL stores metadata, structured JSONB payloads, and relative paths.
3. **3-Tier Deterministic LaTeX Preservation**:
   - Tier 1: Explicit `% CVTAILOR:BEGIN <id>` / `% CVTAILOR:END <id>` markers.
   - Tier 2: Span-indexed Go tokenizer supporting nested braces, escapes, `\input{}` graphs, and common resume macros.
   - Tier 3: User-guided region mapping fallback when automatic parsing has low confidence.
   - Gemini never generates raw LaTeX documents. It returns structured JSON linked to `cv_facts` IDs; Go escapes special characters and splices only approved byte ranges into a cloned directory.
4. **Isolated Compiler Service**: A separate `compiler` container on an `internal: true` Docker network (no internet egress, no Docker socket mounted in the backend) executes `pdflatex` / `xelatex` as non-root with `-no-shell-escape`, static directive scanning, and resource limits.
5. **Single-User First, Multi-User Ready**: Root tables carry `user_id` foreign keys from Milestone 1 while MVP auth uses a seeded single user with `argon2id` + HTTP-only session cookies.
