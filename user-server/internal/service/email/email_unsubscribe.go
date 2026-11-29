package email

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const emailUnsubscribeTokenTTL = 30 * 24 * time.Hour

const emailUnsubscribeSecretEnv = "EMAIL_UNSUBSCRIBE_SECRET"

// UnsubscribeClaim 退订 token 中携带的声明
type UnsubscribeClaim struct {
	Email    string `json:"email"`
	JobID    string `json:"job_id"`
	Expire   int64  `json:"expire"`
	Nonce    string `json:"nonce"`
	TenantID uint   `json:"tenant_id,omitempty"`
}

// EmailUnsubscribeService 邮件退订服务
//
// 合规要点：
//   - UnsubscribeEmail：记录退订请求，源链接/IP/UA 留痕
//   - IsUnsubscribed：发送前必须调用，命中则跳过发送
//   - ResubscribeEmail：允许用户重新订阅（合规要求）
//   - GenerateUnsubscribeLink：生成 HMAC-SHA256 签名的退订链接，30 天有效
type EmailUnsubscribeService struct {
	repo repository.EmailUnsubscribeRepository
}

// NewEmailUnsubscribeService 创建邮件退订服务
func NewEmailUnsubscribeService(repo repository.EmailUnsubscribeRepository) *EmailUnsubscribeService {
	if repo == nil {
		repo = repository.NewEmailUnsubscribeRepository(nil)
	}
	return &EmailUnsubscribeService{repo: repo}
}

// UnsubscribeEmail 记录退订请求
// 重复退订幂等：若已存在退订记录（含软删的历史记录），恢复并更新退订时间和原因。
func (s *EmailUnsubscribeService) UnsubscribeEmail(ctx context.Context, email, reason, sourceLink, jobID, ip, ua string) error {
	email = normalizeEmail(email)
	if email == "" {
		return errors.New("email 不能为空")
	}

	record := &model.EmailUnsubscribe{
		Email:          email,
		Reason:         reason,
		UnsubscribedAt: time.Now(),
		SourceLink:     sourceLink,
		IP:             ip,
		UA:             ua,
		JobID:          jobID,
	}

	// 先恢复（包含 soft-delete 的历史行）：email 唯一索引覆盖软删行，
	// 只用 Create 会在"退订→重新订阅→再退订"时撞 23505，导致退订请求失败、
	// 发送侧 IsUnsubscribed 仍为 false（邮件继续发送）。
	reactivated, err := s.repo.Reactivate(ctx, record)
	if err != nil {
		logger.Errorf("恢复邮件退订记录失败 email=%s: %v", email, err)
		return err
	}
	if reactivated {
		return nil
	}

	if err := s.repo.Create(ctx, record); err != nil {
		// 并发退订/遗留软删行的竞态：再恢复一次，成功即视为退订完成。
		if ok, rerr := s.repo.Reactivate(ctx, record); rerr == nil && ok {
			return nil
		}
		logger.Errorf("创建邮件退订记录失败 email=%s: %v", email, err)
		return err
	}
	return nil
}

// IsUnsubscribed 检查邮箱是否已退订（发送前必须调用）
//
// 注意：查询失败时返回 false（fail-open），只用于页面展示/非发送判定。
// 发送主链路必须用 IsUnsubscribedStrict：把"查不到"当成"未退订"等于一次
// 数据库抖动就让退订名单失效（F-S108-05）。
func (s *EmailUnsubscribeService) IsUnsubscribed(ctx context.Context, email string) bool {
	email = normalizeEmail(email)
	if email == "" {
		return false
	}
	exists, err := s.repo.ExistsByEmail(ctx, email)
	if err != nil {
		logger.Errorf("查询邮件退订状态失败 email=%s: %v", email, err)
		return false
	}
	return exists
}

// IsUnsubscribedStrict 故障显式版（发送主链路 fail-closed 用）：
// 查询失败原样上抛错误，由调用方拒发；绝不把查询失败当成"未退订"。
func (s *EmailUnsubscribeService) IsUnsubscribedStrict(ctx context.Context, email string) (bool, error) {
	if s == nil || s.repo == nil {
		return false, errors.New("email unsubscribe repository 未初始化")
	}
	email = normalizeEmail(email)
	if email == "" {
		return false, errors.New("email 不能为空")
	}
	exists, err := s.repo.ExistsByEmail(ctx, email)
	if err != nil {
		logger.Errorf("查询邮件退订状态失败(严格) email=%s: %v", email, err)
		return false, fmt.Errorf("退订名单查询失败: %w", err)
	}
	return exists, nil
}

// ResubscribeEmail 允许用户重新订阅（合规要求）
func (s *EmailUnsubscribeService) ResubscribeEmail(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if email == "" {
		return errors.New("email 不能为空")
	}
	return s.repo.DeleteByEmail(ctx, email)
}

// GenerateUnsubscribeLink 生成 HMAC-SHA256 签名的退订链接
// 链接格式：{baseURL}/api/email/unsubscribe?token=xxx
// token = base64(payload) + "." + base64(HMAC-SHA256(payload, secret))
func (s *EmailUnsubscribeService) GenerateUnsubscribeLink(ctx context.Context, email, jobID string) (string, error) {
	email = normalizeEmail(email)
	if email == "" {
		return "", errors.New("email 不能为空")
	}

	tenantID, ok := tenant.FromContext(ctx)
	if !ok {
		if tenant.IsMultiTenant() {
			return "", errors.New("签发退订链接缺少租户上下文")
		}
		tenantID = tenant.DefaultTenantID
	}
	claim := UnsubscribeClaim{
		Email:    email,
		JobID:    jobID,
		Expire:   time.Now().Add(emailUnsubscribeTokenTTL).Unix(),
		Nonce:    fmt.Sprintf("unsub-%d", time.Now().UnixNano()),
		TenantID: tenantID,
	}

	payload, err := json.Marshal(claim)
	if err != nil {
		return "", fmt.Errorf("marshal claim failed: %w", err)
	}

	payloadB64 := base64.RawURLEncoding.EncodeToString(payload)
	sig := s.sign(ctx, []byte(payloadB64))
	if sig == "" {
		return "", errors.New(emailUnsubscribeSecretEnv + " 未配置，无法签发退订链接")
	}
	token := payloadB64 + "." + sig

	base := s.baseURL(ctx)
	return fmt.Sprintf("%s/api/email/unsubscribe?token=%s", strings.TrimRight(base, "/"), url.QueryEscape(token)), nil
}

// VerifyUnsubscribeToken 验证退订 token 并返回声明
func (s *EmailUnsubscribeService) VerifyUnsubscribeToken(ctx context.Context, token string) (*UnsubscribeClaim, error) {
	if token == "" {
		return nil, errors.New("token 不能为空")
	}
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return nil, errors.New("token 格式错误")
	}
	payloadB64, sig := parts[0], parts[1]
	// fail-closed：缺密钥时既不签发也不校验。否则服务退化成"无密钥校验"，
	// 且 `payload.`（空签名）这条腿会因 hmac.Equal(空,空)=true 被放行。
	if s.secret(ctx) == "" {
		return nil, errors.New(emailUnsubscribeSecretEnv + " 未配置，拒绝校验退订 token")
	}

	expectedSig := s.sign(ctx, []byte(payloadB64))
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return nil, errors.New("token 签名校验失败")
	}

	payload, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("token payload 解码失败: %w", err)
	}

	var claim UnsubscribeClaim
	if err := json.Unmarshal(payload, &claim); err != nil {
		return nil, fmt.Errorf("token payload 反序列化失败: %w", err)
	}

	if time.Now().Unix() > claim.Expire {
		return nil, errors.New("token 已过期")
	}
	return &claim, nil
}

// ContextForClaim 把退订 token 带到租户上下文里：公开入口没有登录态，
// email_unsubscribes 是租户表，on 模式下不绑定就会 fail-closed。
// 新 token 自带 tenant_id；旧 token 没有该字段时按 job_id 反查一次（任务主键全局唯一），
// 两者都没有则拒绝——绝不回落到默认租户。
func (s *EmailUnsubscribeService) ContextForClaim(ctx context.Context, claim *UnsubscribeClaim) (context.Context, error) {
	if claim == nil {
		return ctx, errors.New("退订声明为空")
	}
	if claim.TenantID != 0 {
		return tenant.OnlyTenant(ctx, claim.TenantID), nil
	}
	if !tenant.IsMultiTenant() {
		return ctx, nil
	}
	if claim.JobID != "" {
		id, err := s.repo.FindTenantIDByJobID(ctx, claim.JobID)
		if err != nil {
			logger.Warnf("退订 token 按 job_id 反查租户失败 job_id=%s: %v", claim.JobID, err)
		} else if id != 0 {
			return tenant.OnlyTenant(ctx, id), nil
		}
	}
	return ctx, errors.New("退订链接缺少租户信息，请使用最近一封邮件中的退订链接")
}

// ListUnsubscribes 分页查询退订名单
func (s *EmailUnsubscribeService) ListUnsubscribes(ctx context.Context, page, limit int, keyword string) ([]*model.EmailUnsubscribe, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 500 {
		limit = 20
	}
	return s.repo.List(ctx, page, limit, keyword)
}

// ListAllUnsubscribes 查询全部退订名单（导出使用）
func (s *EmailUnsubscribeService) ListAllUnsubscribes(ctx context.Context) ([]*model.EmailUnsubscribe, error) {
	return s.repo.ListAll(ctx)
}

// sign 用 EMAIL_UNSUBSCRIBE_SECRET 对 payload 签名；空串是"密钥未配置"的信号，
// 调用方（签发与校验）都必须据此 fail-closed。
func (s *EmailUnsubscribeService) sign(ctx context.Context, data []byte) string {
	sec := s.secret(ctx)
	if sec == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(sec))
	mac.Write(data)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *EmailUnsubscribeService) secret(ctx context.Context) string {
	return os.Getenv(emailUnsubscribeSecretEnv)
}

func (s *EmailUnsubscribeService) baseURL(ctx context.Context) string {
	return config.GetServerBaseURL()
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
