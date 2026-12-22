package sanitize

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var dangerousDirectives = []struct {
	name string
	re   *regexp.Regexp
}{
	{name: "write18", re: regexp.MustCompile(`\\(?:immediate\s*)?write18\b`)},
	{name: "shell_pipe_input", re: regexp.MustCompile(`\\(?:input|include|openin)\s*\{?\s*\|`)},
	{name: "catcode_override_active", re: regexp.MustCompile(`\\catcode\s*` + "`" + `?\\`)},
	{name: "abs_file_access", re: regexp.MustCompile(`\\(?:input|include|includegraphics)\s*(?:\[[^\]]*\])?\s*\{\s*(?:/|[A-Za-z]:\\|\.\./)`)},
	{name: "stream_file_access", re: regexp.MustCompile(`\\(?:openin|openout)\s*(?:\\[A-Za-z]+|\d+)?\s*=?\s*(?:\{\s*)?(?:/|[A-Za-z]:\\|\.\./|\|)`)},
	{name: "directlua", re: regexp.MustCompile(`\\directlua\b`)},
}

// CleanRelPath rejects absolute paths, null bytes, and parent directory escapes.
func CleanRelPath(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, '\x00') {
		return "", fmt.Errorf("invalid path %q", rel)
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return "", fmt.Errorf("absolute path %q not allowed", rel)
	}
	clean := path.Clean(norm)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("path traversal %q not allowed", rel)
	}
	return clean, nil
}

// ScanTeX checks LaTeX source content (ignoring % comment tails) for dangerous directives.
func ScanTeX(fileName string, content []byte) []string {
	var findings []string
	lines := strings.Split(string(content), "\n")
	for idx, line := range lines {
		stripped := stripComment(line)
		for _, rule := range dangerousDirectives {
			if rule.re.MatchString(stripped) {
				findings = append(findings, fmt.Sprintf("%s:%d: blocked directive %s", fileName, idx+1, rule.name))
			}
		}
	}
	return findings
}

func stripComment(line string) string {
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '%' {
			return line[:i]
		}
	}
	return line
}
