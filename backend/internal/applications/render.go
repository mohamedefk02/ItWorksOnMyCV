package applications

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/cvtailor/backend/internal/generation"
	"github.com/cvtailor/backend/internal/latex"
	"github.com/cvtailor/backend/internal/mastercv"
	"github.com/cvtailor/backend/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RenderTailoredProject clones the immutable master CV project and deterministically
// splices ONLY approved/edited/accepted text into the original byte spans.
// Preamble, margins, fonts, .cls/.sty, and untouched regions remain byte-for-byte identical.
func RenderTailoredProject(
	ctx context.Context,
	pool *pgxpool.Pool,
	store storage.Store,
	sourceCVVerID uuid.UUID,
	dstProjectDir string,
	content generation.TailoredContent,
) (string, int, []string, error) {
	var srcDir, entryFile string
	var baselinePages *int
	err := pool.QueryRow(ctx, `
		SELECT storage_dir, entry_file, baseline_page_count FROM cv_versions WHERE id=$1
	`, sourceCVVerID).Scan(&srcDir, &entryFile, &baselinePages)
	if err != nil {
		return "", 0, nil, fmt.Errorf("load source master CV version: %w", err)
	}
	if err := store.CloneDir(srcDir, dstProjectDir); err != nil {
		return "", 0, nil, fmt.Errorf("clone master CV project: %w", err)
	}

	filesList, err := store.ListFiles(dstProjectDir)
	if err != nil {
		return "", 0, nil, err
	}
	projectFiles := make(map[string][]byte, len(filesList))
	for _, rel := range filesList {
		data, err := store.Get(path.Join(dstProjectDir, rel))
		if err != nil {
			continue
		}
		projectFiles[rel] = data
	}

	// Build fact lookup by UUID string for exact span replacement.
	sections, err := mastercv.LoadStructuredFacts(ctx, pool, sourceCVVerID)
	if err != nil {
		return "", 0, nil, err
	}
	factByID := map[string]mastercv.CVFact{}
	for _, s := range sections {
		for _, f := range s.Facts {
			factByID[f.ID.String()] = f
		}
	}

	var edits []latex.TextEdit
	var warnings []string
	usedSpan := map[string]bool{}

	applyItems := func(items []generation.TailoredItem) {
		for _, item := range items {
			if item.Decision == "rejected" {
				continue
			}
			// Only replace text when user accepted or edited, or when non-empty and changed.
			text := strings.TrimSpace(item.TailoredText)
			if text == "" || text == strings.TrimSpace(item.OriginalText) {
				continue
			}
			if len(item.SourceFactIDs) == 0 {
				continue
			}
			sf, ok := factByID[item.SourceFactIDs[0]]
			if !ok {
				warnings = append(warnings, fmt.Sprintf("skipped item %q: source fact not found", item.ID))
				continue
			}
			var meta map[string]any
			_ = json.Unmarshal(sf.StructuredData, &meta)
			start, end := 0, 0
			if v, ok := meta["inner_start"].(float64); ok {
				start = int(v)
			} else if sf.StartByte != nil {
				start = *sf.StartByte
			}
			if v, ok := meta["inner_end"].(float64); ok {
				end = int(v)
			} else if sf.EndByte != nil {
				end = *sf.EndByte
			}
			if start <= 0 || end <= start {
				warnings = append(warnings, fmt.Sprintf("item %q mapped to non-replaceable span; preserved original source", item.ID))
				continue
			}
			spanKey := fmt.Sprintf("%s:%d:%d", sf.SourceFile, start, end)
			if usedSpan[spanKey] {
				continue
			}
			usedSpan[spanKey] = true

			escaped := latex.EscapeText(text)
			edits = append(edits, latex.TextEdit{
				File:        sf.SourceFile,
				StartByte:   start,
				EndByte:     end,
				Replacement: escaped,
			})
		}
	}

	applyItems(content.SelectedExperiences)
	applyItems(content.SelectedProjects)
	applyItems(content.TechnicalSkills)
	applyItems(content.Education)

	if len(edits) > 0 {
		updated, err := latex.ApplyEdits(projectFiles, edits)
		if err != nil {
			warnings = append(warnings, "could not apply automatic byte-span replacement: "+err.Error())
		} else {
			for rel, data := range updated {
				if err := store.Put(path.Join(dstProjectDir, rel), data); err != nil {
					return "", 0, warnings, err
				}
			}
		}
	}

	bp := 0
	if baselinePages != nil {
		bp = *baselinePages
	}
	return entryFile, bp, warnings, nil
}
