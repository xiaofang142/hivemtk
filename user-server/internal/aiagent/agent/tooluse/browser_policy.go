package tooluse

// browser_policy.go 浏览器工具的**服务端**策略（F-S063-01）。
//
// domains / write_confirm 一度由模型参数直接写进 browsercore.Policy：
// 模型可以声明 domains=["*"]（任意站点）并把 write_confirm 降为 none
// （写动作无需逐步确认）。这是把沙箱边界的开关交给了被注入的一方。
//
// 现在的分工：
//   - 服务端/租户策略（本文件的 BrowserToolPolicy）定**上界**；
//   - 模型参数只能在界内收窄，越界即拒绝。
//
// 策略经 SetBrowserToolPolicy 由装配层/租户配置注入，进程级生效。

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// BrowserToolPolicy 浏览器工具的服务端策略上界。
type BrowserToolPolicy struct {
	// AllowedDomains 租户/管理员配置的域名白名单。空 = 未配置（不限制具体站点，
	// 但仍不允许模型路径使用 "*"）。
	AllowedDomains []string
	// AllowWildcard 租户是否显式允许任意站点（"*"）。默认 false。
	AllowWildcard bool
	// WriteConfirm 写动作确认策略上界："require"（默认）或 "none"。
	// 模型可以把 require 保持为 require，但不能把上界 require 降为 none。
	WriteConfirm string
}

func defaultBrowserToolPolicy() BrowserToolPolicy {
	return BrowserToolPolicy{WriteConfirm: "require"}
}

var browserToolPolicy atomic.Pointer[BrowserToolPolicy]

// SetBrowserToolPolicy 注入服务端浏览器策略（进程级；装配层/租户配置调用）。
// 传零值等同于恢复默认（require + 不允许 "*" + 不限制具体站点）。
func SetBrowserToolPolicy(p BrowserToolPolicy) {
	normalized := defaultBrowserToolPolicy()
	if strings.EqualFold(strings.TrimSpace(p.WriteConfirm), "none") {
		normalized.WriteConfirm = "none"
	}
	if p.AllowWildcard {
		normalized.AllowWildcard = true
	}
	normalized.AllowedDomains = normalizeBrowserDomains(p.AllowedDomains)
	browserToolPolicy.Store(&normalized)
}

// GetBrowserToolPolicy 读取当前服务端策略（未注入时为默认：require，不允许 "*"）。
func GetBrowserToolPolicy() BrowserToolPolicy {
	if p := browserToolPolicy.Load(); p != nil {
		return *p
	}
	return defaultBrowserToolPolicy()
}

func normalizeBrowserDomains(in []string) []string {
	out := make([]string, 0, len(in))
	for _, d := range in {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		out = append(out, d)
	}
	return out
}

func browserDomainCovered(requested, allowed string) bool {
	requested = strings.TrimPrefix(requested, "www.")
	allowed = strings.TrimPrefix(allowed, "www.")
	if requested == "" || allowed == "" {
		return false
	}
	// 允许"请求的范围是策略范围的子集"（a.example.com ⊆ example.com），
	// 反向不允许：请求 example.com 而策略只批 a.example.com 是扩大范围。
	return requested == allowed || strings.HasSuffix(requested, "."+allowed)
}

// EffectiveDomains 用服务端策略裁决模型请求的域名列表。
//
// 规则（任一不满足即拒绝，不做静默收窄——静默收窄会让模型以为自己在访问它要的站点）：
//   - 空列表：拒绝（与 runner 侧"空=拒绝一切导航"同口径）；
//   - "*"：仅当服务端策略 AllowWildcard 或策略白名单本身含 "*" 时放行；
//   - 配置了 AllowedDomains：每个请求域必须被某条策略域覆盖（相等或其子域）。
func (p BrowserToolPolicy) EffectiveDomains(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return nil, fmt.Errorf("domains 必填（空表示拒绝一切导航）")
	}
	reqDomains := normalizeBrowserDomains(requested)
	if len(reqDomains) == 0 {
		return nil, fmt.Errorf("domains 必填（空表示拒绝一切导航）")
	}

	allowed := p.AllowedDomains
	policyAllowsWildcard := p.AllowWildcard
	for _, a := range allowed {
		if a == "*" {
			policyAllowsWildcard = true
		}
	}

	seen := make(map[string]bool, len(reqDomains))
	out := make([]string, 0, len(reqDomains))
	for _, d := range reqDomains {
		if d == "*" {
			if !policyAllowsWildcard {
				return nil, fmt.Errorf("domains 不允许 \"*\"：服务端浏览器策略未放行任意站点")
			}
		} else if len(allowed) > 0 {
			covered := false
			for _, a := range allowed {
				if a == "*" || browserDomainCovered(d, a) {
					covered = true
					break
				}
			}
			if !covered {
				return nil, fmt.Errorf("domain %q 不在服务端浏览器策略白名单内", d)
			}
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out, nil
}

// EffectiveWriteConfirm 用服务端策略裁决模型请求的写确认模式。
// 模型只能保持或加强：策略上界为 require 时，"none" 被强制改回 require。
func (p BrowserToolPolicy) EffectiveWriteConfirm(requested string) string {
	upper := strings.ToLower(strings.TrimSpace(p.WriteConfirm))
	if upper != "none" {
		return "require"
	}
	if strings.EqualFold(strings.TrimSpace(requested), "require") {
		return "require"
	}
	return "none"
}
