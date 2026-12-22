package ingestion

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// NormalizedJob is the canonical job description representation across all input sources.
type NormalizedJob struct {
	CompanyName            string   `json:"company_name"`
	JobTitle               string   `json:"job_title"`
	Location               string   `json:"location"`
	EmploymentType         string   `json:"employment_type"`
	Responsibilities       []string `json:"responsibilities"`
	RequiredSkills         []string `json:"required_skills"`
	PreferredTechnologies  []string `json:"preferred_technologies"`
	Qualifications         []string `json:"qualifications"`
	ExperienceRequirements []string `json:"experience_requirements"`
	SoftSkills             []string `json:"soft_skills"`
	OtherConditions        []string `json:"other_conditions"`
}

// ValidatePublicURL blocks non-HTTP(S) schemes and private/loopback/link-local targets (SSRF guard).
func ValidatePublicURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http and https URLs are allowed")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("URL host is required")
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".local") {
		return nil, errors.New("private or loopback host is blocked")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateIP(ip) {
			return nil, errors.New("private or loopback IP address is blocked")
		}
		return u, nil
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, fmt.Errorf("resolve host %q: %w", host, err)
	}
	for _, ip := range ips {
		if isPrivateIP(ip) {
			return nil, fmt.Errorf("host %q resolves to blocked private IP", host)
		}
	}
	return u, nil
}

func isPrivateIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(?:script|style|noscript|svg)[^>]*>.*?</(?:script|style|noscript|svg)>`)
	reTags        = regexp.MustCompile(`(?s)<[^>]+>`)
	reWhitespace  = regexp.MustCompile(`[ \t]+`)
	reMultiNL     = regexp.MustCompile(`\n{3,}`)
)

// FetchURLText safely fetches a public job page and extracts visible text.
// Returns a clear error when blocked, empty, or JS-gated so callers fall back honestly.
func FetchURLText(ctx context.Context, rawURL string) (string, error) {
	u, err := ValidatePublicURL(rawURL)
	if err != nil {
		return "", err
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := ValidatePublicURL(req.URL.String())
			return err
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; CVTailorBot/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("could not fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("page blocked automated access (HTTP %d); please paste the job description or upload a PDF/DOCX/screenshot", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("URL returned HTTP %d; please paste the job description instead", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", fmt.Errorf("failed reading response body: %w", err)
	}

	text := extractVisibleHTMLText(string(body))
	lower := strings.ToLower(text)
	if strings.Contains(lower, "captcha") || strings.Contains(lower, "verify you are human") || strings.Contains(lower, "enable javascript") {
		if len(text) < 600 {
			return "", errors.New("page appears gated by anti-bot verification or requires JavaScript; please paste the job description or upload a screenshot/PDF")
		}
	}
	if len(strings.TrimSpace(text)) < 150 {
		return "", errors.New("page did not contain enough readable job text (likely client-rendered SPA or login wall); please paste the job description or upload a PDF/DOCX/screenshot")
	}
	return text, nil
}

func extractVisibleHTMLText(rawHTML string) string {
	s := reScriptStyle.ReplaceAllString(rawHTML, " ")
	s = strings.NewReplacer("</p>", "\n", "</div>", "\n", "</li>", "\n", "<br>", "\n", "<br/>", "\n", "<br />", "\n", "</h1>", "\n", "</h2>", "\n", "</h3>", "\n").Replace(s)
	s = reTags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = reWhitespace.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	var cleaned []string
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			cleaned = append(cleaned, ln)
		}
	}
	return strings.TrimSpace(reMultiNL.ReplaceAllString(strings.Join(cleaned, "\n"), "\n\n"))
}

// ExtractPDFText extracts plain text from an uploaded PDF using pure Go.
func ExtractPDFText(data []byte) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("parse PDF: %w", err)
	}
	plain, err := reader.GetPlainText()
	if err != nil {
		return "", fmt.Errorf("extract PDF text: %w", err)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(plain); err != nil {
		return "", err
	}
	text := strings.TrimSpace(buf.String())
	if text == "" {
		return "", errors.New("PDF contains no selectable text (it may be scanned); try uploading it as an image/screenshot for OCR")
	}
	return text, nil
}

// ExtractDOCXText extracts plain text paragraphs from word/document.xml inside a DOCX archive.
func ExtractDOCXText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("invalid DOCX archive: %w", err)
	}
	var docFile *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docFile = f
			break
		}
	}
	if docFile == nil {
		return "", errors.New("DOCX missing word/document.xml")
	}
	rc, err := docFile.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()

	xmlBytes, err := io.ReadAll(io.LimitReader(rc, 20*1024*1024))
	if err != nil {
		return "", err
	}
	dec := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var out strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("parse DOCX XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				inText = true
			} else if t.Name.Local == "tab" {
				out.WriteByte('\t')
			} else if t.Name.Local == "br" {
				out.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			} else if t.Name.Local == "p" || t.Name.Local == "tr" {
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				out.Write(t)
			}
		}
	}
	text := strings.TrimSpace(reMultiNL.ReplaceAllString(out.String(), "\n\n"))
	if text == "" {
		return "", errors.New("DOCX document contained no readable text")
	}
	return text, nil
}
