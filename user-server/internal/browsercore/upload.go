package browsercore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UploadRootsEnv 显式覆盖 upload 允许根目录（filepath.SplitList 分隔）。
// 未设置时默认 = 进程工作区（cwd）+ 系统临时目录。
const UploadRootsEnv = "HIVEMTK_UPLOAD_ROOTS"

// UploadRoots 返回 upload 动作允许读取的本地根目录。
//
// 缺省只放行「工作区 + 临时目录」：upload 的语义是受控产物搬运，不是任意本地
// 文件读取；把 LLM/页面注入可选的 path 收敛到这两个根内，才能压住本机文件外带面。
// 多腿（服务端预检 / runner 执行）通过同一环境变量配置同一组根。
func UploadRoots() []string {
	if raw := strings.TrimSpace(os.Getenv(UploadRootsEnv)); raw != "" {
		var roots []string
		for _, p := range filepath.SplitList(raw) {
			if p = strings.TrimSpace(p); p != "" {
				roots = append(roots, p)
			}
		}
		if len(roots) > 0 {
			return roots
		}
	}
	roots := make([]string, 0, 2)
	if wd, err := os.Getwd(); err == nil && wd != "" {
		roots = append(roots, wd)
	}
	if tmp := strings.TrimSpace(os.TempDir()); tmp != "" {
		roots = append(roots, tmp)
	}
	return roots
}

// CheckUploadPath 校验 upload 路径并返回归一化绝对路径（不要求文件存在）。
//
// 规则：
//   - 空路径 / NUL 拒绝；
//   - 相对路径基于第一个允许根解析（避免依赖两侧进程 cwd 的隐式差异）；
//   - Clean 后必须落在某个允许根之内；`..`、绝对路径越界、跨盘符一律拒绝。
//
// 服务端预检用本函数（文件在 runner 本机，服务端无法判存在性）；执行前用
// ResolveUploadPath 追加符号链接与存在性校验。
func CheckUploadPath(raw string, roots []string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: upload 缺少 path", ErrPolicyViolation)
	}
	if strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("%w: upload path 含非法字符", ErrPolicyViolation)
	}
	if len(roots) == 0 {
		roots = UploadRoots()
	}
	path := raw
	if !filepath.IsAbs(path) {
		base, err := filepath.Abs(roots[0])
		if err != nil {
			return "", fmt.Errorf("%w: upload 根目录不可解析: %v", ErrPolicyViolation, err)
		}
		path = filepath.Join(base, raw)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("%w: upload path 不可解析: %v", ErrPolicyViolation, err)
	}
	for _, root := range roots {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if withinRoot(rootAbs, abs) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("%w: upload path %q 不在允许的上传目录内（%s=%v）",
		ErrPolicyViolation, raw, UploadRootsEnv, roots)
}

// ResolveUploadPath 在 CheckUploadPath 之上解析符号链接并要求文件存在，返回
// 最终真实路径。执行前（runner 编译脚本时）用本函数，防「根内 symlink 指向根外」。
func ResolveUploadPath(raw string, roots []string) (string, error) {
	if len(roots) == 0 {
		roots = UploadRoots()
	}
	abs, err := CheckUploadPath(raw, roots)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w: upload 文件不可访问（%s）: %v", ErrPolicyViolation, abs, err)
	}
	for _, root := range roots {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rootResolved, err := filepath.EvalSymlinks(rootAbs)
		if err != nil {
			// 根本身不可解析时退回字面路径比较；文件侧已确认存在。
			rootResolved = rootAbs
		}
		if withinRoot(rootResolved, resolved) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("%w: upload path %q 经符号链接逃逸允许目录（%s=%v）",
		ErrPolicyViolation, raw, UploadRootsEnv, roots)
}

// withinRoot 判断 path 是否严格位于 root 之下（root 本身不算文件）。
func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
