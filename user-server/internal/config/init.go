package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"hivemtk-user/internal/pkg/utils/logger"
)

// localConfigDirName 是 <二进制目录>/.env 目录名。
//
// 注意：它是**目录**，用于存放 admin.json 等本地 UI 配置（见 GetAdminConfig），
// 与部署注入环境变量用的 dotenv **文件** `.env` 同名不同物。两者都不应被当成
// 对方：把 `.env` 文件放在二进制目录时，GetEnvDir 会检测到并告警，而不是静默
// 把它当目录用。
const localConfigDirName = ".env"

func GetRootDir() string {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}
	dir := filepath.Dir(executable)
	if _, err := os.Stat(filepath.Dir(dir)); os.IsNotExist(err) {
		err = os.MkdirAll(filepath.Dir(dir), 0755)
		if err != nil {
			panic(err)
		}
	}
	return dir
}

// GetEnvDir 返回本地 UI 配置目录 <二进制目录>/.env/（不是 dotenv 文件）。
//
// 目录形态是历史约定：调用方按 filepath.Join(GetEnvDir(), "admin.json") 读取
// 本地行为配置；环境变量仍由 shell / 容器编排注入，不经过本目录。若该路径已
// 被同名普通文件占住（部署方把 `.env` 文件放在二进制目录），这里打一条 Warn：
// 否则后续按目录读写的失败会表现为“配置没生效”而无任何线索。
func GetEnvDir() string {
	envDir := filepath.Join(GetRootDir(), localConfigDirName)
	parent := filepath.Dir(envDir)
	if _, err := os.Stat(parent); os.IsNotExist(err) {
		if err := os.MkdirAll(parent, 0755); err != nil {
			panic(err)
		}
	}
	if fi, err := os.Stat(envDir); err == nil && !fi.IsDir() {
		logger.Warnf("[config] %s 已存在但不是目录：本函数约定该路径存放 admin.json 等本地 UI 配置；"+
			"dotenv 文件 `.env` 与环境变量注入是另一条链路，二者不要互相替代", envDir)
		return envDir
	}
	if _, err := os.Stat(envDir); os.IsNotExist(err) {
		if err := os.MkdirAll(envDir, 0755); err != nil {
			panic(err)
		}
	}
	return envDir
}

// devEnvFallbackWarnOnce 让「未声明环境、仅凭 GIN_MODE=debug 推断开发姿态」
// 的告警每进程只打一次（IsDevelopmentEnv 会被验签/密钥等多条路径反复调用）。
var devEnvFallbackWarnOnce sync.Once

// IsDevelopmentEnv 判定当前进程是否运行在非生产环境。
//
// 取值优先级（自高到低）：
//  1. APP_ENV（既有部署契约，保留最高优先级）
//  2. HIVEMTK_ENV（本项目命名空间下的显式开关）
//  3. 两者都未声明时，GIN_MODE=debug 作为**历史兼容**回落（打一次 Warn）
//
// **不再读取通用的 MODE**：MODE 是无命名空间的常见变量，宿主/工具链常把它
// 设成 test/debug 之类；此前它能把生产姿态静默降级为开发姿态，从而绕过
// MASTER_KEY fail-fast 与 insecure webhook 开关的环境护栏。需要开发姿态请
// 显式设置 APP_ENV=development 或 HIVEMTK_ENV=development。
//
// 供 secrets（MASTER_KEY fail-fast）等安全开关复用，避免各处重复实现判定逻辑。
func IsDevelopmentEnv() bool {
	env := ""
	for _, key := range []string{"APP_ENV", "HIVEMTK_ENV"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(key))); v != "" {
			env = v
			break
		}
	}
	switch env {
	case "dev", "development", "debug", "test", "testing", "local":
		return true
	case "":
		if strings.EqualFold(strings.TrimSpace(os.Getenv("GIN_MODE")), "debug") {
			devEnvFallbackWarnOnce.Do(func() {
				logger.Warnf("[config] 未设置 APP_ENV/HIVEMTK_ENV，按 GIN_MODE=debug 推断为非生产环境；" +
					"生产部署请显式设置 APP_ENV=production（GIN_MODE 不是环境声明）")
			})
			return true
		}
		return false
	default:
		return false
	}
}
