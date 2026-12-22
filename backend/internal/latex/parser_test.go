package latex

import (
	"strings"
	"testing"
)

func TestEscapeText(t *testing.T) {
	in := `C++ & Go: 100% #1_fast $10 ~ {a^b} \path`
	out := EscapeText(in)
	for _, expected := range []string{`\&`, `\%`, `\#`, `\_`, `\$`, `\textasciitilde{}`, `\{`, `\}`, `\textasciicircum{}`, `\textbackslash{}`} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in escaped output %q", expected, out)
		}
	}
}

func TestParseProjectMarkersAndBytePreservingSplice(t *testing.T) {
	preamble := "\\documentclass{article}\n\\usepackage[margin=0.5in]{geometry}\n\\begin{document}\n"
	main := preamble + `% CVTAILOR:BEGIN experience.acme
\resumeItem{Built APIs in Go.}
% CVTAILOR:END experience.acme
\end{document}
`
	files := map[string][]byte{"main.tex": []byte(main)}
	parsed := ParseProject(files, "main.tex", nil)
	if parsed.Tier != "markers" || parsed.Confidence != 1.0 {
		t.Fatalf("expected marker parse, got tier=%s conf=%v", parsed.Tier, parsed.Confidence)
	}
	if len(parsed.Sections) != 1 || len(parsed.Sections[0].Facts) != 1 {
		t.Fatalf("unexpected sections/facts: %+v", parsed.Sections)
	}

	fact := parsed.Sections[0].Facts[0]
	innerStart := fact.StructuredData["inner_start"].(int)
	innerEnd := fact.StructuredData["inner_end"].(int)
	updated, err := ApplyEdits(files, []TextEdit{
		{
			File:        "main.tex",
			StartByte:   innerStart,
			EndByte:     innerEnd,
			Replacement: RenderRichText([]RichSegment{{Text: "Built REST APIs in Go & PostgreSQL (99.9% uptime)."}}),
		},
	})
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	res := string(updated["main.tex"])
	if !strings.HasPrefix(res, preamble) {
		t.Fatalf("preamble was mutated!\ngot:\n%s", res)
	}
	if !strings.Contains(res, `Go \& PostgreSQL (99.9\% uptime).`) {
		t.Fatalf("expected safely escaped replacement, got:\n%s", res)
	}
}

func TestParseProjectMultiFileTokenizer(t *testing.T) {
	files := map[string][]byte{
		"main.tex": []byte(`\documentclass{article}
\usepackage{fontspec}
\begin{document}
\input{sections/experience}
\input{sections/projects}
\end{document}`),
		"sections/experience.tex": []byte(`\section{Experience}
\resumeSubheading{Acme Corp}{2024--2025}{Backend Intern}{Remote}
\resumeItem{Designed Go microservices handling {10k} req/s.}
`),
		"sections/projects.tex": []byte(`\section{Projects}
\resumeProjectHeading{\textbf{CV Tailor} $|$ \emph{Go, Next.js}}{2025}
\resumeItem{Implemented deterministic LaTeX parser.}
`),
	}
	parsed := ParseProject(files, "", nil)
	if parsed.DetectedEngine != "xelatex" {
		t.Fatalf("expected xelatex due to fontspec, got %s", parsed.DetectedEngine)
	}
	if parsed.Tier != "tokenizer" || parsed.Status != "parsed" {
		t.Fatalf("unexpected parse status: %+v", parsed)
	}
	if len(parsed.Sections) != 2 {
		t.Fatalf("expected 2 sections across input files, got %d", len(parsed.Sections))
	}
	if parsed.Sections[0].Type != "experience" || parsed.Sections[1].Type != "project" {
		t.Fatalf("wrong section types: %s, %s", parsed.Sections[0].Type, parsed.Sections[1].Type)
	}
}

func TestRenderRichTextBlocksUnsafeURL(t *testing.T) {
	out := RenderRichText([]RichSegment{{Text: "click", URL: "javascript:alert(1)"}})
	if strings.Contains(out, `\href`) {
		t.Fatalf("expected unsafe url scheme to be ignored, got %s", out)
	}
	safe := RenderRichText([]RichSegment{{Text: "GitHub", Bold: true, URL: "https://github.com/example"}})
	if !strings.Contains(safe, `\href{https://github.com/example}{\textbf{GitHub}}`) {
		t.Fatalf("unexpected safe rich text output: %s", safe)
	}
}
