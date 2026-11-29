package storage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-S005-02 回归：folder 参与路径拼接时也必须受 baseDir containment 约束。
func TestUploadReader_FolderTraversalRejected(t *testing.T) {
	base := t.TempDir()
	d := NewLocalDriver(filepath.Join(base, "uploads"), "/files")

	evils := []string{"../../outside", "..", "a/../../outside"}
	for _, folder := range evils {
		if _, _, err := d.UploadReader(context.Background(), strings.NewReader("x"), 1, folder, "evil.txt"); err == nil {
			t.Fatalf("UploadReader(folder=%q) succeeded, want rejection", folder)
		}
	}

	// 任何尝试都不能在存储根之外落盘。
	if _, err := os.Stat(filepath.Join(base, "outside")); err == nil {
		t.Fatal("upload wrote outside baseDir")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(base), "outside")); err == nil {
		t.Fatal("upload wrote outside the temp base")
	}
}
