package sso

import "fmt"

// Adapter 统一 SSO IdP 适配器接口
type Adapter interface {
	Name() string
	DisplayName() string
	OIDC() *OIDCProvider
	MapClaims(c *IDTokenClaims) *NormalizedUser
}

// NormalizedUser 归一化后的 SSO 用户信息
type NormalizedUser struct {
	Provider string
	Subject  string
	Username string
	Email    string
	// EmailVerified 该邮箱是否由 IdP 验证过（email_verified=true，或 provider 显式 TrustEmail）。
	// 只有 true 时本地才允许按邮箱绑定既有账号（审计 S003-02）。
	EmailVerified bool
	RealName      string
	Avatar        string
	Role          string
	Groups        []string
}

type baseAdapter struct {
	name        string
	displayName string
	provider    *OIDCProvider
}

func (a *baseAdapter) Name() string        { return a.name }
func (a *baseAdapter) DisplayName() string { return a.displayName }
func (a *baseAdapter) OIDC() *OIDCProvider { return a.provider }

func (a *baseAdapter) normalize(c *IDTokenClaims) *NormalizedUser {
	prov := a.provider
	return &NormalizedUser{
		Provider:      a.name,
		Subject:       c.Subject,
		Username:      prov.MapUsername(c),
		Email:         prov.MapEmail(c),
		EmailVerified: prov.emailVerified(c),
		RealName:      c.Name,
		Avatar:        c.Picture,
		Role:          prov.MapRole(c),
		Groups:        c.Groups,
	}
}

// emailVerified 判定 IdP 是否证明了邮箱归属。
//
// 判据优先级：标准 claim bool → provider 在 Extra 里给的等价 claim（bool 或
// "true"/"1" 字符串）→ provider 级显式 TrustEmail。默认不信任：Feishu/DingTalk/
// WeCom 这类不发该 claim 的 IdP 必须由运维显式打开 trust_email，否则邮箱只用于
// 展示，不参与账号绑定（不用"默认信任"换兼容性）。
func (p *OIDCProvider) emailVerified(c *IDTokenClaims) bool {
	if c == nil {
		return false
	}
	if c.EmailVerified {
		return true
	}
	if p != nil {
		if v, ok := c.Extra["email_verified"]; ok {
			switch t := v.(type) {
			case bool:
				if t {
					return true
				}
			case string:
				if t == "true" || t == "1" {
					return true
				}
			}
		}
		if p.Config().TrustEmail {
			return true
		}
	}
	return false
}

// NewAdapter 按 provider 名称构建统一适配器
//
// 支持：
//   - feishu / dingtalk / wecom：内置 IdP 专属 claim 映射
//   - 其他名称：通用 OIDC（标准 claims 映射）
func NewAdapter(name string, cfg OIDCConfig) (Adapter, error) {
	base := &baseAdapter{
		name:     name,
		provider: NewOIDCProvider(cfg),
	}
	switch name {
	case "feishu":
		base.displayName = "飞书"
		return &FeishuAdapter{base}, nil
	case "dingtalk":
		base.displayName = "钉钉"
		return &DingTalkAdapter{base}, nil
	case "wecom":
		base.displayName = "企业微信"
		return &WeComAdapter{base}, nil
	case "":
		return nil, fmt.Errorf("sso: provider name is empty")
	default:
		base.displayName = name
		return &GenericAdapter{base}, nil
	}
}
