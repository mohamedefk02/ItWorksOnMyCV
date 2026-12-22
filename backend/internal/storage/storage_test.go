package storage

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

func TestCleanRelPath(t *testing.T) {
	valid := []string{"main.tex", "sections/experience.tex", "assets/img.png"}
	for _, p := range valid {
		if _, err := CleanRelPath(p); err != nil {
			t.Fatalf("expected valid path %q, got error: %v", p, err)
		}
	}

	invalid := []string{"", ".", "..", "../secret", "a/../../secret", "/etc/passwd", `C:\Windows\win.ini`, "a\x00b"}
	for _, p := range invalid {
		if _, err := CleanRelPath(p); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("expected ErrInvalidPath for %q, got: %v", p, err)
		}
	}
}

func TestLocalStorePutGetZipClone(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	// Build a valid zip.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create("main.tex")
	_, _ = w1.Write([]byte(`\documentclass{article}`))
	w2, _ := zw.Create("sections/exp.tex")
	_, _ = w2.Write([]byte(`\section{Experience}`))
	_ = zw.Close()

	files, err := store.ExtractZip("master/v1/source", buf.Bytes())
	if err != nil {
		t.Fatalf("ExtractZip: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %v", files)
	}

	if err := store.CloneDir("master/v1/source", "apps/a1/project"); err != nil {
		t.Fatalf("CloneDir: %v", err)
	}
	data, err := store.Get("apps/a1/project/sections/exp.tex")
	if err != nil || string(data) != `\section{Experience}` {
		t.Fatalf("unexpected cloned data: %q err=%v", string(data), err)
	}

	outZip, err := store.ZipDir("apps/a1/project")
	if err != nil || len(outZip) == 0 {
		t.Fatalf("ZipDir failed: len=%d err=%v", len(outZip), err)
	}
}

func TestLocalStoreRejectsZipSlip(t *testing.T) {
	store, err := NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil.txt")
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()

	if _, err := store.ExtractZip("master/v1/source", buf.Bytes()); !errors.Is(err, ErrUnsafeZip) {
		t.Fatalf("expected ErrUnsafeZip, got: %v", err)
	}
}
