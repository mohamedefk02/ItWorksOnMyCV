package latex

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Section represents a parsed editable region in a LaTeX CV project.
type Section struct {
	Key          string            `json:"section_key"`
	Type         string            `json:"section_type"` // personal|summary|education|experience|project|skills|certification|achievement|language|other
	Title        string            `json:"title"`
	SourceFile   string            `json:"source_file"`
	StartByte    int               `json:"start_byte"`
	EndByte      int               `json:"end_byte"`
	SortOrder    int               `json:"sort_order"`
	IsEditable   bool              `json:"is_editable"`
	MacroPattern map[string]string `json:"macro_pattern"`
	RawText      string            `json:"raw_text"`
	Facts        []ParsedFact      `json:"facts"`
}

// ParsedFact holds an atomic extracted fact anchored to its original byte span.
type ParsedFact struct {
	TempID         string         `json:"temp_id"`
	ParentTempID   string         `json:"parent_temp_id,omitempty"`
	FactType       string         `json:"fact_type"` // entry|bullet|skill_group|metadata
	OriginalText   string         `json:"original_text"`
	StructuredData map[string]any `json:"structured_data"`
	SourceFile     string         `json:"source_file"`
	StartByte      int            `json:"start_byte"`
	EndByte        int            `json:"end_byte"`
	SortOrder      int            `json:"sort_order"`
}

// RegionSpec defines a user-guided editable byte region (Tier 3 fallback).
type RegionSpec struct {
	Key        string `json:"section_key"`
	Type       string `json:"section_type"`
	Title      string `json:"title"`
	SourceFile string `json:"source_file"`
	StartByte  int    `json:"start_byte"`
	EndByte    int    `json:"end_byte"`
}

// ParseResult summarizes project parsing with confidence for fallback decisions.
type ParseResult struct {
	EntryFile      string    `json:"entry_file"`
	DetectedEngine string    `json:"detected_engine"`
	Tier           string    `json:"tier"` // markers | tokenizer | user_mapped
	Confidence     float64   `json:"confidence"`
	Status         string    `json:"status"` // parsed | needs_mapping
	Sections       []Section `json:"sections"`
	Referenced     []string  `json:"referenced_files"`
	Warnings       []string  `json:"warnings"`
}

// TextEdit represents a deterministic byte-range replacement within one file.
type TextEdit struct {
	File        string
	StartByte   int
	EndByte     int
	Replacement string
}

// RichSegment allows safe structured inline formatting without raw LLM LaTeX.
type RichSegment struct {
	Text   string `json:"text"`
	Bold   bool   `json:"bold,omitempty"`
	Italic bool   `json:"italic,omitempty"`
	URL    string `json:"url,omitempty"`
}

var (
	reTexProgram   = regexp.MustCompile(`(?im)^\s*%!\s*TEX\s+program\s*=\s*(xelatex|pdflatex|lualatex)`)
	reXePackages   = regexp.MustCompile(`\\usepackage(?:\[[^\]]*\])?\{[^}]*\b(?:fontspec|unicode-math|polyglossia)\b[^}]*\}`)
	reDocClass     = regexp.MustCompile(`\\documentclass(?:\[[^\]]*\])?\{`)
	reMarkerBegin  = regexp.MustCompile(`(?m)^[ \t]*%[ \t]*CVTAILOR:BEGIN[ \t]+([A-Za-z0-9_.\-]+)[ \t]*\r?$`)
	reMarkerEnd    = regexp.MustCompile(`(?m)^[ \t]*%[ \t]*CVTAILOR:END[ \t]+([A-Za-z0-9_.\-]+)[ \t]*\r?$`)
	reInputInclude = regexp.MustCompile(`\\(?:input|include)\s*\{([^}]+)\}`)
)

// DetectEntryFile finds the primary LaTeX file containing \documentclass.
func DetectEntryFile(files map[string][]byte) string {
	for _, candidate := range []string{"main.tex", "cv.tex", "resume.tex"} {
		if _, ok := files[candidate]; ok {
			return candidate
		}
	}
	var texFiles []string
	for p := range files {
		if strings.HasSuffix(strings.ToLower(p), ".tex") {
			texFiles = append(texFiles, p)
		}
	}
	sort.Strings(texFiles)
	for _, p := range texFiles {
		if reDocClass.Match(files[p]) {
			return p
		}
	}
	if len(texFiles) > 0 {
		return texFiles[0]
	}
	return "main.tex"
}

// DetectEngine selects xelatex when fontspec/unicode-math/polyglossia or magic comments require it.
func DetectEngine(files map[string][]byte, entryFile string) string {
	if content, ok := files[entryFile]; ok {
		if m := reTexProgram.FindSubmatch(content); m != nil {
			if strings.EqualFold(string(m[1]), "xelatex") {
				return "xelatex"
			}
			return "pdflatex"
		}
	}
	for p, content := range files {
		ext := strings.ToLower(path.Ext(p))
		if ext == ".tex" || ext == ".cls" || ext == ".sty" {
			if reXePackages.Match(content) {
				return "xelatex"
			}
		}
	}
	return "pdflatex"
}

// EscapeText escapes all LaTeX special characters deterministically.
func EscapeText(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\textbackslash{}`)
		case '{':
			b.WriteString(`\{`)
		case '}':
			b.WriteString(`\}`)
		case '$':
			b.WriteString(`\$`)
		case '&':
			b.WriteString(`\&`)
		case '%':
			b.WriteString(`\%`)
		case '#':
			b.WriteString(`\#`)
		case '_':
			b.WriteString(`\_`)
		case '~':
			b.WriteString(`\textasciitilde{}`)
		case '^':
			b.WriteString(`\textasciicircum{}`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EscapeURL escapes characters problematic inside \href{URL}{...}.
func EscapeURL(u string) string {
	u = strings.TrimSpace(u)
	replacer := strings.NewReplacer(`%`, `\%`, `#`, `\#`)
	return replacer.Replace(u)
}

// RenderRichText converts structured text segments to safe LaTeX.
func RenderRichText(segments []RichSegment) string {
	var b strings.Builder
	for _, seg := range segments {
		txt := EscapeText(seg.Text)
		if seg.Bold {
			txt = `\textbf{` + txt + `}`
		}
		if seg.Italic {
			txt = `\textit{` + txt + `}`
		}
		if strings.HasPrefix(seg.URL, "https://") || strings.HasPrefix(seg.URL, "http://") || strings.HasPrefix(seg.URL, "mailto:") {
			txt = `\href{` + EscapeURL(seg.URL) + `}{` + txt + `}`
		}
		b.WriteString(txt)
	}
	return b.String()
}

// ParseProject parses a LaTeX project using the 3-tier deterministic strategy.
func ParseProject(files map[string][]byte, entryFile string, customRegions []RegionSpec) ParseResult {
	if entryFile == "" {
		entryFile = DetectEntryFile(files)
	}
	res := ParseResult{
		EntryFile:      entryFile,
		DetectedEngine: DetectEngine(files, entryFile),
	}

	// Build ordered file traversal respecting \input{} / \include{}.
	orderedFiles, warnings := resolveInputGraph(files, entryFile)
	res.Referenced = orderedFiles
	res.Warnings = append(res.Warnings, warnings...)

	// Tier 3: Explicit user-guided region map overrides automatic detection.
	if len(customRegions) > 0 {
		res.Tier = "user_mapped"
		res.Confidence = 1.0
		res.Status = "parsed"
		for i, reg := range customRegions {
			data, ok := files[reg.SourceFile]
			if !ok || reg.StartByte < 0 || reg.EndByte > len(data) || reg.StartByte >= reg.EndByte {
				res.Warnings = append(res.Warnings, fmt.Sprintf("skipped invalid region %q", reg.Key))
				continue
			}
			raw := string(data[reg.StartByte:reg.EndByte])
			sec := Section{
				Key:          reg.Key,
				Type:         normalizeSectionType(reg.Type, reg.Title),
				Title:        reg.Title,
				SourceFile:   reg.SourceFile,
				StartByte:    reg.StartByte,
				EndByte:      reg.EndByte,
				SortOrder:    i,
				IsEditable:   true,
				MacroPattern: detectMacroPattern(raw),
				RawText:      raw,
			}
			sec.Facts = extractFactsFromRegion(sec.Key, sec.SourceFile, reg.StartByte, raw)
			res.Sections = append(res.Sections, sec)
		}
		return res
	}

	// Tier 1: Explicit % CVTAILOR:BEGIN / % CVTAILOR:END markers.
	var marked []Section
	for _, f := range orderedFiles {
		sections := parseMarkers(f, string(files[f]), len(marked))
		marked = append(marked, sections...)
	}
	if len(marked) > 0 {
		res.Tier = "markers"
		res.Confidence = 1.0
		res.Status = "parsed"
		res.Sections = marked
		return res
	}

	// Tier 2: Span-indexed tokenizer across \section{...} blocks.
	var auto []Section
	for _, f := range orderedFiles {
		src := string(files[f])
		bodyStart, bodyEnd := findDocumentBody(src)
		if bodyStart < 0 {
			// Included section file without \begin{document}.
			bodyStart, bodyEnd = 0, len(src)
		}
		secs := parseSectionsByTokenizer(f, src, bodyStart, bodyEnd, len(auto))
		auto = append(auto, secs...)
	}
	res.Tier = "tokenizer"
	res.Sections = auto

	totalFacts := 0
	for _, s := range auto {
		totalFacts += len(s.Facts)
	}
	switch {
	case len(auto) >= 3 && totalFacts >= 3:
		res.Confidence = 0.85
		res.Status = "parsed"
	case len(auto) >= 1 && totalFacts >= 1:
		res.Confidence = 0.55
		res.Status = "parsed"
		res.Warnings = append(res.Warnings, "automatic LaTeX parsing found limited structure; review sections or add % CVTAILOR:BEGIN/END markers")
	default:
		res.Confidence = 0.2
		res.Status = "needs_mapping"
		res.Warnings = append(res.Warnings, "could not reliably identify editable sections automatically; please map regions manually or add % CVTAILOR:BEGIN/END markers")
	}
	return res
}

func resolveInputGraph(files map[string][]byte, entry string) ([]string, []string) {
	visited := map[string]bool{}
	var order []string
	var warnings []string

	var walk func(file string)
	walk = func(file string) {
		file = path.Clean(strings.ReplaceAll(file, "\\", "/"))
		if visited[file] {
			return
		}
		data, ok := files[file]
		if !ok {
			if !strings.HasSuffix(strings.ToLower(file), ".tex") {
				if _, okTex := files[file+".tex"]; okTex {
					file = file + ".tex"
					data = files[file]
					ok = true
				}
			}
		}
		if !ok {
			warnings = append(warnings, fmt.Sprintf("referenced file %q not found in project", file))
			return
		}
		visited[file] = true
		order = append(order, file)

		// Scan non-comment lines for \input{...} or \include{...}.
		src := string(data)
		for _, m := range reInputInclude.FindAllStringSubmatchIndex(src, -1) {
			if isInsideComment(src, m[0]) {
				continue
			}
			target := strings.TrimSpace(src[m[2]:m[3]])
			if target == "" || strings.HasPrefix(target, "/") {
				continue
			}
			baseDir := path.Dir(file)
			resolved := target
			if baseDir != "." {
				if _, ok := files[path.Join(baseDir, target)]; ok {
					resolved = path.Join(baseDir, target)
				} else if _, ok := files[path.Join(baseDir, target+".tex")]; ok {
					resolved = path.Join(baseDir, target+".tex")
				}
			}
			walk(resolved)
		}
	}

	walk(entry)
	return order, warnings
}

func parseMarkers(fileName, src string, baseOrder int) []Section {
	begins := reMarkerBegin.FindAllStringSubmatchIndex(src, -1)
	ends := reMarkerEnd.FindAllStringSubmatchIndex(src, -1)
	if len(begins) == 0 || len(ends) == 0 {
		return nil
	}

	endByKey := map[string]int{}
	for _, e := range ends {
		key := src[e[2]:e[3]]
		endByKey[key] = e[0]
	}

	var sections []Section
	for _, b := range begins {
		key := src[b[2]:b[3]]
		endPos, ok := endByKey[key]
		if !ok || endPos <= b[1] {
			continue
		}
		// Advance past newline after BEGIN comment line.
		startPos := b[1]
		if startPos < len(src) && src[startPos] == '\n' {
			startPos++
		}
		raw := src[startPos:endPos]
		sec := Section{
			Key:          key,
			Type:         normalizeSectionType("", key),
			Title:        humanizeKey(key),
			SourceFile:   fileName,
			StartByte:    startPos,
			EndByte:      endPos,
			SortOrder:    baseOrder + len(sections),
			IsEditable:   true,
			MacroPattern: detectMacroPattern(raw),
			RawText:      raw,
		}
		sec.Facts = extractFactsFromRegion(sec.Key, fileName, startPos, raw)
		sections = append(sections, sec)
	}
	return sections
}

func findDocumentBody(src string) (int, int) {
	beginToken := `\begin{document}`
	endToken := `\end{document}`
	start := strings.Index(src, beginToken)
	if start == -1 {
		return -1, -1
	}
	bodyStart := start + len(beginToken)
	end := strings.LastIndex(src, endToken)
	if end == -1 || end <= bodyStart {
		return bodyStart, len(src)
	}
	return bodyStart, end
}

// parseSectionsByTokenizer locates \section{...} and \section*{...} using balanced-brace parsing.
func parseSectionsByTokenizer(fileName, src string, bodyStart, bodyEnd, baseOrder int) []Section {
	type secHeader struct {
		cmdStart   int
		contentPos int
		title      string
	}
	var headers []secHeader
	sub := src[bodyStart:bodyEnd]
	for i := 0; i < len(sub); i++ {
		if sub[i] == '%' && !isEscaped(sub, i) {
			for i < len(sub) && sub[i] != '\n' {
				i++
			}
			continue
		}
		if sub[i] == '\\' && !isEscaped(sub, i) {
			if strings.HasPrefix(sub[i:], `\section`) {
				pos := i + len(`\section`)
				if pos < len(sub) && (isASCIILetter(sub[pos])) {
					continue
				}
				if pos < len(sub) && sub[pos] == '*' {
					pos++
				}
				pos = skipSpaces(sub, pos)
				if pos < len(sub) && sub[pos] == '{' {
					title, endBrace, ok := readBalancedBrace(sub, pos)
					if ok {
						headers = append(headers, secHeader{
							cmdStart:   bodyStart + i,
							contentPos: bodyStart + endBrace + 1,
							title:      strings.TrimSpace(stripSimpleMacros(title)),
						})
						i = endBrace
					}
				}
			}
		}
	}

	var sections []Section
	// Capture personal header before first section if substantial.
	if len(headers) > 0 && headers[0].cmdStart > bodyStart {
		headerRaw := strings.TrimSpace(src[bodyStart:headers[0].cmdStart])
		if len(headerRaw) > 20 {
			sections = append(sections, Section{
				Key:          fmt.Sprintf("personal_%d", baseOrder),
				Type:         "personal",
				Title:        "Header & Contact",
				SourceFile:   fileName,
				StartByte:    bodyStart,
				EndByte:      headers[0].cmdStart,
				SortOrder:    baseOrder,
				IsEditable:   false,
				MacroPattern: map[string]string{"kind": "header"},
				RawText:      src[bodyStart:headers[0].cmdStart],
				Facts: []ParsedFact{
					{
						TempID:         fmt.Sprintf("personal_%d_f0", baseOrder),
						FactType:       "metadata",
						OriginalText:   cleanLaTeXDisplay(headerRaw),
						StructuredData: map[string]any{},
						SourceFile:     fileName,
						StartByte:      bodyStart,
						EndByte:        headers[0].cmdStart,
						SortOrder:      0,
					},
				},
			})
		}
	}

	for idx, h := range headers {
		end := bodyEnd
		if idx+1 < len(headers) {
			end = headers[idx+1].cmdStart
		}
		raw := src[h.contentPos:end]
		key := slugify(h.title)
		if key == "" {
			key = fmt.Sprintf("section_%d", baseOrder+len(sections))
		}
		sec := Section{
			Key:          fmt.Sprintf("%s_%d", key, idx),
			Type:         normalizeSectionType("", h.title),
			Title:        h.title,
			SourceFile:   fileName,
			StartByte:    h.contentPos,
			EndByte:      end,
			SortOrder:    baseOrder + len(sections),
			IsEditable:   true,
			MacroPattern: detectMacroPattern(raw),
			RawText:      raw,
		}
		sec.Facts = extractFactsFromRegion(sec.Key, fileName, h.contentPos, raw)
		sections = append(sections, sec)
	}
	return sections
}

func extractFactsFromRegion(secKey, fileName string, baseOffset int, raw string) []ParsedFact {
	var facts []ParsedFact
	order := 0

	// Extract \resumeItem{...} bullets with exact spans.
	i := 0
	foundStructured := false
	for i < len(raw) {
		if raw[i] == '%' && !isEscaped(raw, i) {
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			continue
		}
		if raw[i] == '\\' && !isEscaped(raw, i) {
			switch {
			case hasCommand(raw, i, `\resumeItem`):
				pos := skipSpaces(raw, i+len(`\resumeItem`))
				if pos < len(raw) && raw[pos] == '{' {
					val, endBrace, ok := readBalancedBrace(raw, pos)
					if ok {
						foundStructured = true
						facts = append(facts, ParsedFact{
							TempID:         fmt.Sprintf("%s_f%d", secKey, order),
							FactType:       "bullet",
							OriginalText:   cleanLaTeXDisplay(val),
							StructuredData: map[string]any{"macro": `\resumeItem`, "inner_start": baseOffset + pos + 1, "inner_end": baseOffset + endBrace},
							SourceFile:     fileName,
							StartByte:      baseOffset + i,
							EndByte:        baseOffset + endBrace + 1,
							SortOrder:      order,
						})
						order++
						i = endBrace
					}
				}
			case hasCommand(raw, i, `\resumeSubheading`):
				pos := skipSpaces(raw, i+len(`\resumeSubheading`))
				args, endPos, ok := readNBalancedBraces(raw, pos, 4)
				if ok {
					foundStructured = true
					facts = append(facts, ParsedFact{
						TempID:       fmt.Sprintf("%s_f%d", secKey, order),
						FactType:     "entry",
						OriginalText: fmt.Sprintf("%s — %s (%s, %s)", cleanLaTeXDisplay(args[0]), cleanLaTeXDisplay(args[2]), cleanLaTeXDisplay(args[1]), cleanLaTeXDisplay(args[3])),
						StructuredData: map[string]any{
							"macro":    `\resumeSubheading`,
							"title":    cleanLaTeXDisplay(args[0]),
							"dates":    cleanLaTeXDisplay(args[1]),
							"subtitle": cleanLaTeXDisplay(args[2]),
							"location": cleanLaTeXDisplay(args[3]),
						},
						SourceFile: fileName,
						StartByte:  baseOffset + i,
						EndByte:    baseOffset + endPos,
						SortOrder:  order,
					})
					order++
					i = endPos - 1
				}
			case hasCommand(raw, i, `\resumeProjectHeading`):
				pos := skipSpaces(raw, i+len(`\resumeProjectHeading`))
				args, endPos, ok := readNBalancedBraces(raw, pos, 2)
				if ok {
					foundStructured = true
					facts = append(facts, ParsedFact{
						TempID:       fmt.Sprintf("%s_f%d", secKey, order),
						FactType:     "entry",
						OriginalText: fmt.Sprintf("%s (%s)", cleanLaTeXDisplay(args[0]), cleanLaTeXDisplay(args[1])),
						StructuredData: map[string]any{
							"macro": `\resumeProjectHeading`,
							"title": cleanLaTeXDisplay(args[0]),
							"dates": cleanLaTeXDisplay(args[1]),
						},
						SourceFile: fileName,
						StartByte:  baseOffset + i,
						EndByte:    baseOffset + endPos,
						SortOrder:  order,
					})
					order++
					i = endPos - 1
				}
			case hasCommand(raw, i, `\cventry`):
				pos := skipSpaces(raw, i+len(`\cventry`))
				args, endPos, ok := readNBalancedBraces(raw, pos, 6)
				if ok {
					foundStructured = true
					facts = append(facts, ParsedFact{
						TempID:       fmt.Sprintf("%s_f%d", secKey, order),
						FactType:     "entry",
						OriginalText: strings.TrimSpace(fmt.Sprintf("%s — %s, %s (%s)", cleanLaTeXDisplay(args[1]), cleanLaTeXDisplay(args[2]), cleanLaTeXDisplay(args[3]), cleanLaTeXDisplay(args[0]))),
						StructuredData: map[string]any{
							"macro":       `\cventry`,
							"dates":       cleanLaTeXDisplay(args[0]),
							"title":       cleanLaTeXDisplay(args[1]),
							"org":         cleanLaTeXDisplay(args[2]),
							"location":    cleanLaTeXDisplay(args[3]),
							"description": cleanLaTeXDisplay(args[5]),
						},
						SourceFile: fileName,
						StartByte:  baseOffset + i,
						EndByte:    baseOffset + endPos,
						SortOrder:  order,
					})
					order++
					i = endPos - 1
				}
			case hasCommand(raw, i, `\item`):
				startContent := i + len(`\item`)
				if startContent < len(raw) && raw[startContent] == '[' {
					if closeIdx := strings.IndexByte(raw[startContent:], ']'); closeIdx > 0 {
						startContent += closeIdx + 1
					}
				}
				endItem := findNextItemBoundary(raw, startContent)
				text := cleanLaTeXDisplay(raw[startContent:endItem])
				if len(text) > 3 {
					foundStructured = true
					facts = append(facts, ParsedFact{
						TempID:         fmt.Sprintf("%s_f%d", secKey, order),
						FactType:       "bullet",
						OriginalText:   text,
						StructuredData: map[string]any{"macro": `\item`, "inner_start": baseOffset + startContent, "inner_end": baseOffset + endItem},
						SourceFile:     fileName,
						StartByte:      baseOffset + i,
						EndByte:        baseOffset + endItem,
						SortOrder:      order,
					})
					order++
				}
				i = endItem - 1
			}
		}
		i++
	}

	if !foundStructured {
		trimmed := cleanLaTeXDisplay(raw)
		if trimmed != "" {
			facts = append(facts, ParsedFact{
				TempID:         fmt.Sprintf("%s_f0", secKey),
				FactType:       "metadata",
				OriginalText:   trimmed,
				StructuredData: map[string]any{"macro": "raw"},
				SourceFile:     fileName,
				StartByte:      baseOffset,
				EndByte:        baseOffset + len(raw),
				SortOrder:      0,
			})
		}
	}
	return facts
}

// ApplyEdits splices non-overlapping byte-range edits in reverse order per file.
// Untouched regions stay byte-for-byte identical.
func ApplyEdits(files map[string][]byte, edits []TextEdit) (map[string][]byte, error) {
	out := make(map[string][]byte, len(files))
	for k, v := range files {
		cp := make([]byte, len(v))
		copy(cp, v)
		out[k] = cp
	}

	byFile := map[string][]TextEdit{}
	for _, e := range edits {
		byFile[e.File] = append(byFile[e.File], e)
	}

	for file, fileEdits := range byFile {
		content, ok := out[file]
		if !ok {
			return nil, fmt.Errorf("edit targets missing file %q", file)
		}
		sort.Slice(fileEdits, func(i, j int) bool {
			return fileEdits[i].StartByte > fileEdits[j].StartByte
		})
		lastStart := len(content) + 1
		for _, e := range fileEdits {
			if e.StartByte < 0 || e.EndByte > len(content) || e.StartByte > e.EndByte {
				return nil, fmt.Errorf("invalid byte span [%d:%d] in %s (len=%d)", e.StartByte, e.EndByte, file, len(content))
			}
			if e.EndByte > lastStart {
				return nil, fmt.Errorf("overlapping edit spans in %s at %d", file, e.StartByte)
			}
			updated := make([]byte, 0, len(content)-(e.EndByte-e.StartByte)+len(e.Replacement))
			updated = append(updated, content[:e.StartByte]...)
			updated = append(updated, e.Replacement...)
			updated = append(updated, content[e.EndByte:]...)
			content = updated
			lastStart = e.StartByte
		}
		out[file] = content
	}
	return out, nil
}

func detectMacroPattern(raw string) map[string]string {
	switch {
	case strings.Contains(raw, `\resumeItem`):
		return map[string]string{"bullet_macro": `\resumeItem`}
	case strings.Contains(raw, `\cventry`):
		return map[string]string{"entry_macro": `\cventry`}
	case strings.Contains(raw, `\item`):
		return map[string]string{"bullet_macro": `\item`}
	default:
		return map[string]string{"bullet_macro": "plain"}
	}
}

func normalizeSectionType(explicit, label string) string {
	s := strings.ToLower(strings.TrimSpace(explicit))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(label))
	}
	switch {
	case strings.Contains(s, "personal") || strings.Contains(s, "contact") || strings.Contains(s, "header"):
		return "personal"
	case strings.Contains(s, "summary") || strings.Contains(s, "profile") || strings.Contains(s, "objective") || strings.Contains(s, "about"):
		return "summary"
	case strings.Contains(s, "educat") || strings.Contains(s, "academic"):
		return "education"
	case strings.Contains(s, "experi") || strings.Contains(s, "work") || strings.Contains(s, "employ") || strings.Contains(s, "intern"):
		return "experience"
	case strings.Contains(s, "project"):
		return "project"
	case strings.Contains(s, "skill") || strings.Contains(s, "technolog") || strings.Contains(s, "stack"):
		return "skills"
	case strings.Contains(s, "certif") || strings.Contains(s, "licens"):
		return "certification"
	case strings.Contains(s, "achiev") || strings.Contains(s, "award") || strings.Contains(s, "honor"):
		return "achievement"
	case strings.Contains(s, "languag"):
		return "language"
	default:
		return "other"
	}
}

func hasCommand(s string, idx int, cmd string) bool {
	if !strings.HasPrefix(s[idx:], cmd) {
		return false
	}
	next := idx + len(cmd)
	if next >= len(s) {
		return true
	}
	return !isASCIILetter(s[next])
}

func readBalancedBrace(s string, openIdx int) (string, int, bool) {
	if openIdx >= len(s) || s[openIdx] != '{' {
		return "", -1, false
	}
	depth := 0
	for i := openIdx; i < len(s); i++ {
		if s[i] == '%' && !isEscaped(s, i) {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if s[i] == '{' && !isEscaped(s, i) {
			depth++
		} else if s[i] == '}' && !isEscaped(s, i) {
			depth--
			if depth == 0 {
				return s[openIdx+1 : i], i, true
			}
		}
	}
	return "", -1, false
}

func readNBalancedBraces(s string, pos, n int) ([]string, int, bool) {
	args := make([]string, 0, n)
	cur := pos
	for i := 0; i < n; i++ {
		cur = skipSpaces(s, cur)
		if cur >= len(s) || s[cur] != '{' {
			return nil, -1, false
		}
		val, endIdx, ok := readBalancedBrace(s, cur)
		if !ok {
			return nil, -1, false
		}
		args = append(args, val)
		cur = endIdx + 1
	}
	return args, cur, true
}

func findNextItemBoundary(raw string, start int) int {
	for i := start; i < len(raw); i++ {
		if raw[i] == '%' && !isEscaped(raw, i) {
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			continue
		}
		if raw[i] == '\\' && !isEscaped(raw, i) {
			if hasCommand(raw, i, `\item`) || strings.HasPrefix(raw[i:], `\end{`) || hasCommand(raw, i, `\resumeItem`) || hasCommand(raw, i, `\resumeSubheading`) {
				return i
			}
		}
	}
	return len(raw)
}

func isEscaped(s string, idx int) bool {
	count := 0
	for i := idx - 1; i >= 0 && s[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func isInsideComment(src string, idx int) bool {
	lineStart := strings.LastIndexByte(src[:idx], '\n') + 1
	for i := lineStart; i < idx; i++ {
		if src[i] == '%' && !isEscaped(src, i) {
			return true
		}
	}
	return false
}

func skipSpaces(s string, pos int) int {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t' || s[pos] == '\r' || s[pos] == '\n') {
		pos++
	}
	return pos
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

var (
	reStripCmd   = regexp.MustCompile(`\\(?:textbf|textit|emph|underline|small|normalsize|textsc|texttt|href\{[^}]*\})\{([^{}]*)\}`)
	reLineBreak  = regexp.MustCompile(`\\\\`)
	reMultiSpace = regexp.MustCompile(`[ \t\r\n]+`)
)

func stripSimpleMacros(s string) string {
	for i := 0; i < 4; i++ {
		next := reStripCmd.ReplaceAllString(s, "$1")
		if next == s {
			break
		}
		s = next
	}
	return s
}

func cleanLaTeXDisplay(s string) string {
	s = stripSimpleMacros(s)
	s = reLineBreak.ReplaceAllString(s, " ")
	replacer := strings.NewReplacer(`\&`, "&", `\%`, "%", `\$`, "$", `\#`, "#", `\_`, "_", `\{`, "{", `\}`, "}", "~", " ")
	s = replacer.Replace(s)
	s = strings.TrimSpace(reMultiSpace.ReplaceAllString(s, " "))
	return s
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('_')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func humanizeKey(key string) string {
	parts := strings.FieldsFunc(key, func(r rune) bool { return r == '_' || r == '.' || r == '-' })
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
