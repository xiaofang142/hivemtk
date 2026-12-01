package cards

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/bcrypt"
)

// hashShortLinkAccessPassword 生成访问密码摘要；空串表示无密码。
// 调用方仅在成功后赋值，错误时不改原模型或持久化状态。
func hashShortLinkAccessPassword(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	return bcrypt.HashPassword(raw)
}

// hasShortLinkAccessPassword 判断是否设置了访问密码，不暴露摘要。
func hasShortLinkAccessPassword(s *model.ShortLink) bool {
	return s != nil && s.Password != ""
}

// isBcryptHash 识别现有存储支持的 bcrypt 摘要前缀。
func isBcryptHash(s string) bool {
	return strings.HasPrefix(s, "$2a$") || strings.HasPrefix(s, "$2b$") || strings.HasPrefix(s, "$2y$")
}

// verifyShortLinkAccessPassword 校验访问密码，兼容历史明文行。
// legacy=true 时由访问服务在校验成功后生成摘要并回写；本函数不修改模型。
func verifyShortLinkAccessPassword(s *model.ShortLink, raw string) (ok bool, legacy bool) {
	if s == nil || s.Password == "" {
		return true, false
	}
	if isBcryptHash(s.Password) {
		return bcrypt.CheckPassword(s.Password, raw) == nil, false
	}
	// 存量明文：先各自 SHA-256 定长，再做常量时间比较。
	// 直接 ConstantTimeCompare 会在长度不同时立即返回 0（长度侧信道），
	// 定长摘要把比较固定为 32 字节，只泄露"是否相等"。
	stored := sha256.Sum256([]byte(s.Password))
	given := sha256.Sum256([]byte(raw))
	return subtle.ConstantTimeCompare(stored[:], given[:]) == 1, true
}
