// Package edition 提供"版本类型"（开源版/定制版）的统一控制方案。
//
// 设计要点（统一控制方案，供后续类似功能复用）：
//   - 本地兜底：环境变量 EDITION / VERSION_TYPE（默认 opensource）。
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
	mu             sync.RWMutex
	current        = TypeOpensource
	confirmed      bool
	tenantResolver func(context.Context) (string, bool)
)

func init() {
	if v, ok := EnvVersion(); ok {
		current = v
		confirmed = true
	}
}

func EnvVersion() (string, bool) {
	if v := strings.TrimSpace(os.Getenv("VERSION_TYPE")); v != "" {
		return normalize(v), true
	}
	if v := strings.TrimSpace(os.Getenv("EDITION")); v != "" {
		return normalize(v), true
	}
	return "", false
}

// Canonical 是 CanonicalType 的别名，沿用渠道版本控制分支的调用口径。
func Canonical(v string) (string, bool) { return CanonicalType(v) }

func normalize(v string) string {
	if n, ok := CanonicalType(v); ok {
		return n
	}
	return TypeOpensource
}

func CanonicalType(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "custom", "enterprise", "定制版":
		return TypeCustom, true
	case "opensource", "community", "开源版":
		return TypeOpensource, true
	default:
		return "", false
	}
}

// 来源标识：说明当前版本类型由谁决定，供接口回显与排障使用。
const (
	SourceLocal     = "local"
	SourceHeartbeat = "heartbeat"
	SourceDefault   = "default"
)

// LocalSettingResolver 读取本地设置的版本类型。
// 本地显式设置优先于平台心跳下发值：运营在渠道管理页改完立即生效，不必等下次心跳。
type LocalSettingResolver func(ctx context.Context) (string, bool)

type localResolverKey struct{}

var (
	localResolverMu sync.RWMutex
	localResolver   LocalSettingResolver
)

func SetLocalSettingResolver(resolver LocalSettingResolver) {
	localResolverMu.Lock()
	defer localResolverMu.Unlock()
	localResolver = resolver
}

// ResetLocalSettingResolverForTest 清空全局本地设置解析器（测试隔离用）。
func ResetLocalSettingResolverForTest() { SetLocalSettingResolver(nil) }

// WithLocalSettingLookup 把本地设置解析器挂到单次请求上下文（测试与多租户复用）。
func WithLocalSettingLookup(ctx context.Context, resolver LocalSettingResolver) context.Context {
	if ctx == nil || resolver == nil {
		return ctx
	}
	return context.WithValue(ctx, localResolverKey{}, resolver)
}

// LocalSetting 返回本地显式设置的版本类型；未设置时返回 false，
// 调用方据此区分「本地没设过」与「本地设成了开源版」。
func LocalSetting(ctx context.Context) (string, bool) {
	if ctx != nil {
		if resolver, ok := ctx.Value(localResolverKey{}).(LocalSettingResolver); ok && resolver != nil {
			if v, found := resolver(ctx); found && strings.TrimSpace(v) != "" {
				return normalize(v), true
			}
		}
	}
	localResolverMu.RLock()
	resolver := localResolver
	localResolverMu.RUnlock()
	if resolver == nil {
		return "", false
	}
	v, found := resolver(ctx)
	if !found || strings.TrimSpace(v) == "" {
		return "", false
	}
	return normalize(v), true
}

// Effective 返回生效版本类型与来源：context 覆盖 → 本地设置 → 心跳 → 默认。
func Effective(ctx context.Context) (string, string) {
	if v, ok := FromContext(ctx); ok {
		return v, SourceLocal
	}
	if v, ok := LocalSetting(ctx); ok {
		return v, SourceLocal
	}
	mu.RLock()
	value, known := current, confirmed
	mu.RUnlock()
	if known {
		return value, SourceHeartbeat
	}
	return value, SourceDefault
}

func SetTenantResolver(resolver func(context.Context) (string, bool)) {
	mu.Lock()
	defer mu.Unlock()
	tenantResolver = resolver
}

func resolveContext(ctx context.Context) (string, bool) {
	if ctx != nil {
		if v, ok := FromContext(ctx); ok {
			return v, true
		}
		// 本地显式设置优先于心跳/租户解析：运营改完立即生效。
		if v, ok := LocalSetting(ctx); ok {
			return v, true
		}
		mu.RLock()
		resolver := tenantResolver
		mu.RUnlock()
		if resolver != nil {
			if v, explicit := resolver(ctx); v != "" {
				return normalize(v), explicit
			}
		}
	}
	mu.RLock()
	defer mu.RUnlock()
	return current, confirmed
}

// Current 返回当前生效的版本类型。
// 支持 Current() 与 Current(ctx) 两种调用形式。
func Current(ctx ...context.Context) string {
	if len(ctx) > 0 && ctx[0] != nil {
		return CurrentContext(ctx[0])
	}
	mu.RLock()
	defer mu.RUnlock()
	return current
}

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

func Confirmed() bool {
	mu.RLock()
	defer mu.RUnlock()
	return confirmed
}

func ConfirmedContext(ctx context.Context) bool {
	if _, ok := FromContext(ctx); ok {
		return true
	}
	if _, ok := LocalSetting(ctx); ok {
		return true
	}
	_, confirmed := resolveContext(ctx)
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

func CurrentContext(ctx context.Context) string {
	v, _ := resolveContext(ctx)
	return v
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

func ResetUnconfirmedForTest() {
	mu.Lock()
	defer mu.Unlock()
	current = TypeOpensource
	confirmed = false
}

func ResetTenantResolverForTest() {
	SetTenantResolver(nil)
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

// domesticChannelCodes 是开源版需要隐藏的国内渠道码集合。
// 企业微信（wecom）与飞书（feishu）属于公开支持的国内渠道，不在此集合内。
var domesticChannelCodes = []string{
	"douyin", "xiaohongshu", "kuaishou", "xianyu",
	"weixin", "personal_wx", "wechat", "qq", "onebot", "dingtalk",
	"jd", "bilibili", "weibo", "pdd", "taobao",
	"douyin_shop", "kuaishou_shop", "wecom_listener",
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
