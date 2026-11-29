package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/cache"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/bcrypt"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	qrcode "github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

const (
	totpTimeStep      = 30
	totpDigits        = 6
	totpSecretBytes   = 20
	totpAllowedWindow = 1
)

// MFASetupResponse MFA 设置响应
type MFASetupResponse struct {
	Secret     string `json:"secret"`
	OTPAuthURL string `json:"otpauth_url"`
	QRCodeURL  string `json:"qr_code_url"`
}

// MFAVerifyRequest MFA 验证请求
type MFAVerifyRequest struct {
	TempToken string `json:"temp_token" binding:"required"`
	Code      string `json:"code" binding:"required,len=6"`
}

// MFASetupVerifyRequest MFA 设置确认请求（用户扫码后输入 6 位码确认）
type MFASetupVerifyRequest struct {
	Code string `json:"code" binding:"required,len=6"`
}

// MFADisableRequest MFA 禁用请求
type MFADisableRequest struct {
	Code     string `json:"code" binding:"required,len=6"`
	Password string `json:"password" binding:"required"`
}

// MFAService MFA 服务
type MFAService struct {
	mfaRepo        repository.UserMFARepository
	systemUserRepo repository.SystemUserRepository
}

// NewMFAService 创建 MFA 服务
func NewMFAService() *MFAService {
	return &MFAService{
		mfaRepo:        repository.NewUserMFARepository(),
		systemUserRepo: repository.NewSystemUserRepository(),
	}
}

const tempTokenCachePrefix = "mtk:mfa:temp:"

// mfaPendingSecretPrefix 存「已启用账户重新设置 MFA」时的新密钥。
//
// 为什么暂存在缓存而不是直接改库：确认新因子之前，旧 secret / backup_codes /
// enabled_at 必须原样保留，否则任何一次 Setup 调用都会把当前 2FA 降级成
// 「未启用 + 新密钥」，等于用一枚访问令牌就能换掉第二因子。
const (
	mfaPendingSecretPrefix = "mtk:mfa:pending:"
	mfaPendingSecretTTL    = 10 * time.Minute
)

// ErrMFAReauthRequired 已启用 MFA 的账户重新设置时必须先出示当前因子。
var ErrMFAReauthRequired = bizerr.New(bizerr.CodeParamInvalid, "MFA 已启用，请先提交当前动态码或恢复码再重新设置")

type tempTokenEntry struct {
	UserID    uint
	Username  string
	Role      string
	ExpiresAt time.Time
}

// GenerateMFASecret 生成 TOTP 密钥
// 返回 base32 编码的密钥
func (s *MFAService) GenerateMFASecret(ctx context.Context) (string, error) {
	secret := make([]byte, totpSecretBytes)
	if _, err := rand.Read(secret); err != nil {
		return "", fmt.Errorf("生成密钥失败: %w", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret), nil
}

// GenerateOTPAuthURL 生成 otpauth URL（用于二维码扫描）
// 格式：otpauth://totp/<issuer>:<account>?secret=<secret>&issuer=<issuer>&algorithm=SHA1&digits=6&period=30
func (s *MFAService) GenerateOTPAuthURL(ctx context.Context, secret, account, issuer string) string {
	if issuer == "" {
		issuer = "MarketingSystem"
	}
	if account == "" {
		account = "user"
	}
	label := fmt.Sprintf("%s:%s", url.PathEscape(issuer), url.PathEscape(account))
	params := url.Values{}
	params.Set("secret", secret)
	params.Set("issuer", issuer)
	params.Set("algorithm", "SHA1")
	params.Set("digits", fmt.Sprintf("%d", totpDigits))
	params.Set("period", fmt.Sprintf("%d", totpTimeStep))
	return fmt.Sprintf("otpauth://totp/%s?%s", label, params.Encode())
}

// GenerateTOTP 生成指定时间戳的 TOTP 码
// 实现 RFC 6238
func (s *MFAService) GenerateTOTP(ctx context.Context, secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", fmt.Errorf("密钥解码失败: %w", err)
	}

	counter := t.Unix() / totpTimeStep
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))

	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	hash := mac.Sum(nil)

	offset := int(hash[len(hash)-1] & 0x0F)
	code := (int(hash[offset])&0x7F)<<24 |
		int(hash[offset+1])&0xFF<<16 |
		int(hash[offset+2])&0xFF<<8 |
		int(hash[offset+3])&0xFF

	mod := uint32(1)
	for i := 0; i < totpDigits; i++ {
		mod *= 10
	}
	code = code % int(mod)

	return fmt.Sprintf("%0*d", totpDigits, code), nil
}

// VerifyTOTP 验证 TOTP 码
// 允许 ±1 个时间窗口（±30 秒），平衡时钟漂移
func (s *MFAService) VerifyTOTP(ctx context.Context, secret, code string) bool {
	return s.VerifyTOTPAt(ctx, secret, code, time.Now())
}

// VerifyTOTPAt 验证指定时间点的 TOTP 码
func (s *MFAService) VerifyTOTPAt(ctx context.Context, secret, code string, now time.Time) bool {
	if len(code) != totpDigits {
		return false
	}
	for offset := -totpAllowedWindow; offset <= totpAllowedWindow; offset++ {
		expected, err := s.GenerateTOTP(ctx, secret, now.Add(time.Duration(offset)*time.Second*totpTimeStep))
		if err != nil {
			continue
		}
		if hmac.Equal([]byte(expected), []byte(code)) {
			return true
		}
	}
	return false
}

// SetupMFA 设置 MFA：生成密钥并暂存到 user_mfa 表（mfa_enabled=false）
// 返回 otpauth URL 供前端生成二维码
//
// reauthCode 仅在账户**已启用** MFA 时必填（当前 TOTP 或一枚恢复码）：
// 重新绑定验证器等价于替换第二因子，必须先证明持有旧因子，否则任何持有
// 有效访问令牌的人都能把 MFA 换成自己的验证器（2FA 降级）。
func (s *MFAService) SetupMFA(ctx context.Context, userID uint, username, reauthCode string) (*MFASetupResponse, error) {
	existing, lookupErr := s.mfaRepo.GetByUserID(ctx, userID)
	if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		logger.Error(lookupErr, "MFA 设置查询失败")
		return nil, errors.New("MFA 设置失败")
	}

	// 已启用：先校验当前因子，暂存新密钥，**不动**库里的旧密钥/恢复码/enabled_at。
	// 新密钥要等 ConfirmMFASetup 用新码确认后才落库。
	if lookupErr == nil && existing != nil && existing.MFAEnabled {
		if !s.verifyCurrentFactor(ctx, userID, existing, reauthCode) {
			if strings.TrimSpace(reauthCode) == "" {
				return nil, ErrMFAReauthRequired
			}
			return nil, bizerr.New(bizerr.CodeParamInvalid, "验证码错误")
		}
		secret, gerr := s.GenerateMFASecret(ctx)
		if gerr != nil {
			return nil, gerr
		}
		otpAuthURL := s.GenerateOTPAuthURL(ctx, secret, username, "MarketingSystem")
		if cerr := cache.GetGlobalCache().Set(ctx,
			mfaPendingSecretPrefix+strconv.FormatUint(uint64(userID), 10),
			secret, mfaPendingSecretTTL); cerr != nil {
			logger.Errorf("MFA 待确认密钥暂存失败: %v", cerr)
			return nil, errors.New("MFA 设置失败")
		}
		return newMFASetupResponse(secret, otpAuthURL), nil
	}

	secret, err := s.GenerateMFASecret(ctx)
	if err != nil {
		return nil, err
	}

	otpAuthURL := s.GenerateOTPAuthURL(ctx, secret, username, "MarketingSystem")

	if errors.Is(lookupErr, gorm.ErrRecordNotFound) || existing == nil {
		mfa := &model.UserMFA{
			UserID:     userID,
			MFASecret:  secret,
			MFAEnabled: false,
			MFAType:    model.MFATypeTOTP,
		}
		if err := s.mfaRepo.Create(ctx, mfa); err != nil {
			logger.Error(err, "MFA 记录创建失败")
			return nil, errors.New("MFA 设置失败")
		}
	} else {
		// 未确认的旧密钥：只换 secret，其余字段沿用库里的现值。
		//
		// 为什么不再新建零值 model 再 Save：Save 写**全部字段含零值** ⇒
		// backup_codes / enabled_at / last_used_* 会被清空（2FA 降级同族问题）。
		// 直接在已读出的行上改字段，租户与审计列天然保留。
		existing.MFASecret = secret
		existing.MFAEnabled = false
		existing.MFAType = model.MFATypeTOTP
		if err := s.mfaRepo.Save(ctx, existing); err != nil {
			logger.Error(err, "MFA 记录保存失败")
			return nil, errors.New("MFA 设置失败")
		}
	}

	return newMFASetupResponse(secret, otpAuthURL), nil
}

// verifyCurrentFactor 校验重新设置时出示的当前因子：TOTP 或恢复码。
func (s *MFAService) verifyCurrentFactor(ctx context.Context, userID uint, mfa *model.UserMFA, code string) bool {
	code = strings.TrimSpace(code)
	if code == "" || mfa == nil {
		return false
	}
	if len(code) == totpDigits && s.VerifyTOTP(ctx, mfa.MFASecret, code) {
		return true
	}
	return s.VerifyBackupCode(ctx, userID, code)
}

// newMFASetupResponse 组装设置响应。二维码在本地生成成 data URI：
// otpauth URL 里含 TOTP 密钥，绝不能拼进第三方二维码服务的 URL 出境。
func newMFASetupResponse(secret, otpAuthURL string) *MFASetupResponse {
	resp := &MFASetupResponse{Secret: secret, OTPAuthURL: otpAuthURL}
	if png, err := qrcode.Encode(otpAuthURL, qrcode.Medium, 200); err == nil {
		resp.QRCodeURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	}
	// 编码失败就只返回 otpauth_url，由前端本地渲染；绝不再回落到外部 QR 服务。
	return resp
}

// ConfirmMFASetup 确认 MFA 设置：用户输入 6 位码验证，验证成功后启用 MFA
func (s *MFAService) ConfirmMFASetup(ctx context.Context, userID uint, code string) error {
	mfa, err := s.mfaRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("请先调用 MFA 设置接口生成密钥")
		}
		return errors.New("MFA 验证失败")
	}

	pendingKey := mfaPendingSecretPrefix + strconv.FormatUint(uint64(userID), 10)
	pending, _ := cache.GetGlobalCache().Get(ctx, pendingKey)

	if mfa.MFAEnabled {
		// 已启用账户的重新绑定：只有 SetupMFA 先验过旧因子才会留下 pending 密钥。
		// 没有 pending 说明是重复确认，保持原语义直接拒绝。
		if pending == "" {
			return errors.New("MFA 已启用")
		}
		if !s.VerifyTOTP(ctx, pending, code) {
			return errors.New("验证码错误")
		}
		now := time.Now()
		mfa.MFASecret = pending
		mfa.MFAEnabled = true
		mfa.EnabledAt = &now
		mfa.DisabledAt = nil
		// 密钥已轮换：旧密钥下的 last_used_* 对新因子没有意义。
		mfa.LastUsedCode = ""
		mfa.LastUsedAt = nil
		if err := s.mfaRepo.Save(ctx, mfa); err != nil {
			return errors.New("MFA 启用失败")
		}
		_ = cache.GetGlobalCache().Delete(ctx, pendingKey)
		return nil
	}

	if !s.VerifyTOTP(ctx, mfa.MFASecret, code) {
		return errors.New("验证码错误")
	}

	now := time.Now()
	mfa.MFAEnabled = true
	mfa.EnabledAt = &now

	if err := s.mfaRepo.Save(ctx, mfa); err != nil {
		return errors.New("MFA 启用失败")
	}
	return nil
}

// DisableMFA 禁用 MFA
// 需要校验当前密码 + TOTP 码（双重保护，防误关）
func (s *MFAService) DisableMFA(ctx context.Context, userID uint, password, code string) error {

	user, err := s.systemUserRepo.GetByID(ctx, userID)
	if err != nil {
		return errors.New("用户不存在")
	}
	if user == nil {
		return errors.New("用户不存在")
	}
	if !CheckPassword(user, password) {
		return errors.New("密码错误")
	}

	mfa, err := s.mfaRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("MFA 未设置")
		}
		return errors.New("MFA 未设置")
	}
	if !mfa.MFAEnabled {
		return errors.New("MFA 未启用")
	}
	if !s.VerifyTOTP(ctx, mfa.MFASecret, code) {
		return errors.New("验证码错误")
	}

	now := time.Now()
	mfa.MFAEnabled = false
	mfa.DisabledAt = &now
	if err := s.mfaRepo.Save(ctx, mfa); err != nil {
		return errors.New("MFA 禁用失败")
	}
	return nil
}

// IsMFAEnabled 检查用户是否启用了 MFA
func (s *MFAService) IsMFAEnabled(ctx context.Context, userID uint) (bool, error) {
	mfa, err := s.mfaRepo.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return mfa.MFAEnabled, nil
}

// IssueTempToken 颁发临时令牌（登录密码验证 OK 后，等待 MFA 二次验证）
// 有效期 5 分钟
func (s *MFAService) IssueTempToken(ctx context.Context, userID uint, username, role string) (string, error) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", errors.New("生成临时令牌失败")
	}
	token := fmt.Sprintf("%x", tokenBytes)

	entry := tempTokenEntry{
		UserID:    userID,
		Username:  username,
		Role:      role,
		ExpiresAt: time.Now().Add(5 * time.Minute),
	}
	buf, err := json.Marshal(entry)
	if err != nil {
		return "", errors.New("序列化临时令牌失败")
	}
	if err := cache.GetGlobalCache().Set(ctx, tempTokenCachePrefix+token, string(buf), 5*time.Minute); err != nil {
		return "", errors.New("存储临时令牌失败")
	}
	return token, nil
}

// ValidateTempToken 校验临时令牌并返回用户信息
func (s *MFAService) ValidateTempToken(ctx context.Context, token string) (uint, string, string, error) {
	raw, err := cache.GetGlobalCache().Get(ctx, tempTokenCachePrefix+token)
	if err != nil || raw == "" {
		return 0, "", "", errors.New("临时令牌无效")
	}
	var entry tempTokenEntry
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return 0, "", "", errors.New("临时令牌无效")
	}
	if time.Now().After(entry.ExpiresAt) {
		_ = cache.GetGlobalCache().Delete(ctx, tempTokenCachePrefix+token)
		return 0, "", "", errors.New("临时令牌已过期")
	}
	return entry.UserID, entry.Username, entry.Role, nil
}

// ConsumeTempToken 消费临时令牌（验证成功后删除）
func (s *MFAService) ConsumeTempToken(ctx context.Context, token string) {
	_ = cache.GetGlobalCache().Delete(ctx, tempTokenCachePrefix+token)
}

// VerifyBackupCode 验证恢复码（一次性，使用后从 backup_codes 数组移除）
// DB 中每个 code 都是 bcrypt 哈希，提交的是明文 code
func (s *MFAService) VerifyBackupCode(ctx context.Context, userID uint, code string) bool {
	mfa, err := s.mfaRepo.GetByUserID(ctx, userID)
	if err != nil {
		return false
	}
	if mfa.BackupCodes == "" || mfa.BackupCodes == "[]" {
		return false
	}

	var hashedCodes []string
	if err := json.Unmarshal([]byte(mfa.BackupCodes), &hashedCodes); err != nil {
		logger.Errorf("MFA VerifyBackupCode backup_codes JSON 解析失败: %v", err)
		return false
	}

	for i, hashed := range hashedCodes {
		if bcrypt.CheckPassword(hashed, code) == nil {

			remaining := append(hashedCodes[:i], hashedCodes[i+1:]...)
			remainingJSON, _ := json.Marshal(remaining)
			if err := s.mfaRepo.UpdateBackupCodes(ctx, userID, string(remainingJSON)); err != nil {
				// 删不掉就不能放行：一次性恢复码的防重放完全依赖这次删除，
				// 失败还返回 true 等于让同一枚恢复码可以无限次使用。
				logger.Errorf("MFA VerifyBackupCode 移除已用恢复码失败: %v", err)
				return false
			}
			return true
		}
	}
	return false
}

// VerifyMFALogin MFA 登录验证
// 步骤：校验临时令牌 → 校验 TOTP 码 → (fallback) 校验恢复码 → 检查重放 → 更新 last_used_at → 返回用户 ID
func (s *MFAService) VerifyMFALogin(ctx context.Context, tempToken, code string) (uint, string, string, error) {
	userID, username, role, err := s.ValidateTempToken(ctx, tempToken)
	if err != nil {
		return 0, "", "", err
	}

	// 临时令牌只携带 userID：租户尚未建立。user_mfa 是租户表，on 模式下
	// 未绑定 ctx 会 fail-closed（表现为"MFA 未设置"，二次验证永远走不通）。
	// 按 userID 全局解析归属租户后再读 MFA 配置。
	if tenant.IsMultiTenant() {
		if _, bound := tenant.FromContext(ctx); !bound {
			u, uerr := s.systemUserRepo.GetByID(tenant.WithSystemScope(ctx), userID)
			if uerr != nil {
				logger.Errorf("MFA 登录解析用户租户失败: %v", uerr)
				return 0, "", "", errors.New("验证失败，请稍后重试")
			}
			tid := u.TenantID
			if tid == 0 {
				tid = tenant.DefaultTenantID
			}
			ctx = tenant.OnlyTenant(ctx, tid)
		}
	}

	mfa, err := s.mfaRepo.GetByUserID(ctx, userID)
	if err != nil {
		return 0, "", "", errors.New("MFA 未设置")
	}
	if !mfa.MFAEnabled {
		return 0, "", "", errors.New("MFA 未启用")
	}

	now := time.Now()

	// 重放判定按 RFC 6238「MUST NOT accept the second attempt」：
	//   - 同一枚码一经成功使用即永久拒绝。TOTP 在 ±1 步内最多有效 90s，
	//     原先 60s 的时间窗口会在最后 30s 放行同一枚码的重放。
	//   - 上一条成功记录也是 TOTP 时，同一时间步内不再接受第二枚码：
	//     否则先后出示两枚都有效的码会把 last_used_code 覆盖、为第一枚解禁。
	if mfa.LastUsedCode != "" && mfa.LastUsedCode == code {
		return 0, "", "", errors.New("验证码已使用，请等待下一次刷新")
	}
	if mfa.LastUsedAt != nil && len(mfa.LastUsedCode) == totpDigits &&
		now.Unix()/totpTimeStep <= mfa.LastUsedAt.Unix()/totpTimeStep {
		return 0, "", "", errors.New("验证码已使用，请等待下一次刷新")
	}

	if s.VerifyTOTP(ctx, mfa.MFASecret, code) {
		if err := s.mfaRepo.UpdateLastUsed(ctx, userID, code, &now); err != nil {
			// 写不进 last_used_code 就无从防重放 —— 宁可让这次验证失败（fail-closed），
			// 也不能把一枚之后可以原样重用的码放行。
			logger.Errorf("MFA last_used_at 更新失败: %v", err)
			return 0, "", "", errors.New("验证失败，请稍后重试")
		}
		s.ConsumeTempToken(ctx, tempToken)
		return userID, username, role, nil
	}

	if s.VerifyBackupCode(ctx, userID, code) {
		if err := s.mfaRepo.UpdateLastUsed(ctx, userID, code, &now); err != nil {
			// 恢复码的防重放靠 VerifyBackupCode 里的一次性删除（已成功移除）；
			// last_used_* 只是审计列，写失败不回滚登录。
			logger.Errorf("MFA backup code last_used_at 更新失败: %v", err)
		}
		s.ConsumeTempToken(ctx, tempToken)
		return userID, username, role, nil
	}

	return 0, "", "", errors.New("验证码错误")
}

func (s *MFAService) GenerateBackupCodes(ctx context.Context, userID uint) ([]string, error) {

	const charset = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	codes := make([]string, 10)
	hashedCodes := make([]string, 10)
	for i := 0; i < 10; i++ {
		buf := make([]byte, 10)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		out := make([]byte, 10)
		for j, b := range buf {
			out[j] = charset[int(b)%len(charset)]
		}
		code := string(out)
		codes[i] = code
		hashed, err := bcrypt.HashPassword(code)
		if err != nil {
			return nil, err
		}
		hashedCodes[i] = hashed
	}

	hashedJSON := "[]"
	for i, h := range hashedCodes {
		if i == 0 {
			hashedJSON = fmt.Sprintf(`["%s"`, h)
		} else {
			hashedJSON += fmt.Sprintf(`,"%s"`, h)
		}
	}
	if len(hashedCodes) > 0 {
		hashedJSON += "]"
	}

	if err := s.mfaRepo.UpdateBackupCodes(ctx, userID, hashedJSON); err != nil {
		return nil, err
	}
	return codes, nil
}
