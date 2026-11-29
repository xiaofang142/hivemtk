package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/secrets"
)

// defaultSecretsDir 是约定俗成的密钥挂载点（K8s Secret / Vault Agent / Docker secrets）。
const defaultSecretsDir = "/run/secrets"

// secretFilesDir 返回本进程的密钥文件目录：HIVEMTK_SECRETS_DIR 可覆盖，
// 空值回落到 /run/secrets（与历史行为一致）。
func secretFilesDir() string {
	if d := os.Getenv("HIVEMTK_SECRETS_DIR"); d != "" {
		return d
	}
	return defaultSecretsDir
}

// loadSecretFiles 把目录下的 *.txt/*.env 注入环境变量。已显式设置的 env 优先，
// 本函数不覆盖。单个文件解析失败只记录并继续——真正的必需项（MASTER_KEY、
// DB 口令）由后续 fail-closed 校验兜底，不会因为一条告警就带病启动。
func loadSecretFiles(dir string) {
	if injected, err := secrets.LoadFiles(dir); err != nil {
		logger.Warnf("[secrets] 加载 %s 密钥文件部分失败（继续启动，缺失的必需项会在后续校验中拒绝启动）: %v", dir, err)
	} else if injected > 0 {
		logger.Infof("[secrets] 从 %s 注入 %d 个密钥环境变量", dir, injected)
	}
}

// secretsBootFailure 决定 MASTER_KEY 缺失时的启动姿态（F-S113-02）。
//
// 返回空串 = 允许以明文降级启动；非空 = 拒绝启动的原因（main 负责 Exit(1)）。
// 拆成纯函数是为了让「生产必须 fail-closed」「GIN_MODE=debug 不得当降级开关」
// 两条口径能被单测直接钉住，而不必执行整个 main。
//
// GIN_MODE=debug 不只是日志级别：它还会安装伪造的商户 OAuth provider
// （router/merchant_connection_routes.go）与假的 capability 校验器
// （service/outbound_capability.go），并把带参数的 SQL 打到日志里
// （pkg/db/db.go）。因此「缺主密钥就开 debug」等于同时关掉治理、泄露凭据，
// 既不能写进错误提示，也不能真的放行。
func secretsBootFailure(masterKeyErr error, developmentEnv bool, ginMode string) string {
	if masterKeyErr == nil {
		return ""
	}
	if !developmentEnv {
		return fmt.Sprintf("[secrets] MASTER_KEY 未配置或无效（长度需 >= 32 字节），生产环境拒绝启动：%v。"+
			"请通过密钥管理注入 MASTER_KEY（可挂载 /run/secrets/MASTER_KEY.txt 或设置环境变量）。"+
			"切勿改用 GIN_MODE=debug：debug 会启用伪造的商户授权/能力校验实现，并把带参数的 SQL（含 provider API Key）写进日志。",
			masterKeyErr)
	}
	if strings.EqualFold(strings.TrimSpace(ginMode), "debug") {
		return fmt.Sprintf("[secrets] MASTER_KEY 未配置且 GIN_MODE=debug，拒绝启动：%v。"+
			"debug 模式会安装伪造的商户 OAuth provider 与 capability 校验器，并打开 GORM SQL 参数日志（凭据会入日志），"+
			"不能作为缺主密钥时的降级路径。请注入 MASTER_KEY；纯本地开发请保持 GIN_MODE=release 并显式设置 APP_ENV=development。",
			masterKeyErr)
	}
	return ""
}

// databasePasswordMissing 复刻 db.InitDB 的口令解析顺序，判断连接口令是否缺失。
//
// 三条来源与 db.InitDB 保持一致：config.yaml 的 password、DB_USER+DB_APP_PASSWORD
// （最小权限应用账号）、POSTGRES_PASSWORD（超管兜底）。只判定「有没有」，
// 不读取/记录口令本身。
func databasePasswordMissing(cfg config.AppConfig) bool {
	if cfg.Database.Postgres.Password != "" {
		return false
	}
	if os.Getenv("DB_USER") != "" && os.Getenv("DB_APP_PASSWORD") != "" {
		return false
	}
	return os.Getenv("POSTGRES_PASSWORD") == ""
}

// requireDatabasePassword 在建立任何 DB 连接之前给出可操作的致命错误（F-S113-01）。
//
// 此前这条路径留给 db.InitDB 的 panic：栈里只有一句「数据库连接密码缺失」，
// 运维看不到最常见的根因——文件挂载到了 /run/secrets 但加载晚于连接，
// 或者挂载名/扩展名不符合 *.txt/*.env 约定。
func requireDatabasePassword(dir string) {
	if !databasePasswordMissing(config.GetAppConfig()) {
		return
	}
	log.Fatalf("[启动] 数据库连接口令缺失，拒绝启动：config.yaml 未保留 password，"+
		"环境变量 POSTGRES_PASSWORD（或 DB_USER+DB_APP_PASSWORD）未设置，密钥目录 %s 下也没有可用的 "+
		"POSTGRES_PASSWORD.txt / *.env 文件。请挂载密钥文件或显式注入环境变量后重启。", dir)
}

// redisPasswordMissing 判断「启用了 Redis 但没有认证口令」。
// REDIS_HOST 为空时 Redis 整体可选（buildRedisClient 返回 nil），不算缺失。
func redisPasswordMissing() bool {
	return os.Getenv("REDIS_HOST") != "" && os.Getenv("REDIS_PASSWORD") == ""
}

// requireRedisPassword 在建立 Redis 连接之前校验认证口令（F-S113-01 后半段）。
//
// 产品部署要求 Redis 开 requirepass（docker-compose.yml 强制 >=32 字符，运维文档
// 亦写明 AUTH 必开）。生产环境 REDIS_HOST 已设置却读不到 REDIS_PASSWORD，最常见
// 的原因就是密钥文件挂载了但加载晚于连接；此时拒绝启动，避免无密连接一个开放
// Redis，也避免把配置错误拖到运行期才以缓存异常的形式暴露。
// 开发环境只告警——本地无密码 Redis 是常见调试形态。
func requireRedisPassword(developmentEnv bool) {
	if !redisPasswordMissing() {
		return
	}
	if developmentEnv {
		logger.Warnf("[secrets] REDIS_HOST 已设置但 REDIS_PASSWORD 为空：将以无密码连接 Redis（仅本地开发可接受；" +
			"请确认 /run/secrets/REDIS_PASSWORD.txt 是否挂载、扩展名是否为 .txt/.env）")
		return
	}
	log.Fatalf("[启动] REDIS_HOST 已设置但 REDIS_PASSWORD 为空，生产环境拒绝启动：" +
		"请检查密钥文件是否挂载为 REDIS_PASSWORD.txt / *.env，或显式注入环境变量")
}
