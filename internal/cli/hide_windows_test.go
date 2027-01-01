//go:build windows

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestHideCosDirSetsHiddenAttribute(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".cos")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := hideCosDir(dir); err != nil {
		t.Fatalf("hideCosDir failed: %v", err)
	}
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		t.Fatal(err)
	}
	if attrs&syscall.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Fatalf("expected FILE_ATTRIBUTE_HIDDEN to be set, got attrs=%#x", attrs)
	}
}
