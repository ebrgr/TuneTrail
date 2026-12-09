package importer

import (
	"os"
	"path/filepath"
	"testing"
)

// TestFileSizeUnchanged covers the guard between the validation and import passes (ISSUE-298).
func TestFileSizeUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := fileSizeUnchanged(file, 2); err != nil {
		t.Fatalf("same size refused: %v", err)
	}
	if err := os.WriteFile(path, []byte("[1]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fileSizeUnchanged(file, 2); err == nil {
		t.Fatal("a file that changed size was accepted")
	}
}
