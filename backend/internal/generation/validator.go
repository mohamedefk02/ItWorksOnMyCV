package generation

import (
	"fmt"
	"regexp"
	"strings"
)

// TailoredItem represents a single generated/editable CV bullet or entry traceable to cv_facts.
type TailoredItem struct {
	ID            string   `json:"id"`
	SectionKey    string   `json:"section_key"`
	OriginalText  string   `json:"original_text"`
	TailoredText  string   `json:"tailored_text"`
	SourceFactIDs []string `json:"source_fact_ids"`
	ChangeType    string   `json:"change_type"` // unchanged|reworded|condensed|reordered
	Rationale     string   `json:"rationale"`
	Decision      string   `json:"decision"` // pending|accepted|rejected|edited
}

// TailoredContent matches the structured JSON contract returned by Gemini (zero raw LaTeX).
type TailoredContent struct {
	ProfessionalSummary string         `json:"professional_summary"`
	SelectedExperiences []TailoredItem `json:"selected_experiences"`
	SelectedProjects    []TailoredItem `json:"selected_projects"`
	TechnicalSkills     []TailoredItem `json:"technical_skills"`
	Education           []TailoredItem `json:"education"`
	Changes             []string       `json:"changes"`
	Warnings            []string       `json:"warnings"`
}

// ValidationWarning flags possible fabrication, missing provenance, or category drift.
type ValidationWarning struct {
	Severity string `json:"severity"` // error | warning
	Code     string `json:"code"`
	ItemID   string `json:"item_id"`
	Message  string `json:"message"`
}

// SourceFact is the minimal authoritative record used by the deterministic anti-hallucination validator.
type SourceFact struct {
	ID           string
	SectionType  string
	OriginalText string
}

var (
	reMetricToken = regexp.MustCompile(`\b\d+(?:[.,]\d+)?%?\+?(?:x|k|m|b|ms|s|gb|mb|tb)?\b`)
	reRawLaTeX    = regexp.MustCompile(`\\(?:documentclass|usepackage|begin|end|vspace|hspace|section|textbf|textit|resumeItem|write18)\b`)
)

// ValidateTailoredContent performs deterministic Go checks on AI-generated CV content.
func ValidateTailoredContent(content TailoredContent, facts map[string]SourceFact) []ValidationWarning {
	var warnings []ValidationWarning

	// Build lowercase master vocabulary for lightweight unsupported-tech checks.
	var vocabBuilder strings.Builder
	for _, f := range facts {
		vocabBuilder.WriteByte(' ')
		vocabBuilder.WriteString(strings.ToLower(f.OriginalText))
	}
	masterCorpus := vocabBuilder.String()

	checkGroup := func(expectedSection string, items []TailoredItem) {
		for _, item := range items {
			if reRawLaTeX.MatchString(item.TailoredText) {
				warnings = append(warnings, ValidationWarning{
					Severity: "error",
					Code:     "raw_latex_disallowed",
					ItemID:   item.ID,
					Message:  "generated content must not contain raw LaTeX commands",
				})
			}
			if len(item.SourceFactIDs) == 0 {
				warnings = append(warnings, ValidationWarning{
					Severity: "error",
					Code:     "missing_source_fact",
					ItemID:   item.ID,
					Message:  fmt.Sprintf("item %q does not reference any master CV fact", item.ID),
				})
				continue
			}

			var sourceText strings.Builder
			for _, fid := range item.SourceFactIDs {
				sf, ok := facts[fid]
				if !ok {
					warnings = append(warnings, ValidationWarning{
						Severity: "error",
						Code:     "unknown_fact_id",
						ItemID:   item.ID,
						Message:  fmt.Sprintf("item %q references unknown fact ID %q", item.ID, fid),
					})
					continue
				}
				// Prevent promoting academic/personal project into professional experience.
				if expectedSection == "experience" && (sf.SectionType == "project" || sf.SectionType == "education") {
					warnings = append(warnings, ValidationWarning{
						Severity: "error",
						Code:     "category_promotion_blocked",
						ItemID:   item.ID,
						Message:  fmt.Sprintf("fact %q from section %q cannot be presented as professional experience", fid, sf.SectionType),
					})
				}
				sourceText.WriteByte(' ')
				sourceText.WriteString(strings.ToLower(sf.OriginalText))
			}

			srcLower := sourceText.String()
			// Flag any metric/number/percentage present in tailored text but absent from referenced source facts.
			for _, tok := range reMetricToken.FindAllString(strings.ToLower(item.TailoredText), -1) {
				if !strings.Contains(srcLower, tok) {
					warnings = append(warnings, ValidationWarning{
						Severity: "warning",
						Code:     "unverified_metric",
						ItemID:   item.ID,
						Message:  fmt.Sprintf("number/metric %q does not appear in referenced master CV fact(s)", tok),
					})
				}
			}

			// Flag capitalized technical tokens (e.g. Kubernetes, Terraform, Rust) not anywhere in the master CV corpus.
			for _, word := range extractCandidateTechTokens(item.TailoredText) {
				if len(word) >= 3 && !strings.Contains(masterCorpus, strings.ToLower(word)) {
					warnings = append(warnings, ValidationWarning{
						Severity: "warning",
						Code:     "unsupported_keyword",
						ItemID:   item.ID,
						Message:  fmt.Sprintf("term %q was not found in the master CV evidence corpus", word),
					})
				}
			}
		}
	}

	checkGroup("experience", content.SelectedExperiences)
	checkGroup("project", content.SelectedProjects)
	checkGroup("skills", content.TechnicalSkills)
	checkGroup("education", content.Education)

	return warnings
}

var commonProseWords = map[string]bool{
	"The": true, "And": true, "For": true, "With": true, "Built": true, "Led": true,
	"Designed": true, "Developed": true, "Implemented": true, "Improved": true,
	"Reduced": true, "Increased": true, "Engineered": true, "Delivered": true,
	"Created": true, "Managed": true, "Optimized": true, "Automated": true,
	"Architected": true, "Collaborated": true, "Using": true, "Across": true,
	"Supported": true, "Maintained": true, "Integrated": true, "Deployed": true,
	"Refactored": true, "Monitored": true, "Scaled": true, "Streamlined": true,
}

func extractCandidateTechTokens(text string) []string {
	seen := map[string]bool{}
	var out []string
	re := regexp.MustCompile(`\b[A-Z][A-Za-z0-9.+#-]{1,}\b`)
	for _, tok := range re.FindAllString(text, -1) {
		if commonProseWords[tok] || seen[tok] {
			continue
		}
		seen[tok] = true
		out = append(out, tok)
	}
	return out
}
