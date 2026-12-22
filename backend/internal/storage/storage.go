package storage

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

var (
	ErrInvalidPath = errors.New("invalid storage path")
	ErrNotFound    = errors.New("file not found")
	ErrUnsafeZip   = errors.New("unsafe zip archive")
)

// Limits protect against zip bombs and excessive uploads.
const (
	MaxZipFiles      = 200
	MaxZipFileBytes  = 25 * 1024 * 1024  // 25 MiB per file
	MaxZipTotalBytes = 100 * 1024 * 1024 // 100 MiB total unpacked
)

// Store abstracts file persistence so local storage can later be swapped for S3/MinIO.
type Store interface {
	Put(relPath string, data []byte) error
	PutStream(relPath string, r io.Reader, maxBytes int64) (int64, error)
	Get(relPath string) ([]byte, error)
	Exists(relPath string) bool
	ListFiles(relDir string) ([]string, error)
	CloneDir(srcRelDir, dstRelDir string) error
	ExtractZip(relDir string, zipBytes []byte) ([]string, error)
	ZipDir(relDir string) ([]byte, error)
	DeleteDir(relDir string) error
	AbsPath(relPath string) (string, error)
}

// LocalStore stores files safely under a single rooted directory.
type LocalStore struct {
	root string
}

// NewLocalStore initializes and creates the root storage directory.
func NewLocalStore(root string) (*LocalStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage root must not be empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	return &LocalStore{root: abs}, nil
}

// CleanRelPath normalizes a slash-separated relative path and rejects traversal attempts.
func CleanRelPath(rel string) (string, error) {
	if rel == "" {
		return "", ErrInvalidPath
	}
	if strings.ContainsRune(rel, '\x00') {
		return "", ErrInvalidPath
	}
	normalized := strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(normalized, "/") || isWindowsAbs(normalized) {
		return "", ErrInvalidPath
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", ErrInvalidPath
	}
	return cleaned, nil
}

func isWindowsAbs(p string) bool {
	return len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':'
}

func (s *LocalStore) AbsPath(relPath string) (string, error) {
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(s.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(s.root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return full, nil
}

func (s *LocalStore) Put(relPath string, data []byte) error {
	abs, err := s.AbsPath(relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return err
	}
	return os.WriteFile(abs, data, 0o640)
}

func (s *LocalStore) PutStream(relPath string, r io.Reader, maxBytes int64) (int64, error) {
	abs, err := s.AbsPath(relPath)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	limited := io.LimitReader(r, maxBytes+1)
	n, err := io.Copy(f, limited)
	if err != nil {
		return n, err
	}
	if n > maxBytes {
		_ = os.Remove(abs)
		return n, fmt.Errorf("file exceeds max allowed size of %d bytes", maxBytes)
	}
	return n, nil
}

func (s *LocalStore) Get(relPath string) ([]byte, error) {
	abs, err := s.AbsPath(relPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

func (s *LocalStore) Exists(relPath string) bool {
	abs, err := s.AbsPath(relPath)
	if err != nil {
		return false
	}
	_, err = os.Stat(abs)
	return err == nil
}

func (s *LocalStore) ListFiles(relDir string) ([]string, error) {
	absDir, err := s.AbsPath(relDir)
	if err != nil {
		return nil, err
	}
	var files []string
	err = filepath.WalkDir(absDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrNotFound
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(absDir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func (s *LocalStore) CloneDir(srcRelDir, dstRelDir string) error {
	srcAbs, err := s.AbsPath(srcRelDir)
	if err != nil {
		return err
	}
	dstAbs, err := s.AbsPath(dstRelDir)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dstAbs); err != nil {
		return err
	}
	if err := os.MkdirAll(dstAbs, 0o750); err != nil {
		return err
	}
	return filepath.WalkDir(srcAbs, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink not allowed", ErrInvalidPath)
		}
		rel, err := filepath.Rel(srcAbs, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dstAbs, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o640)
	})
}

func (s *LocalStore) ExtractZip(relDir string, zipBytes []byte) ([]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsafeZip, err)
	}
	if len(zr.File) > MaxZipFiles {
		return nil, fmt.Errorf("%w: too many files (%d > %d)", ErrUnsafeZip, len(zr.File), MaxZipFiles)
	}

	var total int64
	var extracted []string
	for _, f := range zr.File {
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: symlink entry %q rejected", ErrUnsafeZip, f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, ".DS_Store") {
			continue
		}
		clean, err := CleanRelPath(name)
		if err != nil {
			return nil, fmt.Errorf("%w: unsafe entry path %q", ErrUnsafeZip, f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open zip entry %q: %w", clean, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, MaxZipFileBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("read zip entry %q: %w", clean, err)
		}
		if len(data) > MaxZipFileBytes {
			return nil, fmt.Errorf("%w: entry %q exceeds per-file limit", ErrUnsafeZip, clean)
		}
		total += int64(len(data))
		if total > MaxZipTotalBytes {
			return nil, fmt.Errorf("%w: archive exceeds total size limit", ErrUnsafeZip)
		}
		targetRel := path.Join(relDir, clean)
		if err := s.Put(targetRel, data); err != nil {
			return nil, err
		}
		extracted = append(extracted, clean)
	}
	sort.Strings(extracted)
	return extracted, nil
}

func (s *LocalStore) ZipDir(relDir string) ([]byte, error) {
	files, err := s.ListFiles(relDir)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		data, err := s.Get(path.Join(relDir, f))
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		w, err := zw.Create(f)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *LocalStore) DeleteDir(relDir string) error {
	abs, err := s.AbsPath(relDir)
	if err != nil {
		return err
	}
	return os.RemoveAll(abs)
}
