package ingestion

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestValidatePublicURLBlocksSSRF(t *testing.T) {
	blocked := []string{
		"http://localhost:8080/secret",
		"http://127.0.0.1/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.5/",
		"file:///etc/passwd",
		"ftp://example.com/file",
	}
	for _, u := range blocked {
		if _, err := ValidatePublicURL(u); err == nil {
			t.Fatalf("expected URL %q to be blocked", u)
		}
	}
}

func TestExtractDOCXText(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>Senior Backend Engineer</w:t></w:r></w:p>
    <w:p><w:r><w:t>Go, PostgreSQL, Docker</w:t></w:r></w:p>
  </w:body>
</w:document>`))
	_ = zw.Close()

	txt, err := ExtractDOCXText(buf.Bytes())
	if err != nil {
		t.Fatalf("ExtractDOCXText: %v", err)
	}
	if !strings.Contains(txt, "Senior Backend Engineer") || !strings.Contains(txt, "Go, PostgreSQL, Docker") {
		t.Fatalf("unexpected docx text: %q", txt)
	}
}
