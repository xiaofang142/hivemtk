// Package edition 提供"版本类型"（开源版/定制版）的统一控制方案。
//
// 设计要点（统一控制方案，供后续类似功能复用）：
//   - 版本类型是"商户/实例"级别的控制键，取值 opensource | custom。
//   - 本地兜底：环境变量 EDITION / VERSION_TYPE（默认 opensource）。
//   - 平台侧可覆盖：平台商户管理设置 version_type 后，通过心跳响应下发，
//     user-server 调用 SetCurrent 应用；后续所有基于 edition 的功能统一走
//     edition.Current() / edition.Allows(feature) 判定，避免散落的 if/else。
//   - 功能 entitlement 映射集中在此包：新增功能只需在 featureEntitlements
//     登记，消费方调用 edition.Allows(featureKey)。
package edition

import (
	"context"
	"os"
	"strings"
	"sync"

	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	TypeOpensource = "opensource"
	TypeCustom     = "custom"

	// FeatureDomesticChannels 开源版不包含国内渠道（减少传播风险）。
	FeatureDomesticChannels = "channels.domestic"
)

// featureEntitlements 各版本类型允许的功能集合。
// custom（定制版）全量开放；opensource 仅开放国外渠道相关能力。
var featureEntitlements = map[string]map[string]bool{
	TypeOpensource: {
		FeatureDomesticChannels: false,
	},
	TypeCustom: {
		FeatureDomesticChannels: true,
	},
}

var (
	mu      sync.RWMutex
	current = TypeOpensource
	// confirmed 表示 current 是否来自显式配置或平台心跳（而非启动占位值）。
	// 见 Confirmed()：区分「还没问到」与「确定是开源版」。
	confirmed bool
)

func init() {
	if v := strings.TrimSpace(os.Getenv("EDITION")); v != "" {
		current = normalize(v)
		// 环境变量是运维显式声明，视为已确定。
		confirmed = true
	}
	if v := strings.TrimSpace(os.Getenv("VERSION_TYPE")); v != "" {
		current = normalize(v)
	}
}

func normalize(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "custom", "enterprise", "定制版":
		return TypeCustom
	case "opensource", "community", "开源版", "":
		return TypeOpensource
	default:
		// 未知值按开源版保守处理（fail-closed：不开国内渠道）。
		return TypeOpensource
	}
}

// Current 返回当前生效的版本类型。
// 支持 Current() 与 Current(ctx) 两种调用形式。
func Current(ctx ...context.Context) string {
	if len(ctx) > 0 && ctx[0] != nil {
		if v, ok := FromContext(ctx[0]); ok {
			return v
		}
	}
	mu.RLock()
	defer mu.RUnlock()
	return current
}

// SetCurrent 由平台心跳响应等外部来源覆盖本地版本类型（线程安全）。
// 空值/非法值忽略，保持当前值（fail-closed）。
// 变更时输出审计日志，便于追踪平台下发与本地生效的漂移。
func SetCurrent(v string) {
	n := normalize(v)
	if n == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if current != n {
		logger.Infof("[edition] version type changed: %s -> %s", current, n)
	}
	current = n
	confirmed = true
}

// Confirmed 报告版本类型是否已被外部来源（平台心跳）确认过。
//
// 进程启动时 current 默认 opensource，但那只是「还没问到平台」的占位值，
// 不是「确定是开源版」。二者对渠道门禁的后果完全不同：
// 定制版部署在首次心跳到达前（实测冷启动到心跳约 30-60 秒）会被当成开源版，
// 国内渠道（qq/personal_wx/wecom…）的账号查询全部查不到，
// 表现就是启动瞬间成批的「渠道账号未命中新主数据」。
//
// 调用方据此区分「暂时没问到」与「确定不允许」：前者适合延迟重试，
// 后者才该拒绝。默认值仍是 opensource（安全侧），本标记不改变任何门禁结果。
func Confirmed() bool {
	mu.RLock()
	defer mu.RUnlock()
	return confirmed
}

// contextKey 用于在请求上下文中携带版本类型覆盖值（多租户/测试场景）。
type contextKey struct{}

var editionContextKey = contextKey{}

// WithContext 返回携带版本类型覆盖值的新 context。
// 传入空/非法值时原样返回 ctx（保持全局兜底）。
func WithContext(ctx context.Context, v string) context.Context {
	if ctx == nil {
		return ctx
	}
	n := normalize(v)
	if n == "" {
		return ctx
	}
	return context.WithValue(ctx, editionContextKey, n)
}

// FromContext 从 context 读取版本类型覆盖值。
func FromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	v, ok := ctx.Value(editionContextKey).(string)
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// CurrentContext 返回当前生效的版本类型：优先 context 覆盖，其次全局值。
func CurrentContext(ctx context.Context) string {
	if v, ok := FromContext(ctx); ok {
		return v
	}
	return Current()
}

// AllowsContext 判断 context 对应版本是否允许某功能。
func AllowsContext(ctx context.Context, feature string) bool {
	cur := CurrentContext(ctx)
	mu.RLock()
	defer mu.RUnlock()
	if m, ok := featureEntitlements[cur]; ok {
		if v, ok2 := m[feature]; ok2 {
			return v
		}
	}
	return true
}

// ResetForTest 仅测试使用：重置全局版本类型（不记录审计）。
func ResetForTest(v string) {
	n := normalize(v)
	if n == "" {
		n = TypeOpensource
	}
	mu.Lock()
	defer mu.Unlock()
	current = n
	// 测试显式指定版本即视为已确定，避免用例间因 confirmed 状态互相污染。
	confirmed = true
}

// ResetUnconfirmedForTest 仅测试使用：把状态还原成"进程刚启动、尚未被平台确认"。
//
// 导出是为了让跨包用例能复现冷启动窗口（本包外无法访问未导出状态）。
// 生产代码不得调用：它会让门禁暂时按开源版过滤，仅用于验证待确认分支。
func ResetUnconfirmedForTest() {
	mu.Lock()
	defer mu.Unlock()
	current = TypeOpensource
	confirmed = false
}

// IsCustom 当前是否为定制版。
func IsCustom() bool { return Current() == TypeCustom }

// Allows 判断当前版本是否允许某功能。
//
// 为兼容不同调用方，支持以下调用形式：
//   - Allows(feature)：使用全局版本类型
//   - Allows(ctx, feature) / Allows(feature, ctx)：使用 context 覆盖
//
// 未登记的功能默认允许（向后兼容），避免新增功能被意外屏蔽。
func Allows(first interface{}, rest ...interface{}) bool {
	var ctx context.Context
	feature := ""
	for _, a := range append([]interface{}{first}, rest...) {
		switch v := a.(type) {
		case context.Context:
			ctx = v
		case string:
			if feature == "" {
				feature = v
			}
		}
	}
	if feature == "" {
		return true
	}
	if ctx != nil {
		return AllowsContext(ctx, feature)
	}
	mu.RLock()
	defer mu.RUnlock()
	cur := current
	if m, ok := featureEntitlements[cur]; ok {
		if v, ok2 := m[feature]; ok2 {
			return v
		}
	}
	return true
}

// domesticChannelCodes 必须覆盖 channels 表里全部中国大陆市场渠道码；
// 漏项会让 opensource 版把这些渠道当“国外渠道”暴露出来（2026-11-28 深审计
// 实测 /api/channels 出现 weixin/京东/B站/微博/拼多多/淘宝/抖店/快手小店）。
var domesticChannelCodes = []string{
	"douyin", "xiaohongshu", "kuaishou", "xianyu",
	"wecom", "weixin", "personal_wx", "qq", "feishu", "dingtalk",
	"jd", "bilibili", "weibo", "pdd", "taobao",
	"douyin_shop", "kuaishou_shop",
}

// DomesticChannelCodes 返回国内渠道码集合的副本，供 repository 构造参数化
// 版本门。调用方修改返回值不得影响 edition 单一事实源。
func DomesticChannelCodes() []string {
	return append([]string(nil), domesticChannelCodes...)
}

// IsDomesticChannel 判断渠道码是否属于国内渠道（开源版需过滤）。
func IsDomesticChannel(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	for _, domestic := range domesticChannelCodes {
		if code == domestic {
			return true
		}
	}
	return false
}
