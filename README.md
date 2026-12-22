# CV Tailor

Evidence-driven, layout-preserving AI CV customization platform.

- **Backend**: Go (`chi/v5`, `pgx/v5`, `goose/v3`, `google.golang.org/genai`)
- **Compiler**: Isolated TeX Live HTTP microservice (`pdflatex` + `xelatex`, `-no-shell-escape`, `internal: true` network, read-only rootfs)
- **Database**: PostgreSQL 16 (host port `5433` by default to avoid local Windows Postgres conflicts)
- **Frontend**: Next.js 15 (App Router, TypeScript, Tailwind CSS v4, shadcn/ui-style primitives, CodeMirror 6, PDF.js, React Hook Form + Zod)

## Configuration

Copy `.env.example` to `.env` and fill in:

- `ADMIN_EMAIL` / `ADMIN_PASSWORD` — single-user login seeded automatically on backend startup
- `SESSION_SECRET` — random 32+ char string for production
- `GEMINI_API_KEY` — Google Gemini API key (server-side only)
- `SEARCH_PROVIDER` (`tavily` | `brave` | `serper`) and `SEARCH_API_KEY` — for grounded company research

## Run Everything via Docker Compose

```powershell
docker compose up --build
```

Services:
- Frontend: `http://localhost:3000`
- Backend API: `http://localhost:8080`
- PostgreSQL: `localhost:5433` (internal: `postgres:5432`)
- Isolated LaTeX Compiler: internal-only network (`http://compiler:8090`, no internet egress)

## Run Natively During Development

1. Start Postgres (and optionally the compiler container):
   ```powershell
   docker compose up -d postgres compiler
   ```
2. Terminal 1 — Backend API:
   ```powershell
   cd backend
   $env:DATABASE_URL="postgres://cvtailor:cvtailor_dev_password@127.0.0.1:5433/cvtailor?sslmode=disable"
   $env:COMPILER_URL="http://localhost:8090" # if running compiler natively or exposed
   $env:ADMIN_PASSWORD="your_password"
   $env:GEMINI_API_KEY="your_gemini_key"
   $env:SEARCH_API_KEY="your_search_key"
   go run ./cmd/api
   ```
3. Terminal 2 — Frontend:
   ```powershell
   cd frontend
   npm run dev
   ```

## Tests

```powershell
cd backend; go test -v ./...
cd compiler; go test -v ./...
cd frontend; npm run typecheck; npm run build
```

## Architecture & Decisions

- [ADR 0001: Modular Monolith & LaTeX Preservation Strategy](docs/adr/0001-modular-monolith-and-latex-strategy.md)
