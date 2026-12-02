package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for name, content := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTarGz(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
}

func TestIsArchive(t *testing.T) {
	cases := map[string]bool{
		"a.zip":        true,
		"A.ZIP":        true,
		"a.tar.gz":     true,
		"a.tgz":        true,
		"a.TGZ":        true,
		"a.txt":        false,
		"a.tar":        false,
		"a.gz":         false,
		"noextension":  false,
		"dir/a.zip":    true,
		"a.zip.bak":    false,
	}
	for name, want := range cases {
		if got := IsArchive(name); got != want {
			t.Errorf("IsArchive(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestExtractZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "sample.zip")
	writeZip(t, zipPath, map[string]string{
		"readme.txt":      "hello",
		"sub/nested.txt":  "nested content",
		"sub/deep/x.txt":  "deep",
	})

	out, err := Extract(zipPath, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	defer Cleanup(out)

	checkFile(t, filepath.Join(out, "readme.txt"), "hello")
	checkFile(t, filepath.Join(out, "sub", "nested.txt"), "nested content")
	checkFile(t, filepath.Join(out, "sub", "deep", "x.txt"), "deep")
}

func TestExtractTarGz(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tar.gz")
	writeTarGz(t, path, map[string]string{
		"a.txt":     "A",
		"b/c.txt":   "C",
	})

	out, err := Extract(path, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	defer Cleanup(out)

	checkFile(t, filepath.Join(out, "a.txt"), "A")
	checkFile(t, filepath.Join(out, "b", "c.txt"), "C")
}

func TestExtractTgzExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.tgz")
	writeTarGz(t, path, map[string]string{"a.txt": "A"})

	out, err := Extract(path, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	defer Cleanup(out)
	checkFile(t, filepath.Join(out, "a.txt"), "A")
}

func TestExtractNotArchive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(path, 0); err != ErrNotArchive {
		t.Errorf("Extract on non-archive: got %v, want ErrNotArchive", err)
	}
}

func TestExtractZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	fw, err := w.Create("../../escaped.txt")
	if err != nil {
		t.Fatal(err)
	}
	fw.Write([]byte("evil"))
	w.Close()
	f.Close()

	out, err := Extract(zipPath, 0)
	if err == nil {
		Cleanup(out)
		t.Fatal("expected an error for a zip-slip entry, got nil")
	}
}

func TestExtractSizeLimit(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "big.zip")
	big := bytes.Repeat([]byte("x"), 1000)
	writeZip(t, zipPath, map[string]string{"big.bin": string(big)})

	out, err := Extract(zipPath, 10) // way under the file's size
	if err == nil {
		Cleanup(out)
		t.Fatal("expected a size-limit error, got nil")
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}

// TestExtractAllowsDoubleDotInFilename is the regression for safeJoin
// over-rejecting: a real file whose name just happens to contain two
// dots in a row, not a ".." path component, must extract normally.
func TestExtractAllowsDoubleDotInFilename(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "sample.zip")
	writeZip(t, zipPath, map[string]string{
		"foo..bar.txt":     "legal name, not a path escape",
		"sub/a..b/c..d.txt": "nested, same deal",
	})

	out, err := Extract(zipPath, 0)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	defer Cleanup(out)

	checkFile(t, filepath.Join(out, "foo..bar.txt"), "legal name, not a path escape")
	checkFile(t, filepath.Join(out, "sub", "a..b", "c..d.txt"), "nested, same deal")
}
