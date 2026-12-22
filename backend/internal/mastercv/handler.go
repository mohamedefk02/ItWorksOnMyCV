package mastercv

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
	"github.com/cvtailor/backend/internal/latex"
	"github.com/cvtailor/backend/internal/platform/httpapi"
	"github.com/cvtailor/backend/internal/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct {
	db       *pgxpool.Pool
	store    storage.Store
	compiler *compiler.Client
}

func NewHandler(pool *pgxpool.Pool, store storage.Store, comp *compiler.Client) *Handler {
	return &Handler{db: pool, store: store, compiler: comp}
}

type MasterCV struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	ActiveVersionID *uuid.UUID `json:"active_version_id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	VersionCount    int        `json:"version_count,omitempty"`
}

type CVVersion struct {
	ID                uuid.UUID          `json:"id"`
	MasterCVID        uuid.UUID          `json:"master_cv_id"`
	TemplateID        *uuid.UUID         `json:"template_id"`
	VersionNumber     int                `json:"version_number"`
	StorageDir        string             `json:"storage_dir"`
	EntryFile         string             `json:"entry_file"`
	DetectedEngine    string             `json:"detected_engine"`
	ParseStatus       string             `json:"parse_status"`
	ParseConfidence   *float32           `json:"parse_confidence"`
	CompileStatus     string             `json:"compile_status"`
	BaselinePageCount *int               `json:"baseline_page_count"`
	BaselineWarnings  json.RawMessage    `json:"baseline_warnings"`
	FileManifest      json.RawMessage    `json:"file_manifest"`
	RegionMap         json.RawMessage    `json:"region_map"`
	Notes             string             `json:"notes"`
	CreatedAt         time.Time          `json:"created_at"`
	HasPDF            bool               `json:"has_pdf"`
}

type CVSection struct {
	ID           uuid.UUID       `json:"id"`
	CVVersionID  uuid.UUID       `json:"cv_version_id"`
	SectionKey   string          `json:"section_key"`
	SectionType  string          `json:"section_type"`
	Title        string          `json:"title"`
	SourceFile   string          `json:"source_file"`
	StartByte    *int            `json:"start_byte"`
	EndByte      *int            `json:"end_byte"`
	SortOrder    int             `json:"sort_order"`
	IsEditable   bool            `json:"is_editable"`
	MacroPattern json.RawMessage `json:"macro_pattern"`
	Facts        []CVFact        `json:"facts"`
}

type CVFact struct {
	ID             uuid.UUID       `json:"id"`
	CVVersionID    uuid.UUID       `json:"cv_version_id"`
	SectionID      uuid.UUID       `json:"section_id"`
	SectionType    string          `json:"section_type,omitempty"`
	SectionKey     string          `json:"section_key,omitempty"`
	FactType       string          `json:"fact_type"`
	OriginalText   string          `json:"original_text"`
	StructuredData json.RawMessage `json:"structured_data"`
	SourceFile     string          `json:"source_file"`
	StartByte      *int            `json:"start_byte"`
	EndByte        *int            `json:"end_byte"`
	SortOrder      int             `json:"sort_order"`
	IsVerified     bool            `json:"is_verified"`
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name is required", nil)
		return
	}
	var cv MasterCV
	err := h.db.QueryRow(r.Context(), `
		INSERT INTO master_cvs (user_id, name) VALUES ($1, $2)
		RETURNING id, name, active_version_id, created_at, updated_at
	`, userID, strings.TrimSpace(req.Name)).Scan(&cv.ID, &cv.Name, &cv.ActiveVersionID, &cv.CreatedAt, &cv.UpdatedAt)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, cv)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	rows, err := h.db.Query(r.Context(), `
		SELECT m.id, m.name, m.active_version_id, m.created_at, m.updated_at,
		       (SELECT COUNT(*) FROM cv_versions v WHERE v.master_cv_id = m.id) AS version_count
		FROM master_cvs m
		WHERE m.user_id = $1
		ORDER BY m.updated_at DESC
	`, userID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	defer rows.Close()
	out := make([]MasterCV, 0)
	for rows.Next() {
		var cv MasterCV
		if err := rows.Scan(&cv.ID, &cv.Name, &cv.ActiveVersionID, &cv.CreatedAt, &cv.UpdatedAt, &cv.VersionCount); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
			return
		}
		out = append(out, cv)
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"master_cvs": out})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid master cv id", nil)
		return
	}
	var cv MasterCV
	err = h.db.QueryRow(r.Context(), `
		SELECT id, name, active_version_id, created_at, updated_at
		FROM master_cvs WHERE id = $1 AND user_id = $2
	`, id, userID).Scan(&cv.ID, &cv.Name, &cv.ActiveVersionID, &cv.CreatedAt, &cv.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "master CV not found", nil)
		return
	}
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}

	versions, err := h.listVersions(r.Context(), id)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"master_cv": cv, "versions": versions})
}

func (h *Handler) UploadVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid master cv id", nil)
		return
	}
	var exists bool
	if err := h.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM master_cvs WHERE id=$1 AND user_id=$2)`, id, userID).Scan(&exists); err != nil || !exists {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "master CV not found", nil)
		return
	}

	if err := r.ParseMultipartForm(40 << 20); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid multipart upload", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "file field is required (.tex or .zip)", nil)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, (40<<20)+1))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "failed to read uploaded file", nil)
		return
	}
	if len(data) > 40<<20 {
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "upload exceeds 40 MiB limit", nil)
		return
	}

	var nextVer int
	_ = h.db.QueryRow(r.Context(), `SELECT COALESCE(MAX(version_number), 0) + 1 FROM cv_versions WHERE master_cv_id = $1`, id).Scan(&nextVer)
	storageDir := fmt.Sprintf("master_cvs/%s/v%d/source", id, nextVer)
	notes := strings.TrimSpace(r.FormValue("notes"))
	entryOverride := strings.TrimSpace(r.FormValue("entry_file"))
	engineOverride := strings.TrimSpace(r.FormValue("engine"))

	ext := strings.ToLower(path.Ext(header.Filename))
	var manifest []string
	switch ext {
	case ".zip":
		manifest, err = h.store.ExtractZip(storageDir, data)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "UNSAFE_ARCHIVE", err.Error(), nil)
			return
		}
	case ".tex":
		targetName := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
		if targetName == "" || targetName == "." {
			targetName = "main.tex"
		}
		if err := h.store.Put(path.Join(storageDir, targetName), data); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
			return
		}
		manifest = []string{targetName}
	default:
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "only .tex and .zip files are supported", nil)
		return
	}

	projectFiles, err := h.loadProjectFiles(storageDir, manifest)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	parsed := latex.ParseProject(projectFiles, entryOverride, nil)
	if engineOverride == "pdflatex" || engineOverride == "xelatex" {
		parsed.DetectedEngine = engineOverride
	}

	manifestJSON, _ := json.Marshal(manifest)
	warningsJSON, _ := json.Marshal(parsed.Warnings)
	conf := float32(parsed.Confidence)

	var verID uuid.UUID
	err = h.db.QueryRow(r.Context(), `
		INSERT INTO cv_versions
			(master_cv_id, version_number, storage_dir, entry_file, detected_engine, parse_status, parse_confidence, compile_status, baseline_warnings, file_manifest, notes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'pending',$8,$9,$10)
		RETURNING id
	`, id, nextVer, storageDir, parsed.EntryFile, parsed.DetectedEngine, parsed.Status, conf, warningsJSON, manifestJSON, notes).Scan(&verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}

	if err := h.persistParsedSections(r.Context(), verID, parsed.Sections); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}

	// Automatically promote first version as active master.
	_, _ = h.db.Exec(r.Context(), `
		UPDATE master_cvs
		SET active_version_id = COALESCE(active_version_id, $2), updated_at = now()
		WHERE id = $1
	`, id, verID)

	// Attempt baseline compile asynchronously so upload stays responsive.
	go h.runBaselineCompile(verID, id, nextVer, storageDir, parsed.EntryFile, parsed.DetectedEngine)

	ver, _ := h.getVersion(r.Context(), userID, verID)
	httpapi.WriteJSON(w, http.StatusCreated, map[string]any{
		"version": ver,
		"parse": map[string]any{
			"tier":       parsed.Tier,
			"confidence": parsed.Confidence,
			"status":     parsed.Status,
			"warnings":   parsed.Warnings,
		},
	})
}

func (h *Handler) SetActiveVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid master cv id", nil)
		return
	}
	var req struct {
		VersionID uuid.UUID `json:"version_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.VersionID == uuid.Nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "version_id is required", nil)
		return
	}
	tag, err := h.db.Exec(r.Context(), `
		UPDATE master_cvs m
		SET active_version_id = $3, updated_at = now()
		WHERE m.id = $1 AND m.user_id = $2
		  AND EXISTS (SELECT 1 FROM cv_versions v WHERE v.id = $3 AND v.master_cv_id = $1)
	`, id, userID, req.VersionID)
	if err != nil || tag.RowsAffected() == 0 {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "master CV or version not found", nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"active_version_id": req.VersionID})
}

func (h *Handler) GetVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	ver, err := h.getVersion(r.Context(), userID, verID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, ver)
}

func (h *Handler) GetVersionFiles(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	ver, err := h.getVersion(r.Context(), userID, verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	if reqPath := r.URL.Query().Get("path"); reqPath != "" {
		clean, err := storage.CleanRelPath(reqPath)
		if err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid file path", nil)
			return
		}
		data, err := h.store.Get(path.Join(ver.StorageDir, clean))
		if err != nil {
			httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "file not found", nil)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, map[string]any{"path": clean, "content": string(data)})
		return
	}
	files, err := h.store.ListFiles(ver.StorageDir)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"entry_file": ver.EntryFile, "files": files})
}

func (h *Handler) UpdateRegionMap(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	ver, err := h.getVersion(r.Context(), userID, verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	var req struct {
		Regions []latex.RegionSpec `json:"regions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	raw, _ := json.Marshal(req)
	_, err = h.db.Exec(r.Context(), `UPDATE cv_versions SET region_map = $2 WHERE id = $1`, ver.ID, raw)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "regions": req.Regions})
}

func (h *Handler) Reparse(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	ver, err := h.getVersion(r.Context(), userID, verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	filesList, err := h.store.ListFiles(ver.StorageDir)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	projectFiles, err := h.loadProjectFiles(ver.StorageDir, filesList)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	var mapHolder struct {
		Regions []latex.RegionSpec `json:"regions"`
	}
	_ = json.Unmarshal(ver.RegionMap, &mapHolder)

	parsed := latex.ParseProject(projectFiles, ver.EntryFile, mapHolder.Regions)
	_, _ = h.db.Exec(r.Context(), `DELETE FROM cv_sections WHERE cv_version_id = $1`, ver.ID)
	if err := h.persistParsedSections(r.Context(), ver.ID, parsed.Sections); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	warningsJSON, _ := json.Marshal(parsed.Warnings)
	_, _ = h.db.Exec(r.Context(), `
		UPDATE cv_versions
		SET parse_status=$2, parse_confidence=$3, baseline_warnings=$4, detected_engine=$5
		WHERE id=$1
	`, ver.ID, parsed.Status, float32(parsed.Confidence), warningsJSON, parsed.DetectedEngine)
	httpapi.WriteJSON(w, http.StatusOK, parsed)
}

// CreateEditedVersion saves an updated master CV version cleanly without ever overwriting previous versions.
func (h *Handler) CreateEditedVersion(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid master cv id", nil)
		return
	}
	var req struct {
		BaseVersionID uuid.UUID `json:"base_version_id"`
		FilePath      string    `json:"file_path"`
		Content       string    `json:"content"`
		Notes         string    `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.FilePath == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "file_path and content are required", nil)
		return
	}
	base, err := h.getVersion(r.Context(), userID, req.BaseVersionID)
	if err != nil || base.MasterCVID != id {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "base version not found", nil)
		return
	}
	clean, err := storage.CleanRelPath(req.FilePath)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid file path", nil)
		return
	}
	var nextVer int
	_ = h.db.QueryRow(r.Context(), `SELECT COALESCE(MAX(version_number), 0) + 1 FROM cv_versions WHERE master_cv_id = $1`, id).Scan(&nextVer)
	newDir := fmt.Sprintf("master_cvs/%s/v%d/source", id, nextVer)
	if err := h.store.CloneDir(base.StorageDir, newDir); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	if err := h.store.Put(path.Join(newDir, clean), []byte(req.Content)); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	manifest, _ := h.store.ListFiles(newDir)
	projectFiles, err := h.loadProjectFiles(newDir, manifest)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", err.Error(), nil)
		return
	}
	parsed := latex.ParseProject(projectFiles, base.EntryFile, nil)
	manifestJSON, _ := json.Marshal(manifest)
	warningsJSON, _ := json.Marshal(parsed.Warnings)
	var verID uuid.UUID
	err = h.db.QueryRow(r.Context(), `
		INSERT INTO cv_versions
			(master_cv_id, version_number, storage_dir, entry_file, detected_engine, parse_status, parse_confidence, compile_status, baseline_warnings, file_manifest, notes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'pending',$8,$9,$10)
		RETURNING id
	`, id, nextVer, newDir, parsed.EntryFile, parsed.DetectedEngine, parsed.Status, float32(parsed.Confidence), warningsJSON, manifestJSON, req.Notes).Scan(&verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	_ = h.persistParsedSections(r.Context(), verID, parsed.Sections)
	go h.runBaselineCompile(verID, id, nextVer, newDir, parsed.EntryFile, parsed.DetectedEngine)
	ver, _ := h.getVersion(r.Context(), userID, verID)
	httpapi.WriteJSON(w, http.StatusCreated, ver)
}

func (h *Handler) GetFacts(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	if _, err := h.getVersion(r.Context(), userID, verID); err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	sections, err := LoadStructuredFacts(r.Context(), h.db, verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"sections": sections})
}

func (h *Handler) UpdateFact(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	factID, err := uuid.Parse(chi.URLParam(r, "factId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid fact id", nil)
		return
	}
	if _, err := h.getVersion(r.Context(), userID, verID); err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	var req struct {
		OriginalText *string `json:"original_text"`
		IsVerified   *bool   `json:"is_verified"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON", nil)
		return
	}
	_, err = h.db.Exec(r.Context(), `
		UPDATE cv_facts
		SET original_text = COALESCE($3, original_text),
		    is_verified = COALESCE($4, is_verified)
		WHERE id = $1 AND cv_version_id = $2
	`, factID, verID, req.OriginalText, req.IsVerified)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) TriggerCompile(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	ver, err := h.getVersion(r.Context(), userID, verID)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "version not found", nil)
		return
	}
	engine := ver.DetectedEngine
	var req struct {
		Engine string `json:"engine"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Engine == "pdflatex" || req.Engine == "xelatex" {
		engine = req.Engine
		_, _ = h.db.Exec(r.Context(), `UPDATE cv_versions SET detected_engine=$2 WHERE id=$1`, verID, engine)
	}
	h.runBaselineCompile(ver.ID, ver.MasterCVID, ver.VersionNumber, ver.StorageDir, ver.EntryFile, engine)
	updated, _ := h.getVersion(r.Context(), userID, verID)
	httpapi.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) GetPDF(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	verID, err := uuid.Parse(chi.URLParam(r, "versionId"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid version id", nil)
		return
	}
	var pdfPath *string
	err = h.db.QueryRow(r.Context(), `
		SELECT v.baseline_pdf_path
		FROM cv_versions v
		JOIN master_cvs m ON m.id = v.master_cv_id
		WHERE v.id = $1 AND m.user_id = $2
	`, verID, userID).Scan(&pdfPath)
	if err != nil || pdfPath == nil || *pdfPath == "" {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "baseline PDF not compiled yet", nil)
		return
	}
	data, err := h.store.Get(*pdfPath)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, "NOT_FOUND", "PDF file missing", nil)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="master-cv.pdf"`)
	_, _ = w.Write(data)
}

// Templates CRUD
func (h *Handler) ListTemplates(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	rows, err := h.db.Query(r.Context(), `
		SELECT id, name, engine, entry_file, region_map, baseline_pages, created_at, updated_at
		FROM latex_templates WHERE user_id=$1 ORDER BY updated_at DESC
	`, userID)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0)
	for rows.Next() {
		var id uuid.UUID
		var name, engine, entry string
		var rm json.RawMessage
		var bp *int
		var ca, ua time.Time
		if err := rows.Scan(&id, &name, &engine, &entry, &rm, &bp, &ca, &ua); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "engine": engine, "entry_file": entry,
			"region_map": rm, "baseline_pages": bp, "created_at": ca, "updated_at": ua,
		})
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"templates": out})
}

func (h *Handler) CreateTemplate(w http.ResponseWriter, r *http.Request) {
	userID, _ := auth.UserIDFromContext(r.Context())
	var req struct {
		Name          string          `json:"name"`
		Engine        string          `json:"engine"`
		EntryFile     string          `json:"entry_file"`
		RegionMap     json.RawMessage `json:"region_map"`
		BaselinePages *int            `json:"baseline_pages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name is required", nil)
		return
	}
	if req.Engine != "xelatex" {
		req.Engine = "pdflatex"
	}
	if req.EntryFile == "" {
		req.EntryFile = "main.tex"
	}
	if len(req.RegionMap) == 0 {
		req.RegionMap = json.RawMessage(`{}`)
	}
	var id uuid.UUID
	err := h.db.QueryRow(r.Context(), `
		INSERT INTO latex_templates (user_id, name, engine, entry_file, region_map, baseline_pages)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id
	`, userID, strings.TrimSpace(req.Name), req.Engine, req.EntryFile, req.RegionMap, req.BaselinePages).Scan(&id)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "DB_ERROR", err.Error(), nil)
		return
	}
	httpapi.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": req.Name, "engine": req.Engine, "entry_file": req.EntryFile})
}

// Helpers shared with matching & generation.
func LoadStructuredFacts(ctx context.Context, pool *pgxpool.Pool, verID uuid.UUID) ([]CVSection, error) {
	sRows, err := pool.Query(ctx, `
		SELECT id, cv_version_id, section_key, section_type, title, source_file, start_byte, end_byte, sort_order, is_editable, macro_pattern
		FROM cv_sections WHERE cv_version_id = $1 ORDER BY sort_order ASC
	`, verID)
	if err != nil {
		return nil, err
	}
	defer sRows.Close()
	sections := make([]CVSection, 0)
	byID := map[uuid.UUID]int{}
	for sRows.Next() {
		var s CVSection
		if err := sRows.Scan(&s.ID, &s.CVVersionID, &s.SectionKey, &s.SectionType, &s.Title, &s.SourceFile, &s.StartByte, &s.EndByte, &s.SortOrder, &s.IsEditable, &s.MacroPattern); err != nil {
			return nil, err
		}
		s.Facts = make([]CVFact, 0)
		byID[s.ID] = len(sections)
		sections = append(sections, s)
	}

	fRows, err := pool.Query(ctx, `
		SELECT f.id, f.cv_version_id, f.section_id, s.section_type, s.section_key, f.fact_type, f.original_text, f.structured_data, f.source_file, f.start_byte, f.end_byte, f.sort_order, f.is_verified
		FROM cv_facts f
		JOIN cv_sections s ON s.id = f.section_id
		WHERE f.cv_version_id = $1
		ORDER BY s.sort_order ASC, f.sort_order ASC
	`, verID)
	if err != nil {
		return nil, err
	}
	defer fRows.Close()
	for fRows.Next() {
		var f CVFact
		if err := fRows.Scan(&f.ID, &f.CVVersionID, &f.SectionID, &f.SectionType, &f.SectionKey, &f.FactType, &f.OriginalText, &f.StructuredData, &f.SourceFile, &f.StartByte, &f.EndByte, &f.SortOrder, &f.IsVerified); err != nil {
			return nil, err
		}
		if idx, ok := byID[f.SectionID]; ok {
			sections[idx].Facts = append(sections[idx].Facts, f)
		}
	}
	return sections, nil
}

func (h *Handler) runBaselineCompile(verID, masterID uuid.UUID, verNum int, storageDir, entryFile, engine string) {
	if h.compiler == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()

	_, _ = h.db.Exec(ctx, `UPDATE cv_versions SET compile_status='running' WHERE id=$1`, verID)

	filesList, err := h.store.ListFiles(storageDir)
	if err != nil {
		_, _ = h.db.Exec(ctx, `UPDATE cv_versions SET compile_status='failed' WHERE id=$1`, verID)
		return
	}
	compFiles := make([]compiler.CompileFile, 0, len(filesList))
	for _, f := range filesList {
		data, err := h.store.Get(path.Join(storageDir, f))
		if err != nil {
			continue
		}
		compFiles = append(compFiles, compiler.CompileFile{Path: f, Content: data})
	}
	res, err := h.compiler.Compile(ctx, compiler.CompileRequest{
		Engine:    engine,
		EntryFile: entryFile,
		Files:     compFiles,
	})
	buildDir := fmt.Sprintf("master_cvs/%s/v%d/build", masterID, verNum)
	logPath := path.Join(buildDir, "compile.log")
	_ = h.store.Put(logPath, []byte(res.Log+"\n"+res.Error))

	warningsJSON, _ := json.Marshal(res.Warnings)
	if err != nil || !res.Success || len(res.PDF) == 0 {
		_, _ = h.db.Exec(ctx, `
			UPDATE cv_versions
			SET compile_status='failed', compile_log_path=$2, baseline_warnings=$3
			WHERE id=$1
		`, verID, logPath, warningsJSON)
		return
	}
	pdfPath := path.Join(buildDir, "master.pdf")
	_ = h.store.Put(pdfPath, res.PDF)
	_, _ = h.db.Exec(ctx, `
		UPDATE cv_versions
		SET compile_status='succeeded', baseline_page_count=$2, baseline_pdf_path=$3, compile_log_path=$4, baseline_warnings=$5
		WHERE id=$1
	`, verID, res.PageCount, pdfPath, logPath, warningsJSON)
}

func (h *Handler) persistParsedSections(ctx context.Context, verID uuid.UUID, sections []latex.Section) error {
	for _, s := range sections {
		macroJSON, _ := json.Marshal(s.MacroPattern)
		sb, eb := s.StartByte, s.EndByte
		var secID uuid.UUID
		err := h.db.QueryRow(ctx, `
			INSERT INTO cv_sections (cv_version_id, section_key, section_type, title, source_file, start_byte, end_byte, sort_order, is_editable, macro_pattern)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			RETURNING id
		`, verID, s.Key, s.Type, s.Title, s.SourceFile, sb, eb, s.SortOrder, s.IsEditable, macroJSON).Scan(&secID)
		if err != nil {
			return err
		}
		for _, f := range s.Facts {
			sdJSON, _ := json.Marshal(f.StructuredData)
			fsb, feb := f.StartByte, f.EndByte
			_, err := h.db.Exec(ctx, `
				INSERT INTO cv_facts (cv_version_id, section_id, fact_type, original_text, structured_data, source_file, start_byte, end_byte, sort_order)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			`, verID, secID, f.FactType, f.OriginalText, sdJSON, f.SourceFile, fsb, feb, f.SortOrder)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *Handler) loadProjectFiles(storageDir string, manifest []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(manifest))
	for _, rel := range manifest {
		data, err := h.store.Get(path.Join(storageDir, rel))
		if err != nil {
			return nil, err
		}
		out[rel] = data
	}
	return out, nil
}

func (h *Handler) listVersions(ctx context.Context, masterID uuid.UUID) ([]CVVersion, error) {
	rows, err := h.db.Query(ctx, `
		SELECT id, master_cv_id, template_id, version_number, storage_dir, entry_file, detected_engine,
		       parse_status, parse_confidence, compile_status, baseline_page_count, baseline_pdf_path,
		       baseline_warnings, file_manifest, region_map, notes, created_at
		FROM cv_versions WHERE master_cv_id=$1 ORDER BY version_number DESC
	`, masterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CVVersion, 0)
	for rows.Next() {
		var v CVVersion
		var pdfPath *string
		if err := rows.Scan(&v.ID, &v.MasterCVID, &v.TemplateID, &v.VersionNumber, &v.StorageDir, &v.EntryFile,
			&v.DetectedEngine, &v.ParseStatus, &v.ParseConfidence, &v.CompileStatus, &v.BaselinePageCount,
			&pdfPath, &v.BaselineWarnings, &v.FileManifest, &v.RegionMap, &v.Notes, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.HasPDF = pdfPath != nil && *pdfPath != ""
		out = append(out, v)
	}
	return out, nil
}

func (h *Handler) getVersion(ctx context.Context, userID, verID uuid.UUID) (CVVersion, error) {
	var v CVVersion
	var pdfPath *string
	err := h.db.QueryRow(ctx, `
		SELECT v.id, v.master_cv_id, v.template_id, v.version_number, v.storage_dir, v.entry_file, v.detected_engine,
		       v.parse_status, v.parse_confidence, v.compile_status, v.baseline_page_count, v.baseline_pdf_path,
		       v.baseline_warnings, v.file_manifest, v.region_map, v.notes, v.created_at
		FROM cv_versions v
		JOIN master_cvs m ON m.id = v.master_cv_id
		WHERE v.id = $1 AND m.user_id = $2
	`, verID, userID).Scan(&v.ID, &v.MasterCVID, &v.TemplateID, &v.VersionNumber, &v.StorageDir, &v.EntryFile,
		&v.DetectedEngine, &v.ParseStatus, &v.ParseConfidence, &v.CompileStatus, &v.BaselinePageCount,
		&pdfPath, &v.BaselineWarnings, &v.FileManifest, &v.RegionMap, &v.Notes, &v.CreatedAt)
	if err != nil {
		return CVVersion{}, err
	}
	v.HasPDF = pdfPath != nil && *pdfPath != ""
	return v, nil
}
