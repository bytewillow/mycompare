// Package archive extracts .zip and .tar.gz/.tgz files into a temporary
// directory so folder comparison can walk their contents like an ordinary
// subtree. Extraction is read-only: MyCompare never writes back into an
// archive.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrNotArchive is returned by Extract when path's extension is not one
// recognized by IsArchive.
var ErrNotArchive = errors.New("archive: not a recognized archive file")

// IsArchive reports whether name (a file name or path) has an extension
// Extract knows how to open.
func IsArchive(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return true
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return true
	}
	return false
}

// Extract unpacks the archive at path into a new temporary directory and
// returns its path. The caller is responsible for removing it (Cleanup, or
// os.RemoveAll) once done. maxBytes limits the total uncompressed size
// Extract will write, guarding against zip/tar bombs; 0 means a 2 GiB
// default.
func Extract(path string, maxBytes int64) (dir string, err error) {
	if !IsArchive(path) {
		return "", ErrNotArchive
	}
	if maxBytes <= 0 {
		maxBytes = 2 << 30 // 2 GiB
	}

	dir, err = os.MkdirTemp("", "mycompare-archive-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()

	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		err = extractZip(path, dir, maxBytes)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		err = extractTarGz(path, dir, maxBytes)
	default:
		err = ErrNotArchive
	}
	if err != nil {
		return "", err
	}
	return dir, nil
}

// Cleanup removes a directory Extract returned. It is safe to call with an
// empty string (a no-op), and safe to call more than once.
func Cleanup(dir string) {
	if dir != "" {
		os.RemoveAll(dir)
	}
}

// safeJoin joins dir with name after rejecting a path that would escape
// it (an absolute path, or a ".." component that walks back out of dir
// — "zip slip"). It used to reject name by substring
// (strings.Contains(name, "..")), which caught a real ".." component
// but also any ordinary filename that merely contains two dots in a
// row, such as "foo..bar.txt" — a legal name on every platform this
// extracts on. The Rel check below is the one that actually detects an
// escape: it runs on the joined, lexically cleaned path, so a literal
// ".." substring inside one filename component never reaches it; only
// a real parent-directory step does.
func safeJoin(dir, name string) (string, error) {
	name = filepath.ToSlash(name)
	if filepath.IsAbs(name) {
		return "", errors.New("archive: unsafe entry path " + name)
	}
	cleaned := filepath.Join(dir, filepath.FromSlash(name))
	// The result must still be inside dir: filepath.Rel on the cleaned
	// path starts with ".." only when the entry actually walked out of
	// it, never from a ".." that was just part of a filename.
	rel, err := filepath.Rel(dir, cleaned)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("archive: unsafe entry path " + name)
	}
	return cleaned, nil
}

func extractZip(path, dir string, maxBytes int64) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()

	var written int64
	for _, f := range r.File {
		target, err := safeJoin(dir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		n, err := writeLimited(target, rc, f.Mode(), maxBytes-written)
		rc.Close()
		if err != nil {
			return err
		}
		written += n
		if written > maxBytes {
			return errors.New("archive: exceeds extraction size limit")
		}
	}
	return nil
}

func extractTarGz(path, dir string, maxBytes int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var written int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(dir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			n, err := writeLimited(target, tr, os.FileMode(hdr.Mode), maxBytes-written)
			if err != nil {
				return err
			}
			written += n
			if written > maxBytes {
				return errors.New("archive: exceeds extraction size limit")
			}
		default:
			// Symlinks, devices, etc. are skipped: a read-only browse of
			// the archive's regular files and directories is enough.
		}
	}
	return nil
}

// writeLimited copies from r to a new file at target, refusing to write
// more than limit bytes (reporting the error after writing exactly limit+1
// bytes' worth of attempt, so the caller's running total stays accurate).
func writeLimited(target string, r io.Reader, mode os.FileMode, limit int64) (int64, error) {
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm())
	if err != nil {
		return 0, err
	}
	defer out.Close()
	if limit < 0 {
		limit = 0
	}
	n, err := io.CopyN(out, r, limit+1)
	if err != nil && err != io.EOF {
		return n, err
	}
	return n, nil
}

// extractedMu serializes Extract calls that race on creating the same
// temp-dir pattern on platforms where MkdirTemp's randomness is weak. In
// practice os.MkdirTemp is already safe for concurrent use; this mutex only
// guards callers that want one archive opened at a time across goroutines.
var extractedMu sync.Mutex

// ExtractSerial is Extract, but holds a package-level lock for its
// duration. Folder comparison's worker pool uses this so two goroutines
// extracting archives at once don't both spike disk I/O; plain Extract is
// fine to call directly when that is not a concern.
func ExtractSerial(path string, maxBytes int64) (string, error) {
	extractedMu.Lock()
	defer extractedMu.Unlock()
	return Extract(path, maxBytes)
}
