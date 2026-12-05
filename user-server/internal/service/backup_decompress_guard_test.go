package service

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"hivemtk-user/internal/storage"
)

func writeZip(t *testing.T, names ...string) string {
	t.Helper()
	zp := filepath.Join(t.TempDir(), "probe.zip")
	fh, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(fh)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if len(n) > 0 && n[len(n)-1] != '/' {
			if _, err := w.Write([]byte("payload")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	return zp
}

func TestRestoreService_DecompressBackup_PathTraversalGuard(t *testing.T) {
	svc := &RestoreService{}
	ctx := context.Background()

	for _, evil := range []string{"../escape.txt", "/abs/escape.txt", "sub/../../escape.txt", "./../escape.txt"} {
		t.Chdir(t.TempDir())
		zp := writeZip(t, evil)
		if err := svc.decompressBackup(ctx, zp, t.TempDir()); err == nil {
			t.Errorf("条目 %q 应被拒绝但通过了守卫", evil)
		}
		if _, err := os.Stat(filepath.Join("..", "escape.txt")); err == nil {
			t.Errorf("条目 %q 逃逸写盘成功 ⇒ 守卫失守", evil)
		}
	}
}

func TestRestoreService_DecompressBackup_LegitNamesAndPerms(t *testing.T) {
	svc := &RestoreService{}
	ctx := context.Background()
	t.Chdir(t.TempDir())

	zp := writeZip(t, "data.json", "b..c.txt", "d/", "d/nested.txt")
	taskDir := filepath.Join(t.TempDir(), "restore_task_legit")
	if err := svc.decompressBackup(ctx, zp, taskDir); err != nil {
		t.Fatalf("合法 zip 解压失败: %v", err)
	}

	_, restoreTmp := storage.BackupSource()
	_ = restoreTmp

	for _, rel := range []string{"data.json", "b..c.txt", "d/nested.txt"} {
		p := filepath.Join(taskDir, rel)
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("应解出 %s: %v", p, err)
		}
		if runtime.GOOS != "windows" {
			if mode := st.Mode().Perm(); mode != 0o600 {
				t.Errorf("%s 权限 = %o, want 600", p, mode)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(taskDir, "d")); err != nil {
		t.Errorf("目录条目未解到任务工作目录下: %v", err)
	}
	if _, err := os.Stat("d"); !os.IsNotExist(err) {
		t.Error("目录条目泄漏到暂存根之外")
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(taskDir); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("任务工作目录权限过宽: %v %o", err, st.Mode().Perm())
		}
	}
}
