package applications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/cvtailor/backend/internal/auth"
	"github.com/cvtailor/backend/internal/compiler"
	"github.com/cvtailor/backend/internal/gemini"
	"github.com/cvtailor/backend/internal/generation"
	"github.com/cvtailor/backend/internal/ingestion"
	"github.com/cvtailor/backend/internal/latex"
	"github.com/cvtailor/backend/internal/mastercv"
	"github.com/cvtailor/backend/internal/platform/httpapi"
	"github.com/cvtailor/backend/internal/research"
	"github.com/cvtailor/backend/internal/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	db       *pgxpool.Pool
	store    storage.Store
	gemini   *gemini.Client
	search   research.SearchProvider
	compiler *compiler.Client
}

func NewHandler(pool *pgxpool.Pool, store storage.Store, g *gemini.Client, sp research.SearchProvider, comp *compiler.Client) *Handler {
	return &Handler{db: pool, store: store, gemini: g, search: sp, compiler: comp}
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	var req struct {
		MasterCVVersionID *uuid.UUID `json:"master_cv_version_id"`
		CompanyName       string     `json:"company_name"`
		JobTitle          string     `json:"job_title"`
		OriginalURL       string     `json:"original_url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	// Default to the user's most recently updated active master CV version if omitted.
	if req.MasterCVVersionID == nil {
		var activeID uuid.UUID
		err := h.db.QueryRow(r.Context(), `
			SELECT active_version_id FROM master_cvs
			WHERE user_id=$1 AND active_version_id IS NOT NULL
			ORDER BY updated_at DESC LIMIT 1
		`, userID).Scan(&activeID)
		if err == nil {
			req.MasterCVVersionID = &activeID
		}
	}

	appID := uuid.New()
	outputDir := fmt.Sprintf("applications/%s", appID)
	var urlPtr *string
	if strings.TrimSpace(req.OriginalURL) != "" {
		u := strings.TrimSpace(req.OriginalURL)
		urlPtr = &u
	}
	_, err := h.db.Exec(r.Context(), `
		INSERT INTO applications (id, user_id, master_cv_version_id, company_name, job_title, status, original_url, output_dir)
		VALUES ($1,$2,$3,$4,$5,'draft',$6,$7)
	`, appID, userID, req.MasterCVVersionID, strings.TrimSpace(req.CompanyName), strings.TrimSpace(req.JobTitle), urlPtr, outputDir)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, map[string]any{
		"id": appID, "company_name": req.CompanyName, "job_title": req.JobTitle, "status": "draft", "master_cv_version_id": req.MasterCVVersionID,
	})
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	search := strings.TrimSpace(r.URL.Query().Get("search"))

	rows, err := h.db.Query(r.Context(), `
		SELECT id, master_cv_version_id, company_name, job_title, status, original_url, created_at, updated_at
		FROM applications
		WHERE user_id = $1
		  AND ($2 = '' OR status = $2)
		  AND ($3 = '' OR company_name ILIKE '%' || $3 || '%' OR job_title ILIKE '%' || $3 || '%')
		ORDER BY updated_at DESC
		LIMIT 200
	`, userID, status, search)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id uuid.UUID
		var mv *uuid.UUID
		var comp, title, st string
		var origURL *string
		var ca, ua time.Time
		if err := rows.Scan(&id, &mv, &comp, &title, &st, &origURL, &ca, &ua); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"id": id, "master_cv_version_id": mv, "company_name": comp, "job_title": title,
			"status": st, "original_url": origURL, "created_at": ca, "updated_at": ua,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"applications": out})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid application id", nil)
		return
	}
	var mv *uuid.UUID
	var comp, title, st, outDir string
	var origURL *string
	var ca, ua time.Time
	err = h.db.QueryRow(r.Context(), `
		SELECT master_cv_version_id, company_name, job_title, status, original_url, output_dir, created_at, updated_at
		FROM applications WHERE id=$1 AND user_id=$2
	`, id, userID).Scan(&mv, &comp, &title, &st, &origURL, &outDir, &ca, &ua)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "application not found", nil)
		return
	}
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}

	var jd map[string]any
	var jdSrc, jdRaw, jdStatus, jdComp, jdTitle, jdLoc, jdType string
	var jdErr *string
	var jdNorm json.RawMessage
	if err := h.db.QueryRow(r.Context(), `
		SELECT source_type, raw_text, extraction_status, extraction_error, company_name, job_title, location, employment_type, normalized_data
		FROM job_descriptions WHERE application_id=$1
	`, id).Scan(&jdSrc, &jdRaw, &jdStatus, &jdErr, &jdComp, &jdTitle, &jdLoc, &jdType, &jdNorm); err == nil {
		jd = map[string]any{
			"source_type": jdSrc, "raw_text": jdRaw, "extraction_status": jdStatus, "extraction_error": jdErr,
			"company_name": jdComp, "job_title": jdTitle, "location": jdLoc, "employment_type": jdType, "normalized_data": jdNorm,
		}
	}

	var resStatus, anaStatus, matchStatus string
	_ = h.db.QueryRow(r.Context(), `SELECT status FROM company_research WHERE application_id=$1`, id).Scan(&resStatus)
	_ = h.db.QueryRow(r.Context(), `SELECT status FROM job_requirements WHERE application_id=$1`, id).Scan(&anaStatus)
	_ = h.db.QueryRow(r.Context(), `SELECT status FROM matching_reports WHERE application_id=$1`, id).Scan(&matchStatus)

	var genVerID *uuid.UUID
	_ = h.db.QueryRow(r.Context(), `
		SELECT active_version_id FROM generated_cvs WHERE application_id=$1 ORDER BY updated_at DESC LIMIT 1
	`, id).Scan(&genVerID)

	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"application": map[string]any{
			"id": id, "master_cv_version_id": mv, "company_name": comp, "job_title": title,
			"status": st, "original_url": origURL, "created_at": ca, "updated_at": ua,
		},
		"job_description":          jd,
		"research_status":          resStatus,
		"analysis_status":          anaStatus,
		"matching_status":          matchStatus,
		"active_generated_version": genVerID,
	})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid application id", nil)
		return
	}
	var req struct {
		Status            *string    `json:"status"`
		CompanyName       *string    `json:"company_name"`
		JobTitle          *string    `json:"job_title"`
		MasterCVVersionID *uuid.UUID `json:"master_cv_version_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	_, err = h.db.Exec(r.Context(), `
		UPDATE applications
		SET status = COALESCE($3, status),
		    company_name = COALESCE($4, company_name),
		    job_title = COALESCE($5, job_title),
		    master_cv_version_id = COALESCE($6, master_cv_version_id),
		    updated_at = now()
		WHERE id=$1 AND user_id=$2
	`, id, userID, req.Status, req.CompanyName, req.JobTitle, req.MasterCVVersionID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid application id", nil)
		return
	}
	var outDir string
	err = h.db.QueryRow(r.Context(), `DELETE FROM applications WHERE id=$1 AND user_id=$2 RETURNING output_dir`, id, userID).Scan(&outDir)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "application not found", nil)
		return
	}
	if outDir != "" {
		_ = h.store.DeleteDir(outDir)
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// --- Job Ingestion ---

func (h *Handler) IngestText(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var req struct {
		SourceType  string `json:"source_type"` // text | manual
		CompanyName string `json:"company_name"`
		JobTitle    string `json:"job_title"`
		RawText     string `json:"raw_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.RawText) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "raw_text is required", nil)
		return
	}
	if req.SourceType != "manual" {
		req.SourceType = "text"
	}
	norm := h.tryNormalizeJob(r.Context(), userID, appID, req.RawText, req.CompanyName, req.JobTitle, nil)
	h.saveJobDescription(r.Context(), appID, req.SourceType, nil, req.RawText, "succeeded", nil, norm)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"extraction_status": "succeeded", "normalized": norm})
}

func (h *Handler) IngestURL(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "url is required", nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET original_url=$2, updated_at=now() WHERE id=$1`, appID, strings.TrimSpace(req.URL))
	rawText, err := ingestion.FetchURLText(r.Context(), req.URL)
	if err != nil {
		msg := err.Error()
		h.saveJobDescription(r.Context(), appID, "url", nil, "", "failed", &msg, ingestion.NormalizedJob{})
		httpapi.WriteError(w, http.StatusUnprocessableEntity, "EXTRACTION_FAILED", msg, map[string]any{
			"fallback_required": true,
			"suggested_actions": []string{"paste_text", "upload_pdf", "upload_docx", "upload_image"},
		})
		return
	}
	norm := h.tryNormalizeJob(r.Context(), userID, appID, rawText, "", "", nil)
	h.saveJobDescription(r.Context(), appID, "url", nil, rawText, "succeeded", nil, norm)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"extraction_status": "succeeded", "raw_text": rawText, "normalized": norm})
}

func (h *Handler) IngestFile(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid multipart upload", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "file field is required", nil)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (20<<20)+1))
	if err != nil || len(data) > 20<<20 {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "failed to read file or exceeds 20 MiB", nil)
		return
	}

	ext := strings.ToLower(path.Ext(header.Filename))
	relPath := fmt.Sprintf("applications/%s/input/%s", appID, path.Base(strings.ReplaceAll(header.Filename, "\\", "/")))
	_ = h.store.Put(relPath, data)

	var sourceType, rawText string
	var attachments []gemini.InlineAttachment
	switch ext {
	case ".pdf":
		sourceType = "pdf"
		rawText, err = ingestion.ExtractPDFText(data)
		if err != nil {
			msg := err.Error()
			h.saveJobDescription(r.Context(), appID, sourceType, &relPath, "", "failed", &msg, ingestion.NormalizedJob{})
			httpapi.WriteError(w, http.StatusUnprocessableEntity, "EXTRACTION_FAILED", msg, nil)
			return
		}
	case ".docx":
		sourceType = "docx"
		rawText, err = ingestion.ExtractDOCXText(data)
		if err != nil {
			msg := err.Error()
			h.saveJobDescription(r.Context(), appID, sourceType, &relPath, "", "failed", &msg, ingestion.NormalizedJob{})
			httpapi.WriteError(w, http.StatusUnprocessableEntity, "EXTRACTION_FAILED", msg, nil)
			return
		}
	case ".png", ".jpg", ".jpeg", ".webp":
		sourceType = "image"
		mime := "image/png"
		if ext == ".jpg" || ext == ".jpeg" {
			mime = "image/jpeg"
		} else if ext == ".webp" {
			mime = "image/webp"
		}
		if !h.gemini.Configured() {
			msg := "GEMINI_API_KEY is required to extract text from screenshot images; please configure it or paste text manually"
			h.saveJobDescription(r.Context(), appID, sourceType, &relPath, "", "failed", &msg, ingestion.NormalizedJob{})
			httpapi.WriteError(w, http.StatusUnprocessableEntity, "GEMINI_NOT_CONFIGURED", msg, nil)
			return
		}
		attachments = []gemini.InlineAttachment{{MIMEType: mime, Data: data}}
		rawText = "[Extracted from uploaded screenshot image]"
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "supported formats: .pdf, .docx, .png, .jpg, .jpeg, .webp", nil)
		return
	}

	norm := h.tryNormalizeJob(r.Context(), userID, appID, rawText, "", "", attachments)
	h.saveJobDescription(r.Context(), appID, sourceType, &relPath, rawText, "succeeded", nil, norm)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"extraction_status": "succeeded", "source_type": sourceType, "raw_text": rawText, "normalized": norm})
}

func (h *Handler) UpdateJobDescription(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var req struct {
		CompanyName    string                  `json:"company_name"`
		JobTitle       string                  `json:"job_title"`
		Location       string                  `json:"location"`
		EmploymentType string                  `json:"employment_type"`
		RawText        string                  `json:"raw_text"`
		NormalizedData ingestion.NormalizedJob `json:"normalized_data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	req.NormalizedData.CompanyName = req.CompanyName
	req.NormalizedData.JobTitle = req.JobTitle
	req.NormalizedData.Location = req.Location
	req.NormalizedData.EmploymentType = req.EmploymentType
	h.saveJobDescription(r.Context(), appID, "manual", nil, req.RawText, "manual", nil, req.NormalizedData)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Company Research ---

func (h *Handler) RunResearch(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	if !h.gemini.Configured() {
		httpapi.WriteError(w, http.StatusPreconditionFailed, "GEMINI_NOT_CONFIGURED", "GEMINI_API_KEY must be set before running company research synthesis", nil)
		return
	}
	var company, title, rawJD string
	err := h.db.QueryRow(r.Context(), `
		SELECT COALESCE(NULLIF(jd.company_name,''), a.company_name), COALESCE(NULLIF(jd.job_title,''), a.job_title), COALESCE(jd.raw_text,'')
		FROM applications a LEFT JOIN job_descriptions jd ON jd.application_id=a.id WHERE a.id=$1
	`, appID).Scan(&company, &title, &rawJD)
	if err != nil || strings.TrimSpace(company) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "company name is required before researching", nil)
		return
	}

	var researchID uuid.UUID
	_ = h.db.QueryRow(r.Context(), `
		INSERT INTO company_research (application_id, status, updated_at) VALUES ($1,'running',now())
		ON CONFLICT (application_id) DO UPDATE SET status='running', error_message=NULL, updated_at=now()
		RETURNING id
	`, appID).Scan(&researchID)

	queries := []string{
		fmt.Sprintf(`"%s" company products engineering overview`, company),
		fmt.Sprintf(`"%s" engineering blog tech stack architecture`, company),
		fmt.Sprintf(`"%s" recent technical projects news`, company),
	}

	var allSources []map[string]string
	_, _ = h.db.Exec(r.Context(), `DELETE FROM research_sources WHERE company_research_id=$1`, researchID)
	seenURL := map[string]bool{}
	var searchErr error
	for _, q := range queries {
		results, err := h.search.Search(r.Context(), q, 4)
		if err != nil {
			searchErr = err
			break
		}
		for _, sr := range results {
			if sr.URL == "" || seenURL[sr.URL] {
				continue
			}
			seenURL[sr.URL] = true
			var sid uuid.UUID
			if err := h.db.QueryRow(r.Context(), `
				INSERT INTO research_sources (company_research_id, url, title, snippet, publisher)
				VALUES ($1,$2,$3,$4,$5) RETURNING id
			`, researchID, sr.URL, sr.Title, sr.Snippet, sr.Publisher).Scan(&sid); err == nil {
				allSources = append(allSources, map[string]string{
					"source_id": sid.String(), "url": sr.URL, "title": sr.Title, "snippet": sr.Snippet, "publisher": sr.Publisher,
				})
			}
		}
	}

	if searchErr != nil && len(allSources) == 0 {
		msg := searchErr.Error()
		_, _ = h.db.Exec(r.Context(), `UPDATE company_research SET status='failed', error_message=$2, updated_at=now() WHERE id=$1`, researchID, msg)
		httpapi.WriteError(w, http.StatusPreconditionFailed, "SEARCH_FAILED", "web search failed: "+msg, nil)
		return
	}

	prompt, _ := gemini.LoadPrompt("research_synthesis", "v1")
	srcJSON, _ := json.MarshalIndent(allSources, "", "  ")
	userPrompt := fmt.Sprintf("Company: %s\nRole: %s\n\nRetrieved web sources (cite by source_id ONLY):\n%s\n\nJob description excerpt (mark tech mentioned ONLY here as mentioned_in_jd):\n%s",
		company, title, string(srcJSON), truncate(rawJD, 4000))

	var report json.RawMessage
	err = h.gemini.GenerateJSON(r.Context(), gemini.GenerateJSONRequest{
		UserID:        &userID,
		ApplicationID: &appID,
		TaskType:      "research_synthesis",
		PromptVersion: "v1",
		ModelTier:     "reasoning",
		SystemPrompt:  prompt,
		UserPrompt:    userPrompt,
	}, &report)
	if err != nil {
		_, _ = h.db.Exec(r.Context(), `UPDATE company_research SET status='failed', error_message=$2, updated_at=now() WHERE id=$1`, researchID, err.Error())
		httpapi.WriteError(w, http.StatusBadGateway, "AI_ERROR", err.Error(), nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE company_research SET status='succeeded', report=$2, error_message=NULL, updated_at=now() WHERE id=$1`, researchID, report)
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET status='researched', updated_at=now() WHERE id=$1 AND status IN ('draft','ingested')`, appID)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": "succeeded", "report": report, "sources": allSources})
}

func (h *Handler) GetResearch(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var researchID uuid.UUID
	var status string
	var report json.RawMessage
	var errMsg *string
	err := h.db.QueryRow(r.Context(), `
		SELECT id, status, report, error_message FROM company_research WHERE application_id=$1
	`, appID).Scan(&researchID, &status, &report, &errMsg)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": "none", "sources": []any{}})
		return
	}
	rows, _ := h.db.Query(r.Context(), `
		SELECT id, url, title, snippet, publisher, retrieved_at FROM research_sources WHERE company_research_id=$1 ORDER BY retrieved_at ASC
	`, researchID)
	sources := make([]map[string]any, 0)
	if rows != nil {
		defer rows.Close()
		for rows.Next() {
			var sid uuid.UUID
			var u, t, s, p string
			var at time.Time
			if rows.Scan(&sid, &u, &t, &s, &p, &at) == nil {
				sources = append(sources, map[string]any{"id": sid, "url": u, "title": t, "snippet": s, "publisher": p, "retrieved_at": at})
			}
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": status, "report": report, "error_message": errMsg, "sources": sources})
}

// --- Job Analysis ---

func (h *Handler) AnalyzeJob(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var rawText string
	var norm json.RawMessage
	if err := h.db.QueryRow(r.Context(), `SELECT raw_text, normalized_data FROM job_descriptions WHERE application_id=$1`, appID).Scan(&rawText, &norm); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "ingest a job description first", nil)
		return
	}
	prompt, _ := gemini.LoadPrompt("analyze_job", "v1")
	var out struct {
		MandatoryReqs        json.RawMessage `json:"mandatory_reqs"`
		PreferredReqs        json.RawMessage `json:"preferred_reqs"`
		TechnicalSkills      json.RawMessage `json:"technical_skills"`
		FrameworksLanguages  json.RawMessage `json:"frameworks_languages"`
		ArchitectureConcepts json.RawMessage `json:"architecture_concepts"`
		ToolsInfrastructure  json.RawMessage `json:"tools_infrastructure"`
		DomainKnowledge      json.RawMessage `json:"domain_knowledge"`
		Responsibilities     json.RawMessage `json:"responsibilities"`
		ATSKeywords          json.RawMessage `json:"ats_keywords"`
		DistinctionNotes     json.RawMessage `json:"distinction_notes"`
	}
	err := h.gemini.GenerateJSON(r.Context(), gemini.GenerateJSONRequest{
		UserID: &userID, ApplicationID: &appID, TaskType: "analyze_job", PromptVersion: "v1",
		ModelTier: "fast", SystemPrompt: prompt,
		UserPrompt: fmt.Sprintf("Normalized JD:\n%s\n\nRaw JD text:\n%s", string(norm), truncate(rawText, 12000)),
	}, &out)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadGateway, "AI_ERROR", err.Error(), nil)
		return
	}
	_, err = h.db.Exec(r.Context(), `
		INSERT INTO job_requirements
			(application_id, status, mandatory_reqs, preferred_reqs, technical_skills, frameworks_languages,
			 architecture_concepts, tools_infrastructure, domain_knowledge, responsibilities, ats_keywords, distinction_notes, updated_at)
		VALUES ($1,'succeeded',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,now())
		ON CONFLICT (application_id) DO UPDATE SET
			status='succeeded', mandatory_reqs=$2, preferred_reqs=$3, technical_skills=$4, frameworks_languages=$5,
			architecture_concepts=$6, tools_infrastructure=$7, domain_knowledge=$8, responsibilities=$9, ats_keywords=$10,
			distinction_notes=$11, error_message=NULL, updated_at=now()
	`, appID, defaultJSON(out.MandatoryReqs), defaultJSON(out.PreferredReqs), defaultJSON(out.TechnicalSkills),
		defaultJSON(out.FrameworksLanguages), defaultJSON(out.ArchitectureConcepts), defaultJSON(out.ToolsInfrastructure),
		defaultJSON(out.DomainKnowledge), defaultJSON(out.Responsibilities), defaultJSON(out.ATSKeywords), defaultJSON(out.DistinctionNotes))
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET status='analyzed', updated_at=now() WHERE id=$1 AND status IN ('draft','ingested','researched')`, appID)
	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetJobAnalysis(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var status string
	var m, p, ts, fl, ac, ti, dk, resp, ats, dn json.RawMessage
	err := h.db.QueryRow(r.Context(), `
		SELECT status, mandatory_reqs, preferred_reqs, technical_skills, frameworks_languages,
		       architecture_concepts, tools_infrastructure, domain_knowledge, responsibilities, ats_keywords, distinction_notes
		FROM job_requirements WHERE application_id=$1
	`, appID).Scan(&status, &m, &p, &ts, &fl, &ac, &ti, &dk, &resp, &ats, &dn)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"status": status, "mandatory_reqs": m, "preferred_reqs": p, "technical_skills": ts,
		"frameworks_languages": fl, "architecture_concepts": ac, "tools_infrastructure": ti,
		"domain_knowledge": dk, "responsibilities": resp, "ats_keywords": ats, "distinction_notes": dn,
	})
}

// --- Matching ---

func (h *Handler) RunMatch(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	cvVerID, err := h.getAppMasterVersion(r.Context(), appID)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "select or upload a master CV first", nil)
		return
	}
	sections, err := mastercv.LoadStructuredFacts(r.Context(), h.db, cvVerID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	var reqJSON, resJSON json.RawMessage
	_ = h.db.QueryRow(r.Context(), `SELECT to_jsonb(job_requirements.*) FROM job_requirements WHERE application_id=$1`, appID).Scan(&reqJSON)
	_ = h.db.QueryRow(r.Context(), `SELECT report FROM company_research WHERE application_id=$1`, appID).Scan(&resJSON)
	if len(reqJSON) == 0 {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "run job analysis before matching", nil)
		return
	}

	factsBrief, _ := json.Marshal(buildFactsForAI(sections))
	prompt, _ := gemini.LoadPrompt("match_cv", "v1")
	var out struct {
		OverallSummary         string          `json:"overall_summary"`
		StrongMatches          json.RawMessage `json:"strong_matches"`
		PartialMatches         json.RawMessage `json:"partial_matches"`
		MissingSkills          json.RawMessage `json:"missing_skills"`
		RecommendedExperiences json.RawMessage `json:"recommended_experiences"`
		RecommendedProjects    json.RawMessage `json:"recommended_projects"`
		ValuableAchievements   json.RawMessage `json:"valuable_achievements"`
		VisibilitySuggestions  json.RawMessage `json:"visibility_suggestions"`
	}
	err = h.gemini.GenerateJSON(r.Context(), gemini.GenerateJSONRequest{
		UserID: &userID, ApplicationID: &appID, TaskType: "match_cv", PromptVersion: "v1",
		ModelTier: "reasoning", SystemPrompt: prompt,
		UserPrompt: fmt.Sprintf("Master CV Facts (cite exact fact_id):\n%s\n\nJob Requirements:\n%s\n\nCompany Research:\n%s",
			string(factsBrief), string(reqJSON), string(defaultObj(resJSON))),
	}, &out)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadGateway, "AI_ERROR", err.Error(), nil)
		return
	}
	_, err = h.db.Exec(r.Context(), `
		INSERT INTO matching_reports
			(application_id, cv_version_id, status, strong_matches, partial_matches, missing_skills,
			 recommended_experiences, recommended_projects, valuable_achievements, visibility_suggestions, overall_summary, updated_at)
		VALUES ($1,$2,'succeeded',$3,$4,$5,$6,$7,$8,$9,$10,now())
		ON CONFLICT (application_id) DO UPDATE SET
			cv_version_id=$2, status='succeeded', strong_matches=$3, partial_matches=$4, missing_skills=$5,
			recommended_experiences=$6, recommended_projects=$7, valuable_achievements=$8, visibility_suggestions=$9,
			overall_summary=$10, error_message=NULL, updated_at=now()
	`, appID, cvVerID, defaultJSON(out.StrongMatches), defaultJSON(out.PartialMatches), defaultJSON(out.MissingSkills),
		defaultJSON(out.RecommendedExperiences), defaultJSON(out.RecommendedProjects), defaultJSON(out.ValuableAchievements),
		defaultJSON(out.VisibilitySuggestions), out.OverallSummary)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET status='matched', updated_at=now() WHERE id=$1 AND status NOT IN ('tailored','approved','applied','archived')`, appID)
	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetMatch(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	var status, summary string
	var sm, pm, ms, re, rp, va, vs json.RawMessage
	err := h.db.QueryRow(r.Context(), `
		SELECT status, overall_summary, strong_matches, partial_matches, missing_skills,
		       recommended_experiences, recommended_projects, valuable_achievements, visibility_suggestions
		FROM matching_reports WHERE application_id=$1
	`, appID).Scan(&status, &summary, &sm, &pm, &ms, &re, &rp, &va, &vs)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"status": status, "overall_summary": summary, "strong_matches": sm, "partial_matches": pm,
		"missing_skills": ms, "recommended_experiences": re, "recommended_projects": rp,
		"valuable_achievements": va, "visibility_suggestions": vs,
	})
}

// --- Tailoring Generation, Editing, Compilation & Export ---

func (h *Handler) Generate(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	cvVerID, err := h.getAppMasterVersion(r.Context(), appID)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "select or upload a master CV first", nil)
		return
	}
	sections, err := mastercv.LoadStructuredFacts(r.Context(), h.db, cvVerID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	var matchJSON, reqJSON, resJSON json.RawMessage
	_ = h.db.QueryRow(r.Context(), `SELECT to_jsonb(matching_reports.*) FROM matching_reports WHERE application_id=$1`, appID).Scan(&matchJSON)
	_ = h.db.QueryRow(r.Context(), `SELECT to_jsonb(job_requirements.*) FROM job_requirements WHERE application_id=$1`, appID).Scan(&reqJSON)
	_ = h.db.QueryRow(r.Context(), `SELECT report FROM company_research WHERE application_id=$1`, appID).Scan(&resJSON)

	prompt, _ := gemini.LoadPrompt("tailor_cv", "v1")
	factsBrief, _ := json.Marshal(buildFactsForAI(sections))
	var tailored generation.TailoredContent
	err = h.gemini.GenerateJSON(r.Context(), gemini.GenerateJSONRequest{
		UserID: &userID, ApplicationID: &appID, TaskType: "tailor_cv", PromptVersion: "v1",
		ModelTier: "reasoning", SystemPrompt: prompt,
		UserPrompt: fmt.Sprintf("Master CV Facts (STRICT SOURCE OF TRUTH):\n%s\n\nJob Requirements:\n%s\n\nCompany Research:\n%s\n\nMatching Report:\n%s",
			string(factsBrief), string(defaultObj(reqJSON)), string(defaultObj(resJSON)), string(defaultObj(matchJSON))),
	}, &tailored)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadGateway, "AI_ERROR", err.Error(), nil)
		return
	}

	// Deterministic anti-hallucination validation!
	warnings := generation.ValidateTailoredContent(tailored, buildSourceFactMap(sections))

	var genCVID uuid.UUID
	err = h.db.QueryRow(r.Context(), `SELECT id FROM generated_cvs WHERE application_id=$1 LIMIT 1`, appID).Scan(&genCVID)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = h.db.QueryRow(r.Context(), `
			INSERT INTO generated_cvs (application_id, source_cv_version_id) VALUES ($1,$2) RETURNING id
		`, appID, cvVerID).Scan(&genCVID)
	}
	var nextVer int
	_ = h.db.QueryRow(r.Context(), `SELECT COALESCE(MAX(version_number),0)+1 FROM generated_cv_versions WHERE generated_cv_id=$1`, genCVID).Scan(&nextVer)

	tailoredJSON, _ := json.Marshal(tailored)
	warningsJSON, _ := json.Marshal(warnings)
	storageDir := fmt.Sprintf("applications/%s/versions/v%d/project", appID, nextVer)

	var genVerID uuid.UUID
	err = h.db.QueryRow(r.Context(), `
		INSERT INTO generated_cv_versions (generated_cv_id, version_number, status, tailored_content, validation_warnings, storage_dir)
		VALUES ($1,$2,'draft',$3,$4,$5) RETURNING id
	`, genCVID, nextVer, tailoredJSON, warningsJSON, storageDir).Scan(&genVerID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE generated_cvs SET active_version_id=$2, updated_at=now() WHERE id=$1`, genCVID, genVerID)
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET status='tailored', updated_at=now() WHERE id=$1 AND status NOT IN ('approved','applied','archived')`, appID)

	httpapi.WriteJSON(w, http.StatusCreated, map[string]any{
		"id": genVerID, "version_number": nextVer, "status": "draft",
		"tailored_content": tailored, "validation_warnings": warnings,
	})
}

func (h *Handler) ListGenerated(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	appID, ok := h.mustOwnApp(w, r, userID)
	if !ok {
		return
	}
	rows, err := h.db.Query(r.Context(), `
		SELECT v.id, v.version_number, v.status, v.compile_status, v.page_count, v.baseline_page_count, v.approved_at, v.created_at
		FROM generated_cv_versions v
		JOIN generated_cvs g ON g.id = v.generated_cv_id
		WHERE g.application_id=$1
		ORDER BY v.version_number DESC
	`, appID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id uuid.UUID
		var vn int
		var st, cs string
		var pc, bpc *int
		var appr *time.Time
		var ca time.Time
		if rows.Scan(&id, &vn, &st, &cs, &pc, &bpc, &appr, &ca) == nil {
			out = append(out, map[string]any{
				"id": id, "version_number": vn, "status": st, "compile_status": cs,
				"page_count": pc, "baseline_page_count": bpc, "approved_at": appr, "created_at": ca,
			})
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"versions": out})
}

func (h *Handler) GetGeneratedVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, appID, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var vn int
	var st, cs, storDir string
	var tc, vw, lw json.RawMessage
	var pdfPath *string
	var pc, bpc *int
	var appr *time.Time
	err = h.db.QueryRow(r.Context(), `
		SELECT version_number, status, tailored_content, validation_warnings, storage_dir, pdf_path, compile_status, page_count, baseline_page_count, layout_warnings, approved_at
		FROM generated_cv_versions WHERE id=$1
	`, genVerID).Scan(&vn, &st, &tc, &vw, &storDir, &pdfPath, &cs, &pc, &bpc, &lw, &appr)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "generated version not found", nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"id": genVerID, "application_id": appID, "source_cv_version_id": srcCVVerID,
		"version_number": vn, "status": st, "tailored_content": tc, "validation_warnings": vw,
		"compile_status": cs, "has_pdf": pdfPath != nil && *pdfPath != "",
		"page_count": pc, "baseline_page_count": bpc, "layout_warnings": lw, "approved_at": appr,
	})
}

func (h *Handler) UpdateGeneratedVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, _, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var req struct {
		TailoredContent generation.TailoredContent `json:"tailored_content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	sections, _ := mastercv.LoadStructuredFacts(r.Context(), h.db, srcCVVerID)
	warnings := generation.ValidateTailoredContent(req.TailoredContent, buildSourceFactMap(sections))
	tcJSON, _ := json.Marshal(req.TailoredContent)
	wJSON, _ := json.Marshal(warnings)
	_, err = h.db.Exec(r.Context(), `
		UPDATE generated_cv_versions SET tailored_content=$2, validation_warnings=$3 WHERE id=$1
	`, genVerID, tcJSON, wJSON)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "tailored_content": req.TailoredContent, "validation_warnings": warnings})
}

func (h *Handler) RegenerateSection(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, appID, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	sectionKey := chi.URLParam(r, "sectionKey")
	var rawTC json.RawMessage
	_ = h.db.QueryRow(r.Context(), `SELECT tailored_content FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&rawTC)
	var tc generation.TailoredContent
	_ = json.Unmarshal(rawTC, &tc)

	sections, _ := mastercv.LoadStructuredFacts(r.Context(), h.db, srcCVVerID)
	factsBrief, _ := json.Marshal(buildFactsForAI(sections))
	prompt, _ := gemini.LoadPrompt("tailor_section", "v1")
	var out struct {
		Items    []generation.TailoredItem `json:"items"`
		Warnings []string                  `json:"warnings"`
	}
	err = h.gemini.GenerateJSON(r.Context(), gemini.GenerateJSONRequest{
		UserID: &userID, ApplicationID: &appID, TaskType: "tailor_section", PromptVersion: "v1",
		ModelTier: "reasoning", SystemPrompt: prompt,
		UserPrompt: fmt.Sprintf("Regenerate section: %s\nMaster CV facts:\n%s", sectionKey, string(factsBrief)),
	}, &out)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadGateway, "AI_ERROR", err.Error(), nil)
		return
	}
	switch sectionKey {
	case "selected_experiences":
		tc.SelectedExperiences = out.Items
	case "selected_projects":
		tc.SelectedProjects = out.Items
	case "technical_skills":
		tc.TechnicalSkills = out.Items
	case "education":
		tc.Education = out.Items
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "unknown section key", nil)
		return
	}
	warnings := generation.ValidateTailoredContent(tc, buildSourceFactMap(sections))
	tcJSON, _ := json.Marshal(tc)
	wJSON, _ := json.Marshal(warnings)
	_, _ = h.db.Exec(r.Context(), `UPDATE generated_cv_versions SET tailored_content=$2, validation_warnings=$3 WHERE id=$1`, genVerID, tcJSON, wJSON)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"tailored_content": tc, "validation_warnings": warnings})
}

func (h *Handler) RenderAndCompile(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, _, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var rawTC json.RawMessage
	var storageDir string
	_ = h.db.QueryRow(r.Context(), `SELECT tailored_content, storage_dir FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&rawTC, &storageDir)
	var tc generation.TailoredContent
	_ = json.Unmarshal(rawTC, &tc)

	entryFile, baselinePages, renderWarns, err := RenderTailoredProject(r.Context(), h.db, h.store, srcCVVerID, storageDir, tc)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "RENDER_ERROR", err.Error(), nil)
		return
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE generated_cv_versions SET tex_entry_path=$2, compile_status='running' WHERE id=$1`, genVerID, path.Join(storageDir, entryFile))

	filesList, _ := h.store.ListFiles(storageDir)
	compFiles := make([]compiler.CompileFile, 0, len(filesList))
	projectMap := map[string][]byte{}
	for _, f := range filesList {
		data, err := h.store.Get(path.Join(storageDir, f))
		if err != nil {
			continue
		}
		projectMap[f] = data
		compFiles = append(compFiles, compiler.CompileFile{Path: f, Content: data})
	}
	engine := latex.DetectEngine(projectMap, entryFile)
	res, compErr := h.compiler.Compile(r.Context(), compiler.CompileRequest{
		Engine: engine, EntryFile: entryFile, Files: compFiles,
	})
	buildDir := strings.TrimSuffix(storageDir, "/project") + "/build"
	logPath := path.Join(buildDir, "compile.log")
	_ = h.store.Put(logPath, []byte(res.Log+"\n"+res.Error))

	layoutWarnings := make([]map[string]any, 0)
	for _, rw := range renderWarns {
		layoutWarnings = append(layoutWarnings, map[string]any{"type": "render_note", "message": rw})
	}
	for _, cw := range res.Warnings {
		layoutWarnings = append(layoutWarnings, map[string]any{"type": cw.Type, "message": cw.Message, "line": cw.Line})
	}
	if baselinePages > 0 && res.PageCount > baselinePages {
		layoutWarnings = append(layoutWarnings, map[string]any{
			"type":    "page_overflow",
			"message": fmt.Sprintf("tailored CV grew from %d to %d pages; shorten specific bullet points instead of shrinking margins or fonts", baselinePages, res.PageCount),
		})
	}
	lwJSON, _ := json.Marshal(layoutWarnings)

	if compErr != nil || !res.Success || len(res.PDF) == 0 {
		_, _ = h.db.Exec(r.Context(), `
			UPDATE generated_cv_versions SET compile_status='failed', compile_log_path=$2, layout_warnings=$3, baseline_page_count=$4 WHERE id=$1
		`, genVerID, logPath, lwJSON, baselinePages)
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{
			"compile_status": "failed", "error": res.Error, "log": res.Log, "layout_warnings": layoutWarnings,
		})
		return
	}

	pdfPath := path.Join(buildDir, "cv.pdf")
	_ = h.store.Put(pdfPath, res.PDF)
	_, _ = h.db.Exec(r.Context(), `
		UPDATE generated_cv_versions
		SET compile_status='succeeded', pdf_path=$2, compile_log_path=$3, page_count=$4, baseline_page_count=$5, layout_warnings=$6
		WHERE id=$1
	`, genVerID, pdfPath, logPath, res.PageCount, baselinePages, lwJSON)

	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"compile_status": "succeeded", "page_count": res.PageCount, "baseline_page_count": baselinePages,
		"layout_warnings": layoutWarnings, "has_pdf": true,
	})
}

func (h *Handler) GetSource(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, _, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var storageDir string
	_ = h.db.QueryRow(r.Context(), `SELECT storage_dir FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&storageDir)
	if !h.store.Exists(storageDir) {
		var srcDir string
		_ = h.db.QueryRow(r.Context(), `SELECT storage_dir FROM cv_versions WHERE id=$1`, srcCVVerID).Scan(&srcDir)
		storageDir = srcDir
	}
	files, err := h.store.ListFiles(storageDir)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "source files not found", nil)
		return
	}
	if reqPath := r.URL.Query().Get("path"); reqPath != "" {
		clean, err := storage.CleanRelPath(reqPath)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid path", nil)
			return
		}
		data, err := h.store.Get(path.Join(storageDir, clean))
		if err != nil {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "file not found", nil)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"path": clean, "content": string(data)})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (h *Handler) PutSource(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, _, srcCVVerID, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	clean, err := storage.CleanRelPath(req.Path)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid path", nil)
		return
	}
	var storageDir string
	_ = h.db.QueryRow(r.Context(), `SELECT storage_dir FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&storageDir)
	if !h.store.Exists(storageDir) {
		var srcDir string
		_ = h.db.QueryRow(r.Context(), `SELECT storage_dir FROM cv_versions WHERE id=$1`, srcCVVerID).Scan(&srcDir)
		_ = h.store.CloneDir(srcDir, storageDir)
	}
	if err := h.store.Put(path.Join(storageDir, clean), []byte(req.Content)); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) GetPDF(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, _, _, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var pdfPath *string
	_ = h.db.QueryRow(r.Context(), `SELECT pdf_path FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&pdfPath)
	if pdfPath == nil || *pdfPath == "" {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "tailored PDF not compiled yet", nil)
		return
	}
	data, err := h.store.Get(*pdfPath)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "PDF missing", nil)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="tailored-cv.pdf"`)
	_, _ = w.Write(data)
}

func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, appID, _, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	var rawWarns json.RawMessage
	_ = h.db.QueryRow(r.Context(), `SELECT validation_warnings FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&rawWarns)
	var warns []generation.ValidationWarning
	_ = json.Unmarshal(rawWarns, &warns)
	for _, wn := range warns {
		if wn.Severity == "error" {
			httpapi.WriteError(w, http.StatusConflict, "VALIDATION_ERRORS_PRESENT", "resolve critical validation errors before approving for export", map[string]any{"warning": wn})
			return
		}
	}
	_, _ = h.db.Exec(r.Context(), `UPDATE generated_cv_versions SET status='approved', approved_at=now() WHERE id=$1`, genVerID)
	_, _ = h.db.Exec(r.Context(), `UPDATE applications SET status='approved', updated_at=now() WHERE id=$1`, appID)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"status": "approved"})
}

func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	genVerID, appID, _, err := h.mustOwnGenVer(w, r, userID)
	if err != nil {
		return
	}
	exportType := chi.URLParam(r, "type")
	var storageDir string
	var texEntry, pdfPath *string
	_ = h.db.QueryRow(r.Context(), `SELECT storage_dir, tex_entry_path, pdf_path FROM generated_cv_versions WHERE id=$1`, genVerID).Scan(&storageDir, &texEntry, &pdfPath)

	switch exportType {
	case "pdf":
		if pdfPath == nil || *pdfPath == "" {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "compile PDF first", nil)
			return
		}
		data, err := h.store.Get(*pdfPath)
		if err != nil {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "PDF missing", nil)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="tailored-cv.pdf"`)
		_, _ = w.Write(data)
	case "tex":
		if texEntry == nil || *texEntry == "" {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "render CV first", nil)
			return
		}
		data, err := h.store.Get(*texEntry)
		if err != nil {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "tex missing", nil)
			return
		}
		w.Header().Set("Content-Type", "application/x-tex; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="tailored-cv.tex"`)
		_, _ = w.Write(data)
	case "zip":
		data, err := h.store.ZipDir(storageDir)
		if err != nil {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "project directory missing", nil)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="tailored-cv-project.zip"`)
		_, _ = w.Write(data)
	case "research-json":
		var report json.RawMessage
		_ = h.db.QueryRow(r.Context(), `SELECT report FROM company_research WHERE application_id=$1`, appID).Scan(&report)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="company-research.json"`)
		_, _ = w.Write(defaultObj(report))
	case "matching-json":
		var report json.RawMessage
		_ = h.db.QueryRow(r.Context(), `SELECT to_jsonb(matching_reports.*) FROM matching_reports WHERE application_id=$1`, appID).Scan(&report)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="matching-report.json"`)
		_, _ = w.Write(defaultObj(report))
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "unknown export type", nil)
	}
}

func (h *Handler) GetUsage(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	var calls int
	var inTok, outTok int64
	var cost float64
	_ = h.db.QueryRow(r.Context(), `
		SELECT COUNT(*), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0), COALESCE(SUM(estimated_cost_usd),0)
		FROM ai_usage_logs WHERE user_id=$1
	`, userID).Scan(&calls, &inTok, &outTok, &cost)
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"calls": calls, "input_tokens": inTok, "output_tokens": outTok, "estimated_cost_usd": cost,
	})
}

// --- Helpers ---

func (h *Handler) mustOwnApp(w http.ResponseWriter, r *http.Request, userID uuid.UUID) (uuid.UUID, bool) {
	appID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid application id", nil)
		return uuid.Nil, false
	}
	var exists bool
	_ = h.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM applications WHERE id=$1 AND user_id=$2)`, appID, userID).Scan(&exists)
	if !exists {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "application not found", nil)
		return uuid.Nil, false
	}
	return appID, true
}

func (h *Handler) mustOwnGenVer(w http.ResponseWriter, r *http.Request, userID uuid.UUID) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	genVerID, err := uuid.Parse(chi.URLParam(r, "genVerId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid generated version id", nil)
		return uuid.Nil, uuid.Nil, uuid.Nil, err
	}
	var appID, srcCVVerID uuid.UUID
	err = h.db.QueryRow(r.Context(), `
		SELECT g.application_id, g.source_cv_version_id
		FROM generated_cv_versions v
		JOIN generated_cvs g ON g.id = v.generated_cv_id
		JOIN applications a ON a.id = g.application_id
		WHERE v.id=$1 AND a.user_id=$2
	`, genVerID, userID).Scan(&appID, &srcCVVerID)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "generated version not found", nil)
		return uuid.Nil, uuid.Nil, uuid.Nil, err
	}
	return genVerID, appID, srcCVVerID, nil
}

func (h *Handler) getAppMasterVersion(ctx context.Context, appID uuid.UUID) (uuid.UUID, error) {
	var id *uuid.UUID
	err := h.db.QueryRow(ctx, `SELECT master_cv_version_id FROM applications WHERE id=$1`, appID).Scan(&id)
	if err != nil || id == nil || *id == uuid.Nil {
		return uuid.Nil, errors.New("no master CV version attached")
	}
	return *id, nil
}

func (h *Handler) tryNormalizeJob(ctx context.Context, userID, appID uuid.UUID, rawText, company, title string, attachments []gemini.InlineAttachment) ingestion.NormalizedJob {
	norm := ingestion.NormalizedJob{
		CompanyName:            strings.TrimSpace(company),
		JobTitle:               strings.TrimSpace(title),
		Responsibilities:       []string{},
		RequiredSkills:         []string{},
		PreferredTechnologies:  []string{},
		Qualifications:         []string{},
		ExperienceRequirements: []string{},
		SoftSkills:             []string{},
		OtherConditions:        []string{},
	}
	if !h.gemini.Configured() {
		return norm
	}
	prompt, _ := gemini.LoadPrompt("extract_job", "v1")
	var aiOut ingestion.NormalizedJob
	err := h.gemini.GenerateJSON(ctx, gemini.GenerateJSONRequest{
		UserID: &userID, ApplicationID: &appID, TaskType: "extract_job", PromptVersion: "v1",
		ModelTier: "fast", SystemPrompt: prompt, UserPrompt: truncate(rawText, 12000), InlineData: attachments,
	}, &aiOut)
	if err == nil {
		if norm.CompanyName != "" && aiOut.CompanyName == "" {
			aiOut.CompanyName = norm.CompanyName
		}
		if norm.JobTitle != "" && aiOut.JobTitle == "" {
			aiOut.JobTitle = norm.JobTitle
		}
		return aiOut
	}
	return norm
}

func (h *Handler) saveJobDescription(ctx context.Context, appID uuid.UUID, sourceType string, inputPath *string, rawText, extStatus string, extErr *string, norm ingestion.NormalizedJob) {
	normJSON, _ := json.Marshal(norm)
	_, _ = h.db.Exec(ctx, `
		INSERT INTO job_descriptions
			(application_id, source_type, raw_input_path, raw_text, extraction_status, extraction_error, company_name, job_title, location, employment_type, normalized_data, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,now())
		ON CONFLICT (application_id) DO UPDATE SET
			source_type=$2, raw_input_path=COALESCE($3, job_descriptions.raw_input_path), raw_text=$4,
			extraction_status=$5, extraction_error=$6, company_name=$7, job_title=$8, location=$9, employment_type=$10,
			normalized_data=$11, updated_at=now()
	`, appID, sourceType, inputPath, rawText, extStatus, extErr, norm.CompanyName, norm.JobTitle, norm.Location, norm.EmploymentType, normJSON)
	if extStatus != "failed" {
		_, _ = h.db.Exec(ctx, `
			UPDATE applications
			SET company_name = COALESCE(NULLIF($2,''), company_name),
			    job_title = COALESCE(NULLIF($3,''), job_title),
			    status = CASE WHEN status='draft' THEN 'ingested' ELSE status END,
			    updated_at = now()
			WHERE id=$1
		`, appID, norm.CompanyName, norm.JobTitle)
	}
}

func buildFactsForAI(sections []mastercv.CVSection) []map[string]any {
	out := make([]map[string]any, 0)
	for _, s := range sections {
		for _, f := range s.Facts {
			out = append(out, map[string]any{
				"fact_id":       f.ID.String(),
				"section_key":   s.SectionKey,
				"section_type":  s.SectionType,
				"section_title": s.Title,
				"fact_type":     f.FactType,
				"original_text": f.OriginalText,
			})
		}
	}
	return out
}

func buildSourceFactMap(sections []mastercv.CVSection) map[string]generation.SourceFact {
	out := map[string]generation.SourceFact{}
	for _, s := range sections {
		for _, f := range s.Facts {
			out[f.ID.String()] = generation.SourceFact{
				ID:           f.ID.String(),
				SectionType:  s.SectionType,
				OriginalText: f.OriginalText,
			}
		}
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func defaultJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`[]`)
	}
	return raw
}

func defaultObj(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}
