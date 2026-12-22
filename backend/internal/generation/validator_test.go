package generation

import "testing"

func TestValidateTailoredContentCatchesHallucinations(t *testing.T) {
	facts := map[string]SourceFact{
		"f1": {ID: "f1", SectionType: "experience", OriginalText: "Built REST APIs in Go and PostgreSQL reducing latency by 15%."},
		"f2": {ID: "f2", SectionType: "project", OriginalText: "University project exploring Docker containers."},
	}

	content := TailoredContent{
		SelectedExperiences: []TailoredItem{
			{
				ID:            "exp1",
				TailoredText:  "Built Kubernetes microservices in Go reducing latency by 40%.",
				SourceFactIDs: []string{"f1"},
			},
			{
				ID:            "exp2",
				TailoredText:  "Production Docker orchestration at university.",
				SourceFactIDs: []string{"f2"},
			},
			{
				ID:            "exp3",
				TailoredText:  `\textbf{Injected LaTeX}`,
				SourceFactIDs: []string{"unknown"},
			},
		},
	}

	warnings := ValidateTailoredContent(content, facts)
	codes := map[string]bool{}
	for _, w := range warnings {
		codes[w.Code] = true
	}
	for _, expected := range []string{"unverified_metric", "unsupported_keyword", "category_promotion_blocked", "raw_latex_disallowed", "unknown_fact_id"} {
		if !codes[expected] {
			t.Fatalf("expected warning code %q, got warnings: %+v", expected, warnings)
		}
	}
}
