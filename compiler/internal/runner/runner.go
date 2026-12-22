package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cvtailor/compiler/internal/sanitize"
)

const (
	DefaultTimeout = 30 * time.Second
	MaxFiles       = 200
	MaxTotalBytes  = 50 * 1024 * 1024
)

type CompileFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}

type CompileRequest struct {
	Engine    string        `json:"engine"` // pdflatex | xelatex
	EntryFile string        `json:"entry_file"`
	Files     []CompileFile `json:"files"`
}

type Warning struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

type CompileResponse struct {
	Success   bool      `json:"success"`
	Engine    string    `json:"engine"`
	PDF       []byte    `json:"pdf,omitempty"`
	Log       string    `json:"log"`
	PageCount int       `json:"page_count"`
	Warnings  []Warning `json:"warnings"`
	Error     string    `json:"error,omitempty"`
}

var (
	reOverfullHbox  = regexp.MustCompile(`Overfull \\hbox \(([^)]+)\)`)
	reOverfullVbox  = regexp.MustCompile(`Overfull \\vbox \(([^)]+)\)`)
	reMissingChar   = regexp.MustCompile(`Missing character: .*`)
	reUndefinedCtrl = regexp.MustCompile(`Undefined control sequence\.?`)
	reFileNotFound  = regexp.MustCompile(`(?:LaTeX Warning: File|! LaTeX Error: File) ` + "`" + `([^']+)' not found`)
	rePagesPDFInfo  = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)
	reLogLineNum    = regexp.MustCompile(`lines?\s+(\d+)`)
)

// Compile writes files to an ephemeral directory, scans for unsafe directives, and runs TeX safely.
func Compile(ctx context.Context, baseDir string, req CompileRequest) CompileResponse {
	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine != "pdflatex" && engine != "xelatex" {
		return CompileResponse{Success: false, Error: "unsupported engine: must be pdflatex or xelatex"}
	}
	entry, err := sanitize.CleanRelPath(req.EntryFile)
	if err != nil {
		return CompileResponse{Success: false, Engine: engine, Error: fmt.Sprintf("invalid entry_file: %v", err)}
	}
	if len(req.Files) == 0 || len(req.Files) > MaxFiles {
		return CompileResponse{Success: false, Engine: engine, Error: "invalid file count"}
	}

	var total int64
	var blocked []string
	for _, f := range req.Files {
		clean, err := sanitize.CleanRelPath(f.Path)
		if err != nil {
			return CompileResponse{Success: false, Engine: engine, Error: fmt.Sprintf("invalid file path: %v", err)}
		}
		total += int64(len(f.Content))
		if total > MaxTotalBytes {
			return CompileResponse{Success: false, Engine: engine, Error: "project exceeds maximum size"}
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext == ".tex" || ext == ".sty" || ext == ".cls" {
			blocked = append(blocked, sanitize.ScanTeX(clean, f.Content)...)
		}
	}
	if len(blocked) > 0 {
		return CompileResponse{
			Success: false,
			Engine:  engine,
			Error:   "security scan blocked unsafe LaTeX directives: " + strings.Join(blocked, "; "),
		}
	}

	workDir, err := os.MkdirTemp(baseDir, "cvbuild-*")
	if err != nil {
		return CompileResponse{Success: false, Engine: engine, Error: "failed to allocate build workspace"}
	}
	defer os.RemoveAll(workDir)

	for _, f := range req.Files {
		clean, _ := sanitize.CleanRelPath(f.Path)
		full := filepath.Join(workDir, filepath.FromSlash(clean))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			return CompileResponse{Success: false, Engine: engine, Error: "failed to create workspace directory"}
		}
		if err := os.WriteFile(full, f.Content, 0o600); err != nil {
			return CompileResponse{Success: false, Engine: engine, Error: "failed to write source file"}
		}
	}

	entryAbs := filepath.Join(workDir, filepath.FromSlash(entry))
	if _, err := os.Stat(entryAbs); err != nil {
		return CompileResponse{Success: false, Engine: engine, Error: fmt.Sprintf("entry file %q not found", entry)}
	}

	if _, err := exec.LookPath(engine); err != nil {
		return CompileResponse{Success: false, Engine: engine, Error: fmt.Sprintf("%s binary not installed in compiler environment", engine)}
	}

	runCtx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()

	var combinedLog bytes.Buffer
	args := []string{
		"-no-shell-escape",
		"-interaction=nonstopmode",
		"-halt-on-error",
		"-file-line-error",
		"-output-directory=" + workDir,
		filepath.FromSlash(entry),
	}

	// Run up to 2 passes so cross-references/page counts settle cleanly.
	var lastErr error
	for pass := 1; pass <= 2; pass++ {
		cmd := exec.CommandContext(runCtx, engine, args...)
		cmd.Dir = workDir
		cmd.Env = []string{
			"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
			"HOME=" + workDir,
			"TEXMFVAR=" + filepath.Join(workDir, ".texmf-var"),
			"openin_any=p",
			"openout_any=p",
			"shell_escape=f",
		}
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		lastErr = cmd.Run()
		fmt.Fprintf(&combinedLog, "=== Pass %d (%s) ===\n%s\n", pass, engine, out.String())
		if lastErr != nil {
			break
		}
		// Only run second pass if rerun hint or references exist.
		if pass == 1 && !strings.Contains(out.String(), "Rerun") {
			break
		}
	}

	baseName := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	logPath := filepath.Join(workDir, baseName+".log")
	if logBytes, err := os.ReadFile(logPath); err == nil {
		combinedLog.WriteString("\n=== TeX Log ===\n")
		combinedLog.Write(logBytes)
	}
	logStr := combinedLog.String()
	warnings := ParseWarnings(logStr)

	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return CompileResponse{Success: false, Engine: engine, Log: logStr, Warnings: warnings, Error: "compilation timed out"}
	}

	pdfPath := filepath.Join(workDir, baseName+".pdf")
	pdfBytes, err := os.ReadFile(pdfPath)
	if lastErr != nil || err != nil || len(pdfBytes) == 0 {
		msg := "compilation failed"
		if lastErr != nil {
			msg = fmt.Sprintf("compilation failed: %v", lastErr)
		}
		return CompileResponse{Success: false, Engine: engine, Log: logStr, Warnings: warnings, Error: msg}
	}

	pages := detectPageCount(runCtx, pdfPath, pdfBytes)
	return CompileResponse{
		Success:   true,
		Engine:    engine,
		PDF:       pdfBytes,
		Log:       logStr,
		PageCount: pages,
		Warnings:  warnings,
	}
}

// ParseWarnings extracts actionable layout and compile warnings from TeX logs.
func ParseWarnings(logText string) []Warning {
	var warnings []Warning
	seen := map[string]bool{}
	add := func(w Warning) {
		key := fmt.Sprintf("%s:%d:%s", w.Type, w.Line, w.Message)
		if seen[key] {
			return
		}
		seen[key] = true
		warnings = append(warnings, w)
	}

	for _, line := range strings.Split(logText, "\n") {
		if m := reOverfullHbox.FindStringSubmatch(line); m != nil {
			add(Warning{Type: "overfull_hbox", Message: line, Line: extractLineNum(line)})
		} else if m := reOverfullVbox.FindStringSubmatch(line); m != nil {
			add(Warning{Type: "overfull_vbox", Message: line, Line: extractLineNum(line)})
		} else if reMissingChar.MatchString(line) {
			add(Warning{Type: "missing_character", Message: strings.TrimSpace(line)})
		} else if reUndefinedCtrl.MatchString(line) {
			add(Warning{Type: "undefined_control_sequence", Message: strings.TrimSpace(line)})
		} else if m := reFileNotFound.FindStringSubmatch(line); m != nil {
			add(Warning{Type: "missing_asset", Message: fmt.Sprintf("missing file: %s", m[1])})
		}
	}
	return warnings
}

func extractLineNum(s string) int {
	if m := reLogLineNum.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return 0
}

func detectPageCount(ctx context.Context, pdfPath string, pdfBytes []byte) int {
	if _, err := exec.LookPath("pdfinfo"); err == nil {
		if out, err := exec.CommandContext(ctx, "pdfinfo", pdfPath).Output(); err == nil {
			if m := rePagesPDFInfo.FindSubmatch(out); m != nil {
				if n, err := strconv.Atoi(string(m[1])); err == nil && n > 0 {
					return n
				}
			}
		}
	}
	// Fallback heuristic: count "/Type /Page" (excluding "/Pages").
	re := regexp.MustCompile(`/Type\s*/Page\b`)
	matches := re.FindAll(pdfBytes, -1)
	if len(matches) > 0 {
		return len(matches)
	}
	return 1
}
