package browsercore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte("payload"), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestCheckUploadPathAllowed(t *testing.T) {
	root := t.TempDir()
	abs := filepath.Join(root, "artifact.bin")
	writeTempFile(t, abs)

	got, err := CheckUploadPath(abs, []string{root})
	if err != nil {
		t.Fatalf("根内绝对路径被拒: %v", err)
	}
	if filepath.Clean(got) != filepath.Clean(abs) {
		t.Fatalf("归一化路径 = %q want %q", got, abs)
	}

	// 相对路径基于第一个允许根解析，不依赖进程 cwd。
	got, err = CheckUploadPath(filepath.Join("sub", "a.bin"), []string{root})
	if err != nil {
		t.Fatalf("根内相对路径被拒: %v", err)
	}
	if want := filepath.Join(root, "sub", "a.bin"); filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("相对路径归一化 = %q want %q", got, want)
	}
}

func TestCheckUploadPathDenied(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	writeTempFile(t, secret)

	cases := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"absolute outside root", secret},
		{"parent traversal", filepath.Join("..", "escape.txt")},
		{"cleaned escape", filepath.Join(root, "..", "escape.txt")},
		{"nul", "evil\x00.txt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, err := CheckUploadPath(c.path, []string{root}); err == nil {
				t.Fatalf("越界路径 %q 未被拒，返回 %q", c.path, got)
			}
		})
	}
}

func TestResolveUploadPath(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "doc.pdf")
	writeTempFile(t, inside)

	resolved, err := ResolveUploadPath(inside, []string{root})
	if err != nil {
		t.Fatalf("根内文件解析失败: %v", err)
	}
	if resolved == "" {
		t.Fatal("解析结果为空")
	}

	if _, err := ResolveUploadPath(filepath.Join(root, "missing.pdf"), []string{root}); err == nil {
		t.Fatal("不存在的文件必须拒绝")
	}
}

// TestResolveUploadPathSymlinkEscape 根内 symlink 指向根外必须拒绝。
// Windows 默认策略下普通用户无 symlink 权限，此时跳过（平台能力，不是逻辑跳过）。
func TestResolveUploadPathSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	writeTempFile(t, target)

	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink 不可用: %v", err)
	}
	if _, err := ResolveUploadPath(link, []string{root}); err == nil {
		t.Fatal("符号链接逃逸未被拒")
	}
}

func TestValidateOpsUploadPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv(UploadRootsEnv, root)

	inside := filepath.Join(root, "report.pdf")
	writeTempFile(t, inside)
	target := "css=input[type=file]"

	if err := ValidateOps([]Op{{Op: OpUpload, Target: target, Path: inside}}, 20); err != nil {
		t.Fatalf("根内 upload 被拒: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "id_rsa")
	writeTempFile(t, outside)
	denied := []string{
		outside,
		filepath.Join("..", "..", ".ssh", "id_rsa"),
		filepath.Join(root, "..", "outside.pdf"),
	}
	for _, p := range denied {
		err := ValidateOps([]Op{{Op: OpUpload, Target: target, Path: p}}, 20)
		if err == nil {
			t.Fatalf("越界 upload path %q 未被拒", p)
		}
		if !strings.Contains(err.Error(), "upload") {
			t.Fatalf("错误信息应带 upload 语境: %v", err)
		}
	}
}

func TestCompileOpsScriptUploadConfirmShowsResolvedPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv(UploadRootsEnv, root)

	file := filepath.Join(root, "contract.pdf")
	writeTempFile(t, file)
	resolved, err := ResolveUploadPath(file, []string{root})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}

	ops := []Op{{Op: OpUpload, Target: "css=#file", Path: file, Label: "继续"}}
	script := CompileOpsScript(ops, DefaultObserveSpec(), 1)

	wantUploads, _ := json.Marshal([]string{resolved})
	if !strings.Contains(script, "__UPLOAD_PATHS__ = "+string(wantUploads)) {
		t.Fatalf("编译产物未使用解析后的路径:\n%s", script)
	}
	wantTexts, _ := json.Marshal([]string{"上传本地文件：" + resolved + " → css=#file"})
	if !strings.Contains(script, "__CONFIRM_TEXTS__ = "+string(wantTexts)) {
		t.Fatalf("确认文案未包含解析后的路径:\n%s", script)
	}
	if !strings.Contains(script, "__CONFIRM_TEXTS__[i] || op.label") {
		t.Fatal("确认文案必须优先于调用方 label")
	}
	if ops[0].Path != file {
		t.Fatalf("编译不应改写调用方 ops: %q", ops[0].Path)
	}
}

func TestCompileOpsScriptUploadOutsideRootRejected(t *testing.T) {
	root := t.TempDir()
	t.Setenv(UploadRootsEnv, root)

	outside := filepath.Join(t.TempDir(), "secret.txt")
	writeTempFile(t, outside)

	script := CompileOpsScript([]Op{{Op: OpUpload, Target: "css=#file", Path: outside}}, DefaultObserveSpec(), 1)
	wantUploads, _ := json.Marshal([]string{""})
	if !strings.Contains(script, "__UPLOAD_PATHS__ = "+string(wantUploads)) {
		t.Fatalf("越界路径应编译为空: %s", script)
	}
	if !strings.Contains(script, `throw new Error("upload path 不在允许的上传目录内")`) {
		t.Fatal("缺少执行前 fail-close 守卫")
	}
}
